package knowledge

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"strings"
	"unicode"
)

type markdownEntry struct{ name, body string }

var errBundleSize = errors.New("导出包含的文档过多，请改为仅导出当前文档")

// 标题可包含路径分隔符、控制文件名等，生成单层安全文件名。不信任导入的 ID。
func markdownFilename(title, id string) string {
	var name strings.Builder
	for _, r := range title {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			name.WriteRune(r)
		} else {
			name.WriteByte('-')
		}
		if name.Len() >= 100 {
			break
		}
	}
	sum := sha256.Sum256([]byte(id))
	return name.String() + "--" + hex.EncodeToString(sum[:10]) + ".md"
}

func sectionSlug(section string) string {
	s := strings.ToLower(strings.Join(strings.Fields(section), "-"))
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' || r == '_' {
			return r
		}
		return -1
	}, s)
}

var mdEscape = strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "`", "\\`", "|", "\\|")

func exportMarkdown(tx *sql.Tx, doc Document, root string) (string, error) {
	if !strings.Contains(doc.Body, "[[") {
		return doc.Body, nil
	}
	rows, err := tx.Query(`SELECT l.byte_offset,l.raw,l.label,l.section,coalesce(v.id,''),coalesce(v.title,'')
 FROM kb_document_links l LEFT JOIN kb_visible_edits v ON v.id=l.target_id
 WHERE l.source_id=? ORDER BY l.byte_offset`, doc.ID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var out strings.Builder
	offset := 0
	for rows.Next() {
		var start int
		var raw, label, section, id, title string
		if err := rows.Scan(&start, &raw, &label, &section, &id, &title); err != nil {
			return "", err
		}
		if start < offset || start > len(doc.Body) || len(raw) < 5 || !strings.HasPrefix(doc.Body[start:], raw) {
			return "", errConflict
		}
		out.WriteString(doc.Body[offset:start])
		offset = start + len(raw)
		if label == "" {
			label = title
		}
		if id == "" && label == "" {
			label = raw[2 : len(raw)-2]
		}
		label = mdEscape.Replace(html.EscapeString(label))
		if id == "" {
			out.WriteString(label + "（失效链接）")
			continue
		}
		path := markdownFilename(title, id)
		if id == root {
			path = "document.md"
		}
		if section != "" {
			path += "#" + sectionSlug(section)
		}
		out.WriteString("[" + label + "](" + path + ")")
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	out.WriteString(doc.Body[offset:])
	return out.String(), nil
}

// 单篇模式仅替换路径。显式选择关联导出后只扩展一层，避免循环引用及隐式导出整库。
func exportBundle(tx *sql.Tx, id string, linked bool) (bundle, error) {
	var result bundle
	ids := []string{id}
	if linked {
		rows, err := tx.Query(`SELECT DISTINCT v.id FROM kb_document_links l JOIN kb_visible_edits v ON v.id=l.target_id
   WHERE l.source_id=?1 AND v.id<>?1 ORDER BY v.id LIMIT 513`, id)
		if err != nil {
			return result, err
		}
		others, err := collect(rows, func(r scanner) (string, error) { var doc string; err := r.Scan(&doc); return doc, err })
		if err != nil {
			return result, err
		}
		if len(others) > 512 {
			return result, errBundleSize
		}
		ids = append(ids, others...)
	}
	total := 0
	for _, docID := range ids {
		doc, err := document(tx, docID)
		if err != nil {
			return result, err
		}
		body, err := exportMarkdown(tx, doc, id)
		if err != nil {
			return result, err
		}
		total += len(body)
		if total > 64<<20 {
			return result, errBundleSize
		}
		name := "document.md"
		if doc.ID != id {
			name = markdownFilename(doc.Title, doc.ID)
		}
		result.docs = append(result.docs, markdownEntry{name, body})
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return result, err
	}
	rows, err := tx.Query("SELECT "+attachmentColumns+` FROM kb_attachments a WHERE a.id IN (
 SELECT l.attachment_id FROM kb_document_attachments l JOIN json_each(?) j ON j.value=l.node_id) ORDER BY a.id`, string(data))
	if err != nil {
		return result, err
	}
	result.files, err = collect(rows, scanAttachment)
	return result, err
}
