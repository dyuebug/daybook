package knowledge

import (
	"database/sql"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"daybook/backend/internal/webapi"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

var errPortableMissing = errors.New("有附件未登记、缺失或正在删除，请核对附件后重试")
var portableAssetPattern = regexp.MustCompile(`(?m)(?:\]\(\s*<?|^ {0,3}\[[^\]\n]+\]:[ \t]*<?)(assets/[a-f0-9]{32}\.[a-z0-9]+)(?:[\s>)]|$)`)

// 导入、导出共用代码区间，坐标和正则匹配统一为 UTF-8 字节偏移。
func portableProtected(body string) []bool {
	doc := markdownParser.Parse(text.NewReader([]byte(body)))
	skip := make([]bool, len(body))
	protect := func(start, end int) {
		for i := max(start, 0); i < min(end, len(body)); i++ {
			skip[i] = true
		}
	}
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch nd := n.(type) {
		case *ast.CodeBlock, *ast.FencedCodeBlock, *ast.HTMLBlock:
			lines := n.Lines()
			for i := 0; i < lines.Len(); i++ {
				s := lines.At(i)
				protect(s.Start, s.Stop)
			}
		case *ast.Text:
			if _, ok := nd.Parent().(*ast.CodeSpan); ok {
				protect(nd.Segment.Start, nd.Segment.Stop)
			}
		}
		return ast.WalkContinue, nil
	})
	return skip
}

func portableAssets(body, src string, paths map[string]bool) (string, error) {
	matches := portableAssetPattern.FindAllStringSubmatchIndex(body, -1)
	if len(matches) == 0 {
		return body, nil
	}
	skip := portableProtected(body)
	var out strings.Builder
	offset := 0
	for _, p := range matches {
		if skip[p[2]] {
			continue
		}
		raw := body[p[2]:p[3]]
		if !paths[raw] {
			return "", errPortableMissing
		}
		out.WriteString(body[offset:p[2]])
		out.WriteString(portableRelative(src, raw))
		offset = p[3]
	}
	out.WriteString(body[offset:])
	return out.String(), nil
}

func portableText(s string) string { return mdEscape.Replace(html.EscapeString(s)) }

