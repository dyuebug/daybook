package knowledge

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type note struct {
	ID         string   `json:"id"`
	Body       string   `json:"body"`
	Pinned     bool     `json:"pinned"`
	Revision   int64    `json:"revision"`
	CreatedAt  int64    `json:"createdAt"`
	UpdatedAt  int64    `json:"updatedAt"`
	DeletedAt  *int64   `json:"deletedAt,omitempty"`
	DocumentID string   `json:"documentId,omitempty"`
	TagIDs     []string `json:"tagIds"`
	Truncated  bool     `json:"truncated,omitempty"`
}

type noteInput struct {
	change
	scope
	Body, RequestID string
	TagIDs          []string
}

func noteRoute(w http.ResponseWriter, r *http.Request) (operation, error) {
	q := r.URL.Query()
	switch r.Method + " " + r.URL.Path {
	case "GET /api/knowledge/notes":
		return func(tx *sql.Tx) (any, error) { return listNotes(tx, q) }, nil
	case "GET /api/knowledge/note":
		return func(tx *sql.Tx) (any, error) { return getNote(tx, q.Get("id")) }, nil
	case "POST /api/knowledge/notes/save":
		return post(w, r, saveNote)
	case "POST /api/knowledge/notes/pin":
		return post(w, r, noteChange("pin"))
	case "POST /api/knowledge/notes/delete":
		return post(w, r, noteChange("delete"))
	case "POST /api/knowledge/notes/restore":
		return post(w, r, noteChange("restore"))
	case "POST /api/knowledge/notes/convert":
		return post(w, r, convertNote)
	}
	return nil, sql.ErrNoRows
}

const noteColumns = `n.id,n.pinned,n.revision,n.created_at,n.updated_at,n.deleted_at,coalesce(n.document_id,''),
 (SELECT json_group_array(tag_id ORDER BY tag_id) FROM kb_note_tags WHERE note_id=n.id)`

func scanNote(row scanner) (note, error) {
	var n note
	var ids string
	err := row.Scan(&n.ID, &n.Pinned, &n.Revision, &n.CreatedAt, &n.UpdatedAt, &n.DeletedAt, &n.DocumentID, &ids, &n.Body, &n.Truncated)
	if err == nil {
		err = json.Unmarshal([]byte(ids), &n.TagIDs)
	}
	return n, err
}
func getNote(tx *sql.Tx, id string) (note, error) {
	return scanNote(tx.QueryRow("SELECT "+noteColumns+",n.body,0 FROM kb_notes n WHERE n.id=?", id))
}

func listNotes(tx *sql.Tx, q url.Values) (any, error) {
	owner, err := readScope(tx)
	if err != nil {
		return nil, err
	}
	var from, to, offset int64
	for k, v := range map[string]*int64{"from": &from, "to": &to, "offset": &offset} {
		if s := q.Get(k); s != "" {
			*v, err = strconv.ParseInt(s, 10, 64)
			if err != nil || *v < 0 {
				return nil, errInput
			}
		}
	}
	keyword := strings.TrimSpace(q.Get("q"))
	if (to > 0 && from >= to) || utf8.RuneCountInString(keyword) > 200 || strings.ContainsRune(keyword, 0) {
		return nil, errInput
	}
	visibility, order := "n.deleted_at IS NULL", "n.pinned DESC,n.created_at DESC,n.id"
	if q.Get("deleted") == "1" {
		visibility, order = "n.deleted_at IS NOT NULL", "n.deleted_at DESC,n.id"
	}
	rows, err := tx.Query("SELECT "+noteColumns+`,substr(n.body,1,2048),length(n.body)>2048 FROM kb_notes n
 WHERE `+visibility+` AND n.created_at>=?1 AND (?2=0 OR n.created_at<?2)
 AND (?3='' OR EXISTS(SELECT 1 FROM kb_note_tags WHERE note_id=n.id AND tag_id=?3))
 AND (?4='' OR instr(lower(n.body),lower(?4))>0)
 ORDER BY `+order+" LIMIT 21 OFFSET ?5", from, to, q.Get("tagId"), keyword, offset)
	if err != nil {
		return nil, err
	}
	items, err := collect(rows, scanNote)
	if err != nil {
		return nil, err
	}
	return map[string]any{"instanceId": owner.InstanceID, "userId": owner.UserID, "items": items[:min(20, len(items))], "more": len(items) > 20}, nil
}

