package knowledge

import (
	"database/sql"
	"html"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"daybook/backend/internal/storage"
)

// 标准行内相对地址（含尖括号、百分号编码、可选 title）以及附件引用定义。
// 路径仅在当前包内查找，不访问本地路径或网络。
var importMarkdown = regexp.MustCompile(`(?m)(!?)[\[]((?:\\.|[^\[\]\\\r\n])*)\](?:\([ \t]*(<[^>\r\n]+>|[^\s()]+)(?:[ \t]+(?:"[^"\r\n]*"|'[^'\r\n]*'))?[ \t]*\)|:[ \t]*(<[^>\r\n]+>|[^\s]+))`)
var importUnescape = regexp.MustCompile(`\\([\\[\]*_|\x60])`)

func importPath(src, raw string) (string, string) {
	u, err := url.Parse(strings.TrimSuffix(strings.TrimPrefix(raw, "<"), ">"))
	if err != nil || u.IsAbs() || u.Host != "" || u.Path == "" || strings.HasPrefix(u.Path, "/") {
		return "", ""
	}
	name := path.Join(path.Dir(src), u.Path)
	if !safeImportPath(name) {
		return "", ""
	}
	return name, u.Fragment
}

func (s *importSource) rewrite(n portableNode, targets map[string]string, p *importPlan) (string, error) {
	body := s.bodies[n.ID]
	matches := importMarkdown.FindAllStringSubmatchIndex(body, -1)
	if len(matches) == 0 {
		return body, nil
	}
	skip := portableProtected(body)
	var out strings.Builder
	offset := 0
	for _, m := range matches {
		if skip[m[0]] {
			continue
		}
		prior := m[0]
		for prior > 0 && body[prior-1] == '\\' {
			prior--
		}
		if (m[0]-prior)%2 != 0 {
			continue
		}
		start, end := m[6], m[7]
		reference := start < 0
		if reference {
			start, end = m[8], m[9]
		}
		raw := body[start:end]
		dest, section := importPath(n.Path, raw)
		if dest == "" {
			continue
		}
		if f := s.assets[dest]; f != nil {
			f.used = true
			out.WriteString(body[offset:start])
			out.WriteString("assets/" + f.nameOnDisk)
			offset = end
		} else if id := targets[dest]; id != "" && !reference && m[2] == m[3] {
			if link, ok := s.links[n.ID][raw]; ok {
				section = link.Section
			}
			label := html.UnescapeString(importUnescape.ReplaceAllString(body[m[4]:m[5]], "$1"))
			out.WriteString(body[offset:m[0]])
			out.WriteString("[[id:" + id)
			if section != "" && !strings.ContainsAny(section, "[]|\r\n") {
				out.WriteString("#" + section)
			}
			if label != "" && !strings.ContainsAny(label, "[]\r\n") {
				out.WriteString("|" + label)
			}
			out.WriteString("]]")
			offset = m[1]
		} else if p != nil && len(p.Warning) < 12 {
			p.Warning = append(p.Warning, n.Path+" → "+dest)
		}
		if out.Len() > maxBody {
			return "", errSize
		}
	}
	out.WriteString(body[offset:])
	if err := validateBody(out.String()); err != nil {
		return "", err
	}
	return out.String(), nil
}

func (p *importPlan) targets(preview bool) map[string]string {
	result := map[string]string{}
	for _, step := range p.Items {
		if step.Kind != "document" {
			continue
		}
		id := step.Target
		if preview && id == "" && step.Action != "skip" {
			id = strings.Repeat("x", 26)
		}
		if _, duplicate := result[step.Path]; duplicate {
			id = ""
		}
		result[step.Path] = id
	}
	return result
}

func (s *importSource) preview(p *importPlan) error {
	targets := p.targets(true)
	for _, step := range p.Items {
		if step.Kind == "document" && step.Action != "skip" {
			if _, err := s.rewrite(step.source, targets, p); err != nil {
				return err
			}
		}
	}
	p.Attachments = 0
	for _, f := range s.assets {
		if f.used {
			p.Attachments++
		}
	}
	return nil
}

func (s *importSource) importBooks(tx *sql.Tx, p *importPlan) (map[string]string, error) {
	ids := map[string]string{}
	for i, b := range s.books {
		if p.Books == 0 {
			ids[b.ID] = p.BookID
			continue
		}
		item := &p.Items[i]
		in := bookInput{Name: item.Title, Description: &b.Description}
		if b.Color != "" {
			in.Color = &b.Color
		}
		if b.Icon != "" {
			in.Icon = &b.Icon
		}
		created, err := saveBook(tx, in)
		if err != nil {
			return nil, err
		}
		ids[b.ID] = created.ID
		item.Target = created.ID
		if p.BookID == "" {
			p.BookID = created.ID
		}
		if b.CreatedAt > 0 && b.UpdatedAt > 0 {
			if _, err = tx.Exec("UPDATE kb_books SET created_at=?,updated_at=? WHERE id=?", b.CreatedAt, b.UpdatedAt, created.ID); err != nil {
				return nil, err
			}
		}
		if b.Favorite {
			enabled := true
			if _, err = setFavorite(tx, favoriteRequest{pinRequest{created.ID, &enabled}, "book"}); err != nil {
				return nil, err
			}
		}
	}
	return ids, nil
}

