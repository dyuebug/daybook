package knowledge

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"unicode"
)

func linkRoute(_ http.ResponseWriter, r *http.Request) (operation, error) {
	q := r.URL.Query()
	switch r.Method + " " + r.URL.Path {
	case "GET /api/knowledge/links":
		return func(tx *sql.Tx) (any, error) { return documentLinks(tx, q.Get("id")) }, nil
	case "GET /api/knowledge/links/search":
		return func(tx *sql.Tx) (any, error) { return linkSearch(tx, q) }, nil
	}
	return nil, sql.ErrNoRows
}

// 目录路径按当前归属即时计算，跨库或移动上级目录都不用重写引用。
const linkPath = `coalesce((WITH RECURSIVE path(parent_id,title,depth) AS (
 SELECT n.parent_id,n.title,1 FROM kb_nodes n WHERE n.id=(SELECT parent_id FROM kb_nodes WHERE id=v.id)
 UNION ALL SELECT n.parent_id,n.title||' / '||p.title,p.depth+1
 FROM path p JOIN kb_nodes n ON n.id=p.parent_id WHERE p.depth<64
) SELECT title FROM path ORDER BY depth DESC LIMIT 1),'')`

// 按字序扫描，避免将重复字串拼成大量通配符导致 SQLite LIKE 回溯。
func fuzzyTitle(title string, query []rune) bool {
	if len(query) == 0 {
		return true
	}
	for _, ch := range title {
		if unicode.ToLower(ch) == query[0] {
			query = query[1:]
			if len(query) == 0 {
				return true
			}
		}
	}
	return false
}

// 只有标题参与补全。精确或连续命中优先，只向客户端返回当前页的元数据。
func linkSearch(tx *sql.Tx, q url.Values) (searchPage, error) {
	f, err := parseSearch(q)
	if err != nil {
		return searchPage{}, err
	}
	rows, err := tx.Query(`SELECT id,title FROM kb_visible_edits
 ORDER BY CASE WHEN lower(title)=lower(?1) THEN 2 WHEN instr(lower(title),lower(?1))>0 THEN 1 ELSE 0 END DESC,
 edited_at DESC,id`, f.text)
	if err != nil {
		return searchPage{}, err
	}
	defer rows.Close()
	ids := []string{}
	query := []rune(strings.ToLower(f.text))
	for rows.Next() {
		var id, title string
		if err = rows.Scan(&id, &title); err != nil {
			return searchPage{}, err
		}
		if !fuzzyTitle(title, query) {
			continue
		}
		if f.offset > 0 {
			f.offset--
			continue
		}
		ids = append(ids, id)
		if len(ids) == 21 {
			break
		}
	}
	if err = rows.Close(); err != nil {
		return searchPage{}, err
	}
	if err = rows.Err(); err != nil {
		return searchPage{}, err
	}
	page, err := json.Marshal(ids)
	if err != nil {
		return searchPage{}, err
	}
	results, err := tx.Query(`SELECT v.id,v.book_id,v.book,v.title,v.edited_at,`+linkPath+`
 FROM json_each(?) j JOIN kb_visible_edits v ON v.id=j.value ORDER BY j.key`, string(page))
	if err != nil {
		return searchPage{}, err
	}
	items, err := collect(results, func(r scanner) (searchItem, error) {
		s := searchItem{Kind: "document", Tags: json.RawMessage("[]")}
		err := r.Scan(&s.ID, &s.BookID, &s.Book, &s.Title, &s.UpdatedAt, &s.Path)
		return s, err
	})
	return searchPage{Items: items[:min(20, len(items))], More: len(items) > 20, Engine: "title"}, err
}

type linkItem struct {
	ID      string `json:"id"`
	BookID  string `json:"bookId"`
	Book    string `json:"book"`
	Title   string `json:"title"`
	Path    string `json:"path"`
	Summary string `json:"summary"`
	Line    int    `json:"line"`
	Raw     string `json:"raw"`
	Label   string `json:"label"`
	Section string `json:"section"`
	Context string `json:"context"`
	Broken  bool   `json:"broken"`
	Reason  string `json:"reason"`
}
type linkPanel struct {
	SourceRevision int64      `json:"sourceRevision"`
	Outgoing       []linkItem `json:"outgoing"`
	Incoming       []linkItem `json:"incoming"`
	Related        []linkItem `json:"related"`
}

func documentLinks(tx *sql.Tx, id string) (linkPanel, error) {
	var panel linkPanel
	n, err := node(tx, id, false)
	if err != nil {
		return panel, err
	}
	if n.Kind != "document" {
		return panel, errInput
	}
	panel.SourceRevision = n.Revision
	panel.Outgoing, err = linkItems(tx, id, false)
	if err != nil {
		return panel, err
	}
	panel.Incoming, err = linkItems(tx, id, true)
	if err != nil {
		return panel, err
	}
	panel.Related, err = recommend(tx, n)
	return panel, err
}

