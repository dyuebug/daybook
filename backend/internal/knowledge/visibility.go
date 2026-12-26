package knowledge

import (
	"database/sql"
	"time"
)

// 只标记当前可见的节点，已经单独删除的子树保留原批次。
func deleteNode(tx *sql.Tx, p change) (Node, error) {
	n, err := currentNode(tx, p, false)
	if err != nil {
		return Node{}, err
	}
	if err = snapshotRecyclePaths(tx, n); err != nil {
		return Node{}, err
	}
	_, err = tx.Exec(subtree+`UPDATE kb_nodes SET deleted_at=?2,delete_batch=?1,revision=revision+1,updated_at=?2
   WHERE id IN (SELECT id FROM branch) AND deleted_at IS NULL`, n.ID, time.Now().UnixMilli())
	if err != nil {
		return Node{}, err
	}
	if err = bumpTree(tx, n.BookID); err != nil {
		return Node{}, err
	}
	return node(tx, n.ID, true)
}

func restoreNode(tx *sql.Tx, p change) (Node, error) {
	n, err := currentNode(tx, p, true)
	if err != nil {
		return Node{}, err
	}
	var batch string
	if err = tx.QueryRow("SELECT delete_batch FROM kb_nodes WHERE id=?", n.ID).Scan(&batch); err != nil {
		return Node{}, err
	}
	if batch != n.ID {
		return Node{}, errRestore
	}
	if _, err = parentDepth(tx, n.BookID, n.ParentID, ""); err != nil {
		if err == errParent {
			return Node{}, errRestore
		}
		return Node{}, err
	}
	// 删除期间同级节点可能已占用旧位置，发生冲突时把恢复的根放到末尾。
	name, err := recycleName(tx, n.Title, n.BookID, n.ParentID)
	if err != nil {
		return Node{}, err
	}
	_, err = tx.Exec(`UPDATE kb_nodes SET sort_order=(
   SELECT MAX(sort_order)+? FROM kb_nodes WHERE book_id=? AND parent_id IS NULLIF(?,'') AND deleted_at IS NULL
 ) WHERE id=? AND EXISTS (
   SELECT 1 FROM kb_nodes WHERE book_id=? AND parent_id IS NULLIF(?,'') AND sort_order=? AND deleted_at IS NULL
 )`, orderStep, n.BookID, n.ParentID, n.ID, n.BookID, n.ParentID, n.SortOrder)
	if err != nil {
		return Node{}, err
	}
	if _, err = tx.Exec("DELETE FROM kb_recycle_paths WHERE node_id IN (SELECT id FROM kb_nodes WHERE delete_batch=?)", batch); err != nil {
		return Node{}, err
	}
	_, err = tx.Exec(`UPDATE kb_nodes SET deleted_at=NULL,delete_batch=NULL,revision=revision+1,updated_at=?,
  title=CASE WHEN id=? THEN ? ELSE title END
  WHERE book_id=? AND delete_batch=? AND deleted_at IS NOT NULL`, time.Now().UnixMilli(), n.ID, name, n.BookID, batch)
	if err != nil {
		return Node{}, err
	}
	if err = bumpTree(tx, n.BookID); err != nil {
		return Node{}, err
	}
	return node(tx, n.ID, false)
}