func saveNote(tx *sql.Tx, p noteInput) (note, error) {
	if err := validateBody(p.Body); err != nil {
		return note{}, err
	}
	if strings.TrimSpace(p.Body) == "" || len(p.TagIDs) > 64 || len(p.RequestID) > 128 {
		return note{}, errInput
	}
	actual, err := readScope(tx)
	if err != nil {
		return note{}, err
	}
	if err = p.checkScope(actual); err != nil {
		return note{}, err
	}
	now := time.Now().UnixMilli()
	slices.Sort(p.TagIDs)
	p.TagIDs = slices.Compact(p.TagIDs)
	if p.ID == "" {
		if p.Revision != 0 {
			return note{}, errInput
		}
		if p.RequestID == "" {
			p.RequestID = rand.Text()
		}
		// 提交成功后响应丢失，只有同一请求和相同内容才能重放为成功。
		var prior string
		err = tx.QueryRow("SELECT id FROM kb_notes WHERE request_id=?", p.RequestID).Scan(&prior)
		if err == nil {
			prev, e := getNote(tx, prior)
			if e != nil {
				return note{}, e
			}
			if prev.DeletedAt != nil || prev.Body != p.Body || !slices.Equal(prev.TagIDs, p.TagIDs) {
				return note{}, errConflict
			}
			return prev, nil
		}
		if err != sql.ErrNoRows {
			return note{}, err
		}
		p.ID = rand.Text()
		_, err = tx.Exec("INSERT INTO kb_notes(id,request_id,body,created_at,updated_at) VALUES(?,?,?,?,?)", p.ID, p.RequestID, p.Body, now, now)
	} else {
		err = changed(tx.Exec(`UPDATE kb_notes SET body=?,updated_at=?,revision=revision+1
   WHERE id=? AND revision=? AND deleted_at IS NULL`, p.Body, now, p.ID, p.Revision))
		if err == nil {
			_, err = tx.Exec("DELETE FROM kb_note_tags WHERE note_id=?", p.ID)
		}
	}
	if err != nil {
		return note{}, err
	}
	for _, tagID := range p.TagIDs {
		if err = changed(tx.Exec("INSERT INTO kb_note_tags(note_id,tag_id) SELECT ?,id FROM kb_tags WHERE id=?", p.ID, tagID)); err != nil {
			return note{}, err
		}
	}
	if err = updateRefs(tx, p.ID, 0, p.Body, true); err != nil {
		return note{}, err
	}
	return getNote(tx, p.ID)
}

func noteChange(action string) func(*sql.Tx, change) (note, error) {
	return func(tx *sql.Tx, p change) (note, error) {
		var err error
		switch action {
		case "pin":
			err = changed(tx.Exec("UPDATE kb_notes SET pinned=1-pinned,revision=revision+1 WHERE id=? AND revision=? AND deleted_at IS NULL", p.ID, p.Revision))
		case "delete":
			err = changed(tx.Exec("UPDATE kb_notes SET deleted_at=?,revision=revision+1 WHERE id=? AND revision=? AND deleted_at IS NULL", time.Now().UnixMilli(), p.ID, p.Revision))
		case "restore":
			err = changed(tx.Exec("UPDATE kb_notes SET deleted_at=NULL,revision=revision+1 WHERE id=? AND revision=? AND deleted_at IS NOT NULL", p.ID, p.Revision))
		}
		if err != nil {
			return note{}, err
		}
		return getNote(tx, p.ID)
	}
}

type noteConversion struct {
	change
	createInput
	Keep *bool
}

// 与文档创建、标签复制、附件解析、搜索索引和原笔记处理共用同一事务。
// document_id 在软删除后也保留，避免重复提交产生多篇文档。
func convertNote(tx *sql.Tx, p noteConversion) (Document, error) {
	n, err := getNote(tx, p.ID)
	if err != nil {
		return Document{}, err
	}
	if p.Keep == nil {
		return Document{}, errInput
	}
	if n.DocumentID != "" {
		return document(tx, n.DocumentID)
	}
	if n.DeletedAt != nil {
		return Document{}, sql.ErrNoRows
	}
	if err = p.check(n.Revision); err != nil {
		return Document{}, err
	}
	d, err := createDocument(tx, createDocumentInput{createInput: p.createInput, Body: n.Body})
	if err != nil {
		return Document{}, err
	}
	if err = changed(tx.Exec("UPDATE kb_nodes SET created_at=? WHERE id=?", n.CreatedAt, d.ID)); err != nil {
		return Document{}, err
	}
	d.CreatedAt = n.CreatedAt
	if _, err = tx.Exec(`INSERT INTO kb_document_tags(node_id,tag_id,created_at)
 SELECT ?,tag_id,? FROM kb_note_tags WHERE note_id=?`, d.ID, d.UpdatedAt, n.ID); err != nil {
		return Document{}, err
	}
	var deleted any
	if !*p.Keep {
		deleted = time.Now().UnixMilli()
	}
	err = changed(tx.Exec(`UPDATE kb_notes SET document_id=?,deleted_at=?,revision=revision+1
 WHERE id=? AND revision=? AND document_id IS NULL AND deleted_at IS NULL`, d.ID, deleted, n.ID, n.Revision))
	return d, err
}