func linkItems(tx *sql.Tx, id string, incoming bool) ([]linkItem, error) {
	join := "LEFT JOIN kb_visible_edits v ON v.id=l.target_id"
	where := "l.source_id=?"
	if incoming {
		join = "JOIN kb_visible_edits v ON v.id=l.source_id"
		where = "l.target_id=?"
	}
	rows, err := tx.Query(`SELECT coalesce(v.id,''),coalesce(v.book_id,''),coalesce(v.book,''),coalesce(v.title,''),`+linkPath+`,
 coalesce(substr(d.body,1,160),''),l.line,l.raw,l.label,l.section,l.context,l.target_id IS NULL
 FROM kb_document_links l `+join+` LEFT JOIN kb_documents d ON d.node_id=v.id
 WHERE `+where+` ORDER BY l.source_id,l.byte_offset`, id)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(r scanner) (linkItem, error) {
		var item linkItem
		var ambiguous bool
		err := r.Scan(&item.ID, &item.BookID, &item.Book, &item.Title, &item.Path, &item.Summary,
			&item.Line, &item.Raw, &item.Label, &item.Section, &item.Context, &ambiguous)
		if item.ID == "" {
			item.Broken = true
			item.Reason = "目标已删除或不可访问"
			if ambiguous {
				item.Reason = "标题不存在或重名，请重新选择文档"
			}
		}
		return item, err
	})
}

// 中文取连续两字，其他文字按单词，限制标题特征数量以控制查询工作量。
func titleKeys(title string) []string {
	keys := []string{}
	for _, word := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		chars := []rune(word)
		if len(chars) < 2 {
			continue
		}
		if unicode.Is(unicode.Han, chars[0]) {
			for i := 1; i < len(chars) && len(keys) < 12; i++ {
				keys = append(keys, string(chars[i-1:i+1]))
			}
		} else {
			keys = append(keys, word)
		}
		if len(keys) >= 12 {
			break
		}
	}
	return keys
}

func recommend(tx *sql.Tx, n Node) ([]linkItem, error) {
	keys, err := json.Marshal(titleKeys(n.Title))
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(`WITH scores AS MATERIALIZED (
  SELECT v.id,v.edited_at,
    EXISTS(SELECT 1 FROM kb_document_tags a JOIN kb_document_tags b USING(tag_id) WHERE a.node_id=?1 AND b.node_id=v.id) AS tags,
    EXISTS(SELECT 1 FROM kb_document_links a JOIN kb_document_links b USING(target_id)
      JOIN kb_visible_edits m ON m.id=a.target_id WHERE a.source_id=?1 AND b.source_id=v.id) AS common,
    EXISTS(SELECT 1 FROM kb_document_links WHERE source_id=?1 AND target_id=v.id) AS outgoing,
    EXISTS(SELECT 1 FROM kb_document_links WHERE source_id=v.id AND target_id=?1) AS incoming,
    (v.book_id=?2 AND n.parent_id IS nullif(?3,'')) AS folder,
    EXISTS(SELECT 1 FROM json_each(?4) WHERE instr(lower(v.title),value)>0) AS title_match
   FROM kb_visible_edits v JOIN kb_nodes n ON v.id=n.id WHERE v.id<>?1
 ), best AS MATERIALIZED (
  SELECT *,tags*4+common*3+outgoing*2+incoming*2+folder+title_match AS weight
  FROM scores WHERE tags OR common OR outgoing OR incoming OR folder OR title_match
  ORDER BY weight DESC,edited_at DESC,id LIMIT 6
 )
 SELECT v.id,v.book_id,v.book,v.title,`+linkPath+`,substr(d.body,1,160),
  s.tags,s.common,s.outgoing,s.incoming,s.folder,s.title_match
 FROM best s JOIN kb_visible_edits v ON s.id=v.id JOIN kb_documents d ON d.node_id=v.id
 ORDER BY s.weight DESC,s.edited_at DESC,s.id`, n.ID, n.BookID, n.ParentID, string(keys))
	if err != nil {
		return nil, err
	}
	return collect(rows, func(r scanner) (linkItem, error) {
		var item linkItem
		var tags, common, out, in, folder, title bool
		err := r.Scan(&item.ID, &item.BookID, &item.Book, &item.Title, &item.Path, &item.Summary, &tags, &common, &out, &in, &folder, &title)
		reasons := []string{}
		if tags {
			reasons = append(reasons, "共同标签")
		}
		if common {
			reasons = append(reasons, "共同引用")
		}
		if in && out {
			reasons = append(reasons, "双向链接")
		} else if in {
			reasons = append(reasons, "引用本文")
		} else if out {
			reasons = append(reasons, "本文引用")
		}
		if folder {
			reasons = append(reasons, "同一目录")
		}
		if title {
			reasons = append(reasons, "标题相近")
		}
		item.Reason = strings.Join(reasons, "、")
		return item, err
	})
}
