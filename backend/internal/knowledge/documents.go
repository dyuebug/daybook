package knowledge

import (
	"database/sql"
	"strings"
)

type createDocumentInput struct {
	createInput
	Body string
}

type saveDocumentInput struct {
	renameInput
	Body *string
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
	d := Document{Node: n}
	err = tx.QueryRow("SELECT body FROM kb_documents WHERE node_id=?", id).Scan(&d.Body)
	return d, err
}

func createDocument(tx *sql.Tx, p createDocumentInput) (Document, error) {
	if err := validateBody(p.Body); err != nil {
		return Document{}, err
	}
	n, err := createNode(tx, p.createInput, "document")
	if err != nil {
		return Document{}, err
	}
	_, err = tx.Exec("INSERT INTO kb_documents(node_id,body) VALUES(?,?)", n.ID, p.Body)
	return Document{n, p.Body}, err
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
	if err = p.check(d.Revision); err != nil {
		return Document{}, err
	}
	if d.Title == title && d.Body == *p.Body {
		return d, nil
	}
	n, err := updateTitle(tx, p.change, title)
	if err != nil {
		return Document{}, err
	}
	if d.Body != *p.Body {
		err = changed(tx.Exec("UPDATE kb_documents SET body=? WHERE node_id=?", *p.Body, p.ID))
	}
	return Document{n, *p.Body}, err
}