func portableBody(tx *sql.Tx, body string, n *portableNode, paths map[string]string, m *portableManifest) (string, error) {
	if !strings.Contains(body, "[[") {
		return body, nil
	}
	rows, err := tx.Query(`SELECT l.byte_offset,l.raw,l.label,l.section,coalesce(v.id,''),coalesce(v.title,'')
 FROM kb_document_links l LEFT JOIN kb_nodes v ON v.id=(SELECT id FROM kb_visible_edits WHERE id=l.target_id)
 WHERE l.source_id=? ORDER BY l.byte_offset`, n.ID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var out strings.Builder
	offset := 0
	for rows.Next() {
		var start int
		var raw, title string
		item := portableLink{SourceID: n.ID}
		if err := rows.Scan(&start, &raw, &item.Label, &item.Section, &item.TargetID, &title); err != nil {
			return "", err
		}
		if start < offset || start > len(body) || len(raw) < 5 || !strings.HasPrefix(body[start:], raw) {
			return "", errConflict
		}
		out.WriteString(body[offset:start])
		offset = start + len(raw)
		if item.Label == "" {
			item.Label = title
		}
		if item.TargetID == "" {
			if item.Label == "" {
				item.Label = raw[2 : len(raw)-2]
			}
			out.WriteString(portableText(item.Label) + "（失效链接）")
		} else {
			target := paths[item.TargetID]
			if target == "" {
				target = markdownFilename(title, item.TargetID)
			}
			item.Path = portableRelative(n.Path, target)
			if item.Section != "" {
				item.Path += "#" + sectionSlug(item.Section)
			}
			out.WriteString("[" + portableText(item.Label) + "](" + item.Path + ")")
		}
		m.Links = append(m.Links, item)
		if len(m.Links) > 100000 || out.Len() > 2304<<10 {
			return "", errPortableSize
		}
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	out.WriteString(body[offset:])
	return out.String(), nil
}

func portableTags(tx *sql.Tx, ids string, nodes []portableNode, positions []int) error {
	rows, err := tx.Query(`SELECT j.key,t.id,t.name,t.color FROM json_each(?) j
 CROSS JOIN kb_document_tags d ON d.node_id=j.value JOIN kb_tags t ON t.id=d.tag_id
 ORDER BY j.key,t.normalized`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var i int
		var tag portableTag
		if err := rows.Scan(&i, &tag.ID, &tag.Name, &tag.Color); err != nil {
			return err
		}
		n := &nodes[positions[i]]
		n.Tags = append(n.Tags, tag)
	}
	return rows.Err()
}

func portablePrefix(n *portableNode, meta bool) {
	n.Prefix = "# " + portableText(n.Title) + "\n\n"
	if !meta {
		return
	}
	if len(n.Tags) > 0 {
		labels := []string{}
		for _, t := range n.Tags {
			labels = append(labels, portableText(t.Name))
		}
		n.Prefix += "> 标签 · " + strings.Join(labels, "、") + "  \n"
	}
	date := func(ts int64) string { return time.UnixMilli(ts).UTC().Format(time.RFC3339) }
	n.Prefix += "> 创建于 " + date(n.CreatedAt) + " · 修改于 " + date(n.UpdatedAt) + "\n\n"
}

func portableFiles(tx *sql.Tx, ids string) ([]attachment, error) {
	rows, err := tx.Query("SELECT "+attachmentColumns+` FROM kb_attachments a WHERE a.id IN (
 SELECT l.attachment_id FROM json_each(?) j CROSS JOIN kb_document_attachments l ON j.value=l.node_id) ORDER BY a.id`, ids)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanAttachment)
}

func portableBundle(tx *sql.Tx, q url.Values) (bundle, error) {
	var b bundle
	m, err := portableSelection(tx, q)
	if err != nil {
		return b, err
	}
	meta, personal := q.Get("meta") == "1", q.Get("personal") == "1"
	single := q.Get("scope") == "single" || q.Get("scope") == "markdown"
	if single && len(m.Nodes) != 1 {
		return b, errInput
	}
	paths := map[string]string{}
	ids := []string{}
	positions := []int{}
	for i, n := range m.Nodes {
		if n.Kind == "document" {
			paths[n.ID] = n.Path
			ids = append(ids, n.ID)
			positions = append(positions, i)
		}
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return b, err
	}
	selected := string(data)
	b.files, err = portableFiles(tx, selected)
	if err != nil {
		return b, err
	}
	assets := map[string]bool{}
	var total int64
	for _, a := range b.files {
		if a.Pending || !safeFile(a) {
			return b, errPortableMissing
		}
		total += a.Size
		assets[a.Path] = true
		m.Attachments = append(m.Attachments, portableAsset{a.ID, a.Name, a.Path, a.SHA256, a.Size})
	}
	if len(b.files)+len(m.Nodes)+len(m.Books)+1 > portableItemLimit {
		return b, errPortableSize
	}
	indices := map[string]*strings.Builder{}
	for i := range m.Books {
		bk := &m.Books[i]
		if !meta {
			bk.CreatedAt, bk.UpdatedAt = 0, 0
		}
		toc := &strings.Builder{}
		toc.WriteString("# " + portableText(bk.Name) + "\n\n")
		indices[bk.ID] = toc
	}
	if meta {
		if err = portableTags(tx, selected, m.Nodes, positions); err != nil {
			return b, err
		}
	}
	b.docs = make([]markdownEntry, len(m.Nodes), len(m.Nodes)+len(m.Books)+1)
	for i := range m.Nodes {
		n := &m.Nodes[i]
		if !meta {
			n.CreatedAt, n.UpdatedAt = 0, 0
		}
		if n.Kind != "document" {
			// 空目录也写入 ZIP，离线解压时能看到完整结构。
			b.docs[i] = markdownEntry{name: n.Path + "/"}
		} else if !single {
			_, href, _ := strings.Cut(n.Path, "/")
			indices[n.BookID].WriteString("- [" + portableText(n.Title) + "](" + href + ")\n")
		}
	}
	// 按 JSON 数组下标写回原目录顺序，正文逐行处理，避免 SQLite 排序整批正文。
	rows, err := tx.Query(`SELECT j.key,d.body,
 CASE WHEN ?2 THEN EXISTS(SELECT 1 FROM kb_favorites WHERE node_id=d.node_id) ELSE 0 END,
 CASE WHEN ?2 THEN coalesce((SELECT sort_order FROM kb_pins WHERE node_id=d.node_id),0) ELSE 0 END
 FROM json_each(?1) j CROSS JOIN kb_documents d ON d.node_id=j.value`, selected, personal)
	if err != nil {
		return b, err
	}
	defer rows.Close()
	textSize, read := 0, 0
	for rows.Next() {
		var index int
		var raw string
		var favorite bool
		var order int64
		if err = rows.Scan(&index, &raw, &favorite, &order); err != nil {
			return b, err
		}
		i := positions[index]
		n := &m.Nodes[i]
		n.Favorite, n.PinOrder = favorite, order
		portablePrefix(n, meta)
		body, err := portableBody(tx, raw, n, paths, &m)
		if err != nil {
			return b, err
		}
		body, err = portableAssets(body, n.Path, assets)
		if err != nil {
			return b, err
		}
		content := n.Prefix + body
		textSize += len(body)
		total += int64(len(content))
		if len(body) > maxBody || textSize > 64<<20 || len(content) > 2304<<10 || total > 512<<20 {
			return b, errPortableSize
		}
		n.SHA256 = portableHash(content)
		b.docs[i] = markdownEntry{n.Path, content}
		read++
	}
	if err := rows.Err(); err != nil {
		return b, err
	}
	if read != len(ids) {
		return b, sql.ErrNoRows
	}
	if q.Get("scope") == "markdown" {
		return b, nil
	}
	if !single {
		for _, bk := range m.Books {
			toc := indices[bk.ID].String()
			total += int64(len(toc))
			b.docs = append(b.docs, markdownEntry{bk.Path + "/README.md", toc})
		}
	}
	data, err = json.Marshal(m)
	if err != nil {
		return b, err
	}
	if len(data) > 32<<20 || total+int64(len(data)) > 512<<20 {
		return b, errPortableSize
	}
	b.docs = append(b.docs, markdownEntry{"manifest.json", string(data)})
	return b, nil
}

func portableHTTP(db *sql.DB, dir string, w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		replyError(w, sql.ErrNoRows)
		return
	}
	q := r.URL.Query()
	w.Header().Set("Cache-Control", "no-store")
	value, err := execute(r.Context(), db, func(tx *sql.Tx) (any, error) {
		switch r.URL.Path {
		case "/api/knowledge/portable/tree":
			if q.Get("bookId") == "" {
				return nil, errInput
			}
			return portableTree(tx, q.Get("bookId"))
		case "/api/knowledge/portable":
			return portableBundle(tx, q)
		}
		return nil, sql.ErrNoRows
	})
	if err != nil {
		switch err {
		case errPortableMissing:
			webapi.Fail(w, 409, err.Error())
		case errPortableSize:
			webapi.Fail(w, 413, err.Error())
		default:
			replyError(w, err)
		}
		return
	}
	b, ok := value.(bundle)
	if !ok {
		webapi.Reply(w, value)
		return
	}
	if q.Get("scope") == "markdown" {
		w.Header().Set("Content-Disposition", `attachment; filename="document.md"`)
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		io.WriteString(w, b.docs[0].body)
		return
	}
	serveBundle(b, dir, w, r, 256<<20)
}