// 先创建整个批次的节点，再一次性写入正文。循环链接和指向后续文档的引用都能拿到稳定 ID。
func (s *importSource) insertNodes(tx *sql.Tx, p *importPlan, opt importOptions) error {
	bookIDs, err := s.importBooks(tx, p)
	if err != nil {
		return err
	}
	folders := map[string]string{"": opt.ParentID}
	for i := p.Books; i < len(p.Items); i++ {
		step := &p.Items[i]
		n := step.source
		if step.Action == "skip" {
			continue
		}
		if step.Target == "" {
			created, err := createNode(tx, createInput{bookIDs[n.BookID], folders[n.ParentID], step.Title}, n.Kind)
			if err != nil {
				return err
			}
			step.Target = created.ID
			if n.CreatedAt > 0 && n.UpdatedAt > 0 {
				if _, err = tx.Exec("UPDATE kb_nodes SET created_at=?,updated_at=? WHERE id=?", n.CreatedAt, n.UpdatedAt, created.ID); err != nil {
					return err
				}
			}
		}
		if step.Kind == "folder" {
			folders[n.ID] = step.Target
		}
	}
	return nil
}

func importMetadata(tx *sql.Tx, step importStep) error {
	enabled := true
	for _, tag := range step.source.Tags {
		var tagID string
		err := tx.QueryRow("SELECT id FROM kb_tags WHERE normalized=?", strings.ToLower(strings.TrimSpace(tag.Name))).Scan(&tagID)
		if err == sql.ErrNoRows {
			t, e := saveTag(tx, tagInput{Name: tag.Name, Color: tag.Color})
			if e != nil {
				return e
			}
			tagID = t.ID
		} else if err != nil {
			return err
		}
		if _, err = setTag(tx, tagLink{step.Target, tagID, &enabled}); err != nil {
			return err
		}
	}
	if step.source.Favorite {
		_, err := setFavorite(tx, favoriteRequest{pinRequest{step.Target, &enabled}, "document"})
		return err
	}
	return nil
}

func (s *importSource) apply(tx *sql.Tx, p *importPlan, opt importOptions, job *importProgress) error {
	if err := s.insertNodes(tx, p, opt); err != nil {
		return err
	}
	targets := p.targets(false)
	now := time.Now().UnixMilli()
	for _, f := range s.assets {
		if !f.used {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO kb_attachments(id,name,ext,mime,size,sha256,width,height,created_at,updated_at)
VALUES(?,?,?,?,?,?,?,?,?,?)`, f.id, f.Name, f.Ext, fileTypes[f.Ext], f.Size, f.SHA256, f.Width, f.Height, now, now); err != nil {
			return err
		}
	}
	var pins []importStep
	for _, step := range p.Items {
		if step.Kind != "document" || step.Action == "skip" {
			continue
		}
		body, err := s.rewrite(step.source, targets, nil)
		if err != nil {
			return err
		}
		if step.Action == "overwrite" {
			d, err := document(tx, step.Target)
			if err != nil {
				return err
			}
			if d.Revision != step.Revision {
				return errConflict
			}
			if _, err = writeDocument(tx, d, d.Title, body, "manual"); err != nil {
				return err
			}
		} else {
			if _, err = tx.Exec("INSERT INTO kb_documents(node_id,body) VALUES(?,?)", step.Target, body); err != nil {
				return err
			}
			if err = linkAttachments(tx, step.Target, 0, body); err != nil {
				return err
			}
			if strings.Contains(body, "[[") {
				if err = syncLinks(tx, step.Target, body); err != nil {
					return err
				}
			}
		}
		if err = importMetadata(tx, step); err != nil {
			return err
		}
		if step.source.PinOrder > 0 {
			pins = append(pins, step)
		}
		job.done.Add(1)
	}
	sort.SliceStable(pins, func(i, j int) bool { return pins[i].source.PinOrder < pins[j].source.PinOrder })
	enabled := true
	for _, step := range pins {
		if _, err := setPin(tx, pinRequest{step.Target, &enabled}); err != nil {
			return err
		}
	}
	_, err := storage.EnsureKnowledgeSearch(tx, false)
	return err
}
