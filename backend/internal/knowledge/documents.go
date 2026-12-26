package knowledge

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"strings"

	"daybook/backend/internal/storage"
)

type createDocumentInput struct {
	createInput
	scope
	Body string
}

type saveDocumentInput struct {
	renameInput
	scope
	Body *string
	Auto bool
}

type scope struct {
	InstanceID string `json:"instanceId"`
	UserID     string `json:"userId"`
}

// 旧客户端不带标识，沿用原有认证。新客户端携带两项，防止同一地址换库后写错实例。
func (s scope) checkScope(actual scope) error {
	if s != (scope{}) && s != actual {
		return errScope
	}
	return nil
}

func readScope(tx *sql.Tx) (scope, error) {
	var s scope
	err := tx.QueryRow("SELECT instance_id,user_id FROM kb_scope WHERE id=1").Scan(&s.InstanceID, &s.UserID)
	return s, err
}

func validateBody(body string) error {
	if len(body) > maxBody {
		return errSize
	}
	if strings.ContainsRune(body, 0) {
		return errInput
	}
	return nil
}

func document(tx *sql.Tx, id string) (Document, error) {
	n, err := node(tx, id, false)
	if err != nil {
		return Document{}, err
	}
	if n.Kind != "document" {
		return Document{}, sql.ErrNoRows
	}
	s, err := readScope(tx)
	if err != nil {
		return Document{}, err
	}
	d := Document{Node: n, scope: s}
	err = tx.QueryRow("SELECT body FROM kb_documents WHERE node_id=?", id).Scan(&d.Body)
	return d, err
}

func createDocument(tx *sql.Tx, p createDocumentInput) (Document, error) {
	return createDocumentWithID(tx, p, "")
}

// 副本使用同一草稿版本的稳定请求号。若副本已被编辑或移除，重试不能新建或覆盖。
type createRequest struct {
	createDocumentInput
	RequestID string
}

func createRequested(tx *sql.Tx, p createRequest) (Document, error) {
	if p.RequestID == "" {
		return createDocument(tx, p.createDocumentInput)
	}
	if len(p.RequestID) < 16 || len(p.RequestID) > 180 || p.InstanceID == "" || p.UserID == "" {
		return Document{}, errInput
	}
	actual, err := readScope(tx)
	if err != nil {
		return Document{}, err
	}
	if actual != p.scope {
		return Document{}, errScope
	}
	key := sha256.Sum256([]byte(actual.InstanceID + "\x00" + actual.UserID + "\x00" + p.RequestID))
	id := fmt.Sprintf("copy-%x", key[:16])
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM kb_nodes WHERE id=?)", id).Scan(&exists); err != nil {
		return Document{}, err
	}
	if exists {
		d, e := document(tx, id)
		if e != nil || d.Title != strings.TrimSpace(p.Title) || d.Body != p.Body || d.BookID != p.BookID || d.ParentID != p.ParentID {
			return Document{}, errConflict
		}
		return d, nil
	}
	return createDocumentWithID(tx, p.createDocumentInput, id)
}

func createDocumentWithID(tx *sql.Tx, p createDocumentInput, id string) (Document, error) {
	if err := validateBody(p.Body); err != nil {
		return Document{}, err
	}
	s, err := readScope(tx)
	if err != nil {
		return Document{}, err
	}
	if err = p.checkScope(s); err != nil {
		return Document{}, err
	}
	var n Node
	if id == "" {
		n, err = createNode(tx, p.createInput, "document")
	} else {
		n, err = createNodeWithID(tx, p.createInput, "document", id)
	}
	if err != nil {
		return Document{}, err
	}
	_, err = tx.Exec("INSERT INTO kb_documents(node_id,body) VALUES(?,?)", n.ID, p.Body)
	if err == nil {
		err = linkAttachments(tx, n.ID, 0, p.Body)
	}
	if err == nil && strings.Contains(p.Body, "[[") {
		err = syncLinks(tx, n.ID, p.Body)
	}
	if err == nil {
		_, err = storage.EnsureKnowledgeSearch(tx, false)
	}
	return Document{Node: n, scope: s, Body: p.Body}, err
}

// 标题、正文和移动共用节点修订号。缺失 body 不能被解释为清空正文。
func saveDocument(tx *sql.Tx, p saveDocumentInput) (Document, error) {
	title := strings.TrimSpace(p.Title)
	if !validTitle(title) || p.Body == nil {
		return Document{}, errInput
	}
	if err := validateBody(*p.Body); err != nil {
		return Document{}, err
	}
	d, err := document(tx, p.ID)
	if err != nil {
		return Document{}, err
	}
	if err = p.checkScope(d.scope); err != nil {
		return Document{}, err
	}
	if err = p.check(d.Revision); err != nil {
		return Document{}, err
	}
	reason := "manual"
	if p.Auto {
		reason = "auto"
	}
	return writeDocument(tx, d, title, *p.Body, reason)
}

// 仅在校验客户端 revision 后调用。恢复即使内容相同也要生成独立记录。
func writeDocument(tx *sql.Tx, d Document, title, body, reason string) (Document, error) {
	if d.Title == title && d.Body == body && reason != "restore" {
		return d, nil
	}
	last, err := preserveCurrent(tx, d, reason)
	if err != nil {
		return Document{}, err
	}
	n, err := updateTitle(tx, change{d.ID, d.Revision}, title)
	if err != nil {
		return Document{}, err
	}
	if d.Body != body {
		if err = linkAttachments(tx, d.ID, 0, body); err != nil {
			return Document{}, err
		}
		if err = changed(tx.Exec("UPDATE kb_documents SET body=? WHERE node_id=?", body, d.ID)); err != nil {
			return Document{}, err
		}
		if strings.Contains(body, "[[") || strings.Contains(d.Body, "[[") {
			if err = syncLinks(tx, d.ID, body); err != nil {
				return Document{}, err
			}
		}
	}
	edited := d.Title != title || d.Body != body
	d.Node, d.Body = n, body
	if reason != "auto" || n.UpdatedAt-last >= snapshotInterval || n.UpdatedAt < last {
		err = snapshot(tx, d, reason)
	}
	if err == nil {
		_, err = storage.EnsureKnowledgeSearch(tx, false)
	}
	if err == nil && edited {
		recordEdit(tx, n)
	}
	return d, err
}
