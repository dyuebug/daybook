package knowledge

import (
	"database/sql"
	"time"
)

// 包括已删除的后代，跨库移动后它们仍能恢复到原父节点。
const subtree = `WITH RECURSIVE branch(id,book_id,depth) AS (
 SELECT id,book_id,1 FROM kb_nodes WHERE id=?1
 UNION ALL SELECT n.id,n.book_id,b.depth+1 FROM kb_nodes n JOIN branch b
 ON n.book_id=b.book_id AND n.parent_id=b.id
) `

type moveInput struct {
	change
	BookID, ParentID, BeforeID string
}

type reorderInput struct {
	BookID, ParentID string
	TreeRevision     int64
	IDs              []string
}

// 仅当两个排序值之间已无空位时，才重新编号当前层。
func insertionOrder(tx *sql.Tx, p moveInput) (int64, error) {
	var right, left int64
	if p.BeforeID != "" {
		if p.BeforeID == p.ID {
			return 0, errInput
		}
		err := tx.QueryRow(`SELECT sort_order FROM kb_nodes WHERE id=? AND book_id=? AND parent_id IS NULLIF(?,'') AND deleted_at IS NULL`,
			p.BeforeID, p.BookID, p.ParentID).Scan(&right)
		if err == sql.ErrNoRows {
			return 0, errTree
		}
		if err != nil {
			return 0, err
		}
	}
	err := tx.QueryRow(`SELECT COALESCE(MAX(sort_order),0) FROM kb_nodes
  WHERE book_id=? AND parent_id IS NULLIF(?,'') AND deleted_at IS NULL AND id<>? AND (?4=0 OR sort_order<?4)`,
		p.BookID, p.ParentID, p.ID, right).Scan(&left)
	if err != nil {
		return 0, err
	}
	if right == 0 {
		return left + orderStep, nil
	}
	if right-left > 1 {
		return left + (right-left)/2, nil
	}
	level, err := tree(tx, p.BookID, p.ParentID)
	if err != nil {
		return 0, err
	}
	var pos int64
	for i, n := range level.Nodes {
		order := int64(i+1) * orderStep
		if n.ID == p.BeforeID {
			pos = order - orderStep/2
		}
		if err = setOrder(tx, n, order); err != nil {
			return 0, err
		}
	}
	if pos == 0 {
		return 0, errTree
	}
	return pos, nil
}

// 排序值仅由目录版本保护，调整相邻节点的位置不会让正文编辑冲突。
func setOrder(tx *sql.Tx, n Node, order int64) error {
	if n.SortOrder == order {
		return nil
	}
	return changed(tx.Exec("UPDATE kb_nodes SET sort_order=? WHERE id=? AND deleted_at IS NULL", order, n.ID))
}

func move(tx *sql.Tx, p moveInput) (Node, error) {
	n, err := currentNode(tx, p.change, false)
	if err != nil {
		return Node{}, err
	}
	if _, err = book(tx, p.BookID, false); err != nil {
		return Node{}, err
	}
	depth, err := parentDepth(tx, p.BookID, p.ParentID, p.ID)
	if err != nil {
		return Node{}, err
	}
	var height int
	if err = tx.QueryRow(subtree+"SELECT MAX(depth) FROM branch", p.ID).Scan(&height); err != nil {
		return Node{}, err
	}
	if depth+height > maxDepth {
		return Node{}, errDepth
	}
	order, err := insertionOrder(tx, p)
	if err != nil {
		return Node{}, err
	}
	now := time.Now().UnixMilli()
	if n.BookID != p.BookID {
		// 复合父键延迟到提交时验证，只有整个子树切换成功才对外可见。
		_, err = tx.Exec(subtree+`UPDATE kb_nodes SET book_id=?2,revision=revision+1,updated_at=?3
    WHERE id IN (SELECT id FROM branch WHERE depth>1)`, p.ID, p.BookID, now)
		if err != nil {
			return Node{}, err
		}
		if err = bumpTree(tx, n.BookID); err != nil {
			return Node{}, err
		}
	}
	err = changed(tx.Exec(`UPDATE kb_nodes SET book_id=?,parent_id=NULLIF(?,''),sort_order=?,revision=revision+1,updated_at=?
   WHERE id=? AND revision=? AND deleted_at IS NULL`, p.BookID, p.ParentID, order, now, n.ID, p.Revision))
	if err != nil {
		return Node{}, err
	}
	if err = bumpTree(tx, p.BookID); err != nil {
		return Node{}, err
	}
	return node(tx, n.ID, false)
}

func reorder(tx *sql.Tx, p reorderInput) (Tree, error) {
	level, err := tree(tx, p.BookID, p.ParentID)
	if err != nil {
		return Tree{}, err
	}
	if p.TreeRevision < 1 || len(p.IDs) == 0 {
		return Tree{}, errInput
	}
	if level.TreeRevision != p.TreeRevision {
		return Tree{}, errTree
	}
	if len(level.Nodes) != len(p.IDs) {
		return Tree{}, errInput
	}
	remaining := make(map[string]Node, len(level.Nodes))
	for _, n := range level.Nodes {
		remaining[n.ID] = n
	}
	for i, id := range p.IDs {
		n, ok := remaining[id]
		if !ok {
			return Tree{}, errInput
		}
		delete(remaining, id)
		if err = setOrder(tx, n, int64(i+1)*orderStep); err != nil {
			return Tree{}, err
		}
	}
	if err = bumpTree(tx, p.BookID); err != nil {
		return Tree{}, err
	}
	return tree(tx, p.BookID, p.ParentID)
}
