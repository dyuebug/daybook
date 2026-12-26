package knowledge

import (
	"database/sql"
	"errors"
	"strings"
)

type organizeLinkInput struct {
	change
	scope
	TargetID string
	Offset   *int
}

var errLinkPosition = errors.New("当前位置无法建立有效引用，请打开文档检查 Markdown 或已有链接")

// 原文仅在服务端读取。修复以版本和字节偏移锁定单次引用，不对同名文本做全局替换。
func organizeLink(tx *sql.Tx, p organizeLinkInput) (Node, error) {
	if p.ID == p.TargetID || p.TargetID == "" || p.InstanceID == "" || p.UserID == "" {
		return Node{}, errInput
	}
	doc, err := document(tx, p.ID)
	if err != nil {
		return Node{}, err
	}
	if err = p.checkScope(doc.scope); err != nil {
		return Node{}, err
	}
	if err = p.check(doc.Revision); err != nil {
		return Node{}, err
	}
	target, err := node(tx, p.TargetID, false)
	if err != nil {
		return Node{}, err
	}
	if target.Kind != "document" {
		return Node{}, errInput
	}
	body, at, err := linkedBody(tx, doc, target, p.Offset)
	if err != nil {
		return Node{}, err
	}
	if err = validateBody(body); err != nil {
		return Node{}, err
	}
	saved, err := writeDocument(tx, doc, doc.Title, body, "manual")
	if err != nil {
		return Node{}, err
	}
	// 未闭合代码围栏或其他 Markdown 上下文可能吞掉追加的引用。此时整笔回滚。
	var linked bool
	err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM kb_document_links WHERE source_id=? AND byte_offset=? AND target_id=?)", doc.ID, at, target.ID).Scan(&linked)
	if err != nil {
		return Node{}, err
	}
	if !linked {
		return Node{}, errLinkPosition
	}
	return saved.Node, nil
}

func linkedBody(tx *sql.Tx, doc Document, target Node, offset *int) (string, int, error) {
	prefix, suffix := doc.Body, ""
	label, section := target.Title, ""
	if offset == nil {
		var exists bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM kb_document_links WHERE source_id=? AND target_id=?)", doc.ID, target.ID).Scan(&exists); err != nil {
			return "", 0, err
		}
		if exists {
			return "", 0, errLinkPosition
		}
		if prefix != "" {
			nl := "\n"
			if strings.Contains(prefix, "\r\n") {
				nl = "\r\n"
			}
			prefix += nl + nl
		}
	} else {
		at := *offset
		if at < 0 || at >= len(doc.Body) {
			return "", 0, errInput
		}
		var raw string
		err := tx.QueryRow(`SELECT raw,label,section FROM kb_document_links l
   WHERE source_id=? AND byte_offset=? AND NOT EXISTS(SELECT 1 FROM kb_visible_edits v WHERE v.id=l.target_id)`, doc.ID, at).Scan(&raw, &label, &section)
		if errors.Is(err, sql.ErrNoRows) {
			return "", 0, errConflict
		}
		if err != nil {
			return "", 0, err
		}
		if !strings.HasPrefix(doc.Body[at:], raw) {
			return "", 0, errConflict
		}
		prefix, suffix = doc.Body[:at], doc.Body[at+len(raw):]
		if label == "" {
			label = target.Title
		}
	}
	if section != "" {
		section = "#" + section
	}
	if strings.ContainsAny(label, "[]\r\n") {
		label = ""
	}
	if label != "" {
		label = "|" + label
	}
	return prefix + "[[id:" + target.ID + section + label + "]]" + suffix, len(prefix), nil
}
