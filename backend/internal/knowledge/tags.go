package knowledge

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var errTagExists = errors.New("已有同名标签，请选择已有标签或合并")

type tag struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Color    string `json:"color"`
	Count    int    `json:"count"`
	Assigned bool   `json:"assigned"`
}

type tagInput struct{ ID, Name, Color string }
type tagLink struct {
	ID, TagID string
	Enabled   *bool
}
type tagAction struct{ ID, TargetID string }

func tags(tx *sql.Tx, q, documentID string) ([]tag, error) {
	if utf8.RuneCountInString(q) > 200 {
		return nil, errInput
	}
	rows, err := tx.Query(`WITH usage AS (
    SELECT dt.tag_id,count(*) AS uses FROM kb_document_tags dt
    JOIN kb_nodes n ON n.id=dt.node_id JOIN kb_books b ON b.id=n.book_id
    WHERE n.deleted_at IS NULL AND b.deleted_at IS NULL GROUP BY dt.tag_id
 )
 SELECT t.id,t.name,t.color,coalesce(u.uses,0),
    EXISTS(SELECT 1 FROM kb_document_tags WHERE node_id=? AND tag_id=t.id)
 FROM kb_tags t LEFT JOIN usage u ON u.tag_id=t.id
 WHERE instr(t.normalized,?)>0 ORDER BY 4 DESC,t.normalized,t.id`, documentID, strings.ToLower(strings.TrimSpace(q)))
	if err != nil {
		return nil, err
	}
	return collect(rows, func(r scanner) (tag, error) {
		var v tag
		err := r.Scan(&v.ID, &v.Name, &v.Color, &v.Count, &v.Assigned)
		return v, err
	})
}

func saveTag(tx *sql.Tx, p tagInput) (tag, error) {
	p.Name = strings.TrimSpace(p.Name)
	if !validTitle(p.Name) || utf8.RuneCountInString(p.Name) > 64 {
		return tag{}, errInput
	}
	if p.Color == "" {
		p.Color = "#12654e"
		if p.ID != "" {
			if err := tx.QueryRow("SELECT color FROM kb_tags WHERE id=?", p.ID).Scan(&p.Color); err != nil {
				return tag{}, err
			}
		}
	}
	if !colorPattern.MatchString(p.Color) {
		return tag{}, errInput
	}
	norm := strings.ToLower(p.Name)
	var duplicate bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM kb_tags WHERE normalized=? AND id<>?)", norm, p.ID).Scan(&duplicate); err != nil {
		return tag{}, err
	}
	if duplicate {
		return tag{}, errTagExists
	}
	now := time.Now().UnixMilli()
	var err error
	if p.ID == "" {
		p.ID = rand.Text()
		_, err = tx.Exec("INSERT INTO kb_tags(id,name,normalized,color,created_at,updated_at) VALUES(?,?,?,?,?,?)", p.ID, p.Name, norm, p.Color, now, now)
	} else {
		err = changed(tx.Exec("UPDATE kb_tags SET name=?,normalized=?,color=?,updated_at=? WHERE id=?", p.Name, norm, p.Color, now, p.ID))
	}
	if err != nil {
		return tag{}, err
	}
	var t = tag{ID: p.ID, Name: p.Name, Color: p.Color}
	err = tx.QueryRow(`SELECT count(*) FROM kb_document_tags dt JOIN kb_nodes n ON n.id=dt.node_id JOIN kb_books b ON n.book_id=b.id
 WHERE dt.tag_id=? AND n.deleted_at IS NULL AND b.deleted_at IS NULL`, p.ID).Scan(&t.Count)
	return t, err
}

func ensureTag(tx *sql.Tx, id string) error {
	var exists int
	return tx.QueryRow("SELECT 1 FROM kb_tags WHERE id=?", id).Scan(&exists)
}

// 导入及 AI 确认均按已有规范复用标签，保留原始拼写和颜色。
func assignTagByName(tx *sql.Tx, nodeID, name, color string) error {
	var id string
	err := tx.QueryRow("SELECT id FROM kb_tags WHERE normalized=?", strings.ToLower(strings.TrimSpace(name))).Scan(&id)
	if err == sql.ErrNoRows {
		t, e := saveTag(tx, tagInput{Name: name, Color: color})
		if e != nil {
			return e
		}
		id = t.ID
	} else if err != nil {
		return err
	}
	enabled := true
	_, err = setTag(tx, tagLink{nodeID, id, &enabled})
	return err
}

func setTag(tx *sql.Tx, p tagLink) (bool, error) {
	if p.Enabled == nil {
		return false, errInput
	}
	n, err := node(tx, p.ID, false)
	if err != nil {
		return false, err
	}
	if n.Kind != "document" {
		return false, errInput
	}
	if err = ensureTag(tx, p.TagID); err != nil {
		return false, err
	}
	if *p.Enabled {
		_, err = tx.Exec("INSERT OR IGNORE INTO kb_document_tags(node_id,tag_id,created_at) VALUES(?,?,?)", p.ID, p.TagID, time.Now().UnixMilli())
	} else {
		_, err = tx.Exec("DELETE FROM kb_document_tags WHERE node_id=? AND tag_id=?", p.ID, p.TagID)
	}
	return err == nil, err
}

// 合并也迁移回收站的关联。目标已有的关联保留原始时间。
func removeTag(merge bool) func(*sql.Tx, tagAction) (bool, error) {
	return func(tx *sql.Tx, p tagAction) (bool, error) {
		if p.ID == "" || p.ID == p.TargetID || merge != (p.TargetID != "") {
			return false, errInput
		}
		if merge {
			if err := ensureTag(tx, p.TargetID); err != nil {
				return false, err
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO kb_note_tags(note_id,tag_id)
    SELECT note_id,? FROM kb_note_tags WHERE tag_id=?`, p.TargetID, p.ID); err != nil {
				return false, err
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO kb_document_tags(node_id,tag_id,created_at)
    SELECT node_id,?,created_at FROM kb_document_tags WHERE tag_id=?`, p.TargetID, p.ID); err != nil {
				return false, err
			}
		}
		err := changed(tx.Exec("DELETE FROM kb_tags WHERE id=?", p.ID))
		return err == nil, err
	}
}
