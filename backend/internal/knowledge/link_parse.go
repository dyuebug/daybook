package knowledge

import (
	"database/sql"
	"encoding/json"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

var wikiPattern = regexp.MustCompile(`\[\[([^\[\]\r\n]+)\]\]`)
var htmlCode = regexp.MustCompile(`(?i)^<(/?)(?:code|pre)(?:\s|>)`)

// 固定默认规则，初始化后不再追加选项。每次 Parse 使用独立的 reader、上下文及语法树。
var markdownParser = goldmark.DefaultParser()

type sourceLink struct {
	Offset, Line                           int
	Raw, Label, Section, Context, ID, Name string
}

// 只纳入 Markdown 普通文本，跳过已有链接、图片、缩进和围栏代码、行内代码及 HTML 示例。
func linkRanges(body string) []bool {
	source := []byte(body)
	doc := markdownParser.Parse(text.NewReader(source))
	allowed := make([]bool, len(body))
	depth := 0
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.CodeSpan, *ast.Link, *ast.Image, *ast.CodeBlock, *ast.FencedCodeBlock, *ast.HTMLBlock:
			return ast.WalkSkipChildren, nil
		case *ast.RawHTML:
			if m := htmlCode.FindSubmatch(n.Segments.Value(source)); m != nil {
				if len(m[1]) == 0 {
					depth++
				} else if depth > 0 {
					depth--
				}
			}
		case *ast.Text:
			if depth == 0 {
				for i := n.Segment.Start; i < n.Segment.Stop; i++ {
					allowed[i] = true
				}
			}
		}
		return ast.WalkContinue, nil
	})
	return allowed
}

func linkContext(body string, start, end int) string {
	left, right := start, end
	for range 36 {
		if left == 0 || body[left-1] == '\n' {
			break
		}
		_, size := utf8.DecodeLastRuneInString(body[:left])
		left -= size
	}
	for range 50 {
		if right == len(body) || body[right] == '\n' {
			break
		}
		_, size := utf8.DecodeRuneInString(body[right:])
		right += size
	}
	s := []rune(strings.TrimSpace(body[left:right]))
	return string(s[:min(len(s), 180)])
}

func parseLinks(body string) []sourceLink {
	locs := wikiPattern.FindAllStringIndex(body, -1)
	if len(locs) == 0 {
		return nil
	}
	allowed := linkRanges(body)
	links := make([]sourceLink, 0, len(locs))
	last, line := 0, 1
	for _, pair := range locs {
		start, end := pair[0], pair[1]
		if !allowed[start] || !allowed[end-1] {
			continue
		}
		slash := start
		for slash > 0 && body[slash-1] == '\\' {
			slash--
		}
		if (start-slash)%2 != 0 {
			continue
		}
		dest, label, _ := strings.Cut(body[start+2:end-2], "|")
		name, section, _ := strings.Cut(dest, "#")
		name = strings.TrimSpace(name)
		if !validTitle(name) {
			continue
		}
		line += strings.Count(body[last:start], "\n")
		last = start
		link := sourceLink{Offset: start, Line: line, Raw: body[start:end], Label: strings.TrimSpace(label), Section: strings.TrimSpace(section), Context: linkContext(body, start, end)}
		if id, explicit := strings.CutPrefix(name, "id:"); explicit {
			link.ID = strings.TrimSpace(id)
		} else {
			link.Name = name
		}
		links = append(links, link)
	}
	return links
}

// 同一来源的同一标题第一次只绑定到全库唯一可见文档。
// 找不到或重名保留空映射，防止今后误连；用户可通过补全显式替换为稳定 ID。
func syncLinks(tx *sql.Tx, id, body string) error {
	links := parseLinks(body)
	if _, err := tx.Exec("DELETE FROM kb_document_links WHERE source_id=?", id); err != nil {
		return err
	}
	if len(links) > 0 {
		data, err := json.Marshal(links)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`WITH names(name) AS (SELECT DISTINCT value->>'Name' FROM json_each(?2) WHERE value->>'Name'<>'')
   INSERT OR IGNORE INTO kb_link_aliases(source_id,name,target_id)
   SELECT ?1,k.name,(SELECT CASE WHEN count(*)=1 THEN min(id) END FROM (
     SELECT n.id FROM kb_nodes n JOIN kb_books b ON n.book_id=b.id
     WHERE n.kind='document' AND n.title=k.name AND n.deleted_at IS NULL AND b.deleted_at IS NULL LIMIT 2
   )) FROM names k`, id, string(data))
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO kb_document_links(source_id,byte_offset,target_id,raw,label,section,line,context,created_at)
   SELECT ?1,j.value->>'Offset',coalesce(nullif(j.value->>'ID',''),a.target_id),
   j.value->>'Raw',j.value->>'Label',j.value->>'Section',j.value->>'Line',j.value->>'Context',?3
   FROM json_each(?2) j LEFT JOIN kb_link_aliases a ON a.source_id=?1 AND a.name=j.value->>'Name'`, id, string(data), time.Now().UnixMilli())
		if err != nil {
			return err
		}
	}
	_, err := tx.Exec("DELETE FROM kb_link_pending WHERE node_id=?", id)
	return err
}

// InitializeLinks 在开始服务前回填升级或导入遗留的引用。逐篇读取，事务失败仍保留待处理标记。
func InitializeLinks(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query("SELECT node_id FROM kb_link_pending")
	if err != nil {
		return err
	}
	ids, err := collect(rows, func(r scanner) (string, error) { var id string; err := r.Scan(&id); return id, err })
	if err != nil {
		return err
	}
	for _, id := range ids {
		var body string
		if err = tx.QueryRow("SELECT body FROM kb_documents WHERE node_id=?", id).Scan(&body); err != nil {
			return err
		}
		if err = syncLinks(tx, id, body); err != nil {
			return err
		}
	}
	return tx.Commit()
}
