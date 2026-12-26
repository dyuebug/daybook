package knowledge

import (
	"database/sql"

	"daybook/backend/internal/storage"
)

type duplicateInput struct {
	renameInput
	TreeRevision int64
}

// 同级追加副本。树版本同时防止重复提交，已删除的子项不参与复制。
func duplicateNode(tx *sql.Tx, p duplicateInput) (Node, error) {
	source, err := currentNode(tx, p.change, false)
	if err != nil {
		return Node{}, err
	}
	bookInfo, err := book(tx, source.BookID, false)
	if err != nil {
		return Node{}, err
	}
	if bookInfo.TreeRevision != p.TreeRevision {
		return Node{}, errTree
	}
	rows, err := tx.Query(subtree+"SELECT "+nodeColumns+` FROM kb_nodes n JOIN branch b ON b.id=n.id
 WHERE n.deleted_at IS NULL ORDER BY b.depth,n.parent_id,n.sort_order,n.id`, source.ID)
	if err != nil {
		return Node{}, err
	}
	items, err := collect(rows, scanNode)
	if err != nil {
		return Node{}, err
	}
	targets := map[string]string{source.ParentID: source.ParentID}
	for _, item := range items {
		if item.ID == source.ID {
			item.Title = p.Title
		}
		parent, ok := targets[item.ParentID]
		if !ok {
			return Node{}, errParent
		}
		dst, err := createNode(tx, createInput{source.BookID, parent, item.Title}, item.Kind)
		if err != nil {
			return Node{}, err
		}
		targets[item.ID] = dst.ID
		if item.Kind == "document" {
			if err := duplicateContent(tx, item.ID, dst); err != nil {
				return Node{}, err
			}
		}
	}
	if _, err = storage.EnsureKnowledgeSearch(tx, false); err != nil {
		return Node{}, err
	}
	return node(tx, targets[source.ID], false)
}

// 副本使用独立修订链。沿用原文、稳定链接目标和标签，共享附件原件。
func duplicateContent(tx *sql.Tx, src string, dst Node) error {
	var body string
	if err := tx.QueryRow("SELECT body FROM kb_documents WHERE node_id=?", src).Scan(&body); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO kb_documents(node_id,body) VALUES(?,?)", dst.ID, body); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO kb_document_tags(node_id,tag_id,created_at)
 SELECT ?,tag_id,? FROM kb_document_tags WHERE node_id=?`, dst.ID, dst.CreatedAt, src); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO kb_link_aliases(source_id,name,target_id)
 SELECT ?,name,target_id FROM kb_link_aliases WHERE source_id=?`, dst.ID, src); err != nil {
		return err
	}
	if err := linkAttachments(tx, dst.ID, 0, body); err != nil {
		return err
	}
	return syncLinks(tx, dst.ID, body)
}
