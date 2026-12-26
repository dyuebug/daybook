package knowledge

import (
	"crypto/rand"
	"database/sql"
	"strings"
	"time"
)

// 目录、回收列表和节点详情始终只读元数据。
const nodeColumns = `n.id,n.book_id,COALESCE(n.parent_id,''),n.kind,n.title,n.sort_order,n.revision,
 n.created_at,n.updated_at,n.deleted_at,
 EXISTS(SELECT 1 FROM kb_nodes c WHERE c.book_id=n.book_id AND c.parent_id=n.id AND c.deleted_at IS NULL)`

func scanNode(row scanner) (Node, error) {
	var n Node
	err := row.Scan(&n.ID, &n.BookID, &n.ParentID, &n.Kind, &n.Title, &n.SortOrder, &n.Revision, &n.CreatedAt, &n.UpdatedAt, &n.DeletedAt, &n.HasChildren)
	return n, err
}

func node(tx *sql.Tx, id string, deleted bool) (Node, error) {
	if id == "" {
		return Node{}, errInput
	}
	return scanNode(tx.QueryRow("SELECT "+nodeColumns+` FROM kb_nodes n JOIN kb_books b ON b.id=n.book_id
 WHERE n.id=? AND (n.deleted_at IS NOT NULL)=? AND b.deleted_at IS NULL`, id, deleted))
}

func currentNode(tx *sql.Tx, p change, deleted bool) (Node, error) {
	n, err := node(tx, p.ID, deleted)
	if err != nil {
		return Node{}, err
	}
	return n, p.check(n.Revision)
}

const treeSQL = "SELECT " + nodeColumns + ` FROM kb_nodes n WHERE n.book_id=? AND n.parent_id IS NULLIF(?,'')
   AND n.deleted_at IS NULL ORDER BY n.sort_order,n.id`

func tree(tx *sql.Tx, bookID, parentID string) (Tree, error) {
	b, err := book(tx, bookID, false)
	if err != nil {
		return Tree{}, err
	}
	if _, err = parentDepth(tx, bookID, parentID, ""); err != nil {
		return Tree{}, err
	}
	rows, err := tx.Query(treeSQL, bookID, parentID)
	if err != nil {
		return Tree{}, err
	}
	items, err := collect(rows, scanNode)
	return Tree{b.TreeRevision, items}, err
}

// 同一次删除只展示根节点，单独删除的后代仍是独立的恢复入口。
func deletedNodes(tx *sql.Tx, bookID string) ([]Node, error) {
	if _, err := book(tx, bookID, false); err != nil {
		return nil, err
	}
	rows, err := tx.Query("SELECT "+nodeColumns+` FROM kb_nodes n WHERE n.book_id=? AND n.deleted_at IS NOT NULL AND n.delete_batch=n.id ORDER BY n.deleted_at DESC,n.id`, bookID)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanNode)
}

// 从目标目录向上验证完整路径，并拒绝把节点移入自己的子树。
func parentDepth(tx *sql.Tx, bookID, parentID, movingID string) (int, error) {
	if parentID == "" {
		return 0, nil
	}
	var depth, cycle, root int
	err := tx.QueryRow(`WITH RECURSIVE path(id,parent_id,depth) AS (
   SELECT id,parent_id,1 FROM kb_nodes WHERE id=?1 AND book_id=?2 AND kind='folder' AND deleted_at IS NULL
   UNION ALL
   SELECT n.id,n.parent_id,p.depth+1 FROM kb_nodes n JOIN path p ON n.id=p.parent_id
     WHERE n.book_id=?2 AND n.kind='folder' AND n.deleted_at IS NULL AND p.depth<?3
 ) SELECT COALESCE(MAX(depth),0),count(*) FILTER(WHERE id=?4),count(*) FILTER(WHERE parent_id IS NULL) FROM path`,
		parentID, bookID, maxDepth, movingID).Scan(&depth, &cycle, &root)
	if err != nil {
		return 0, err
	}
	if cycle > 0 {
		return 0, errCycle
	}
	if root != 1 {
		return 0, errParent
	}
	return depth, nil
}

func bumpTree(tx *sql.Tx, bookID string) error {
	return changed(tx.Exec("UPDATE kb_books SET tree_revision=tree_revision+1 WHERE id=? AND deleted_at IS NULL", bookID))
}

type createInput struct {
	BookID, ParentID, Title string
}

func createNode(tx *sql.Tx, p createInput, kind string) (Node, error) {
	return createNodeWithID(tx, p, kind, rand.Text())
}

func createNodeWithID(tx *sql.Tx, p createInput, kind, id string) (Node, error) {
	title := strings.TrimSpace(p.Title)
	if !validTitle(title) {
		return Node{}, errInput
	}
	if _, err := book(tx, p.BookID, false); err != nil {
		return Node{}, err
	}
	depth, err := parentDepth(tx, p.BookID, p.ParentID, "")
	if err != nil {
		return Node{}, err
	}
	if depth >= maxDepth {
		return Node{}, errDepth
	}
	now := time.Now().UnixMilli()
	_, err = tx.Exec(`INSERT INTO kb_nodes(id,book_id,parent_id,kind,title,sort_order,revision,created_at,updated_at)
   SELECT ?1,?2,NULLIF(?3,''),?4,?5,COALESCE(MAX(sort_order),0)+?6,1,?7,?7
   FROM kb_nodes WHERE book_id=?2 AND parent_id IS NULLIF(?3,'') AND deleted_at IS NULL`,
		id, p.BookID, p.ParentID, kind, title, orderStep, now)
	if err != nil {
		return Node{}, err
	}
	if err = bumpTree(tx, p.BookID); err != nil {
		return Node{}, err
	}
	return node(tx, id, false)
}

func createFolder(tx *sql.Tx, p createInput) (Node, error) {
	return createNode(tx, p, "folder")
}

type renameInput struct {
	change
	Title string
}

func rename(tx *sql.Tx, p renameInput) (Node, error) {
	title := strings.TrimSpace(p.Title)
	if !validTitle(title) {
		return Node{}, errInput
	}
	n, err := currentNode(tx, p.change, false)
	if err != nil {
		return Node{}, err
	}
	if title == n.Title {
		return n, nil
	}
	if n.Kind == "document" {
		d, err := document(tx, p.ID)
		if err != nil {
			return Node{}, err
		}
		d, err = writeDocument(tx, d, title, d.Body, "rename")
		return d.Node, err
	}
	return updateTitle(tx, p.change, title)
}

func updateTitle(tx *sql.Tx, p change, title string) (Node, error) {
	err := changed(tx.Exec(`UPDATE kb_nodes SET title=?,revision=revision+1,updated_at=? WHERE id=? AND revision=? AND deleted_at IS NULL`,
		title, time.Now().UnixMilli(), p.ID, p.Revision))
	if err != nil {
		return Node{}, err
	}
	return node(tx, p.ID, false)
}
