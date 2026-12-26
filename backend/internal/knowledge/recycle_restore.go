package knowledge

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/storage"
)

// 恢复和永久删除必须针对用户看到的版本。整库删除的子节点还要校验库的删除时间。
func recycleSelection(tx *sql.Tx, p recycleInput, restore bool) ([]recycleRef, error) {
	if p.All {
		if restore || len(p.Items) != 0 {
			return nil, errInput
		}
	} else if len(p.Items) == 0 || len(p.Items) > 500 {
		return nil, errInput
	}
	data, err := json.Marshal(p.Items)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(recycleRows+`, wanted AS (
 SELECT DISTINCT value->>'kind' kind,value->>'id' id,value->>'revision' rev,value->>'deletedAt' stamp FROM json_each(?1)
), chosen AS (
 SELECT bin.* FROM bin WHERE ?2 AND inherited=0
 UNION ALL SELECT bin.* FROM bin JOIN wanted w ON w.id=bin.id AND w.kind=bin.kind AND w.rev=bin.revision AND w.stamp=bin.deleted_at
), levels(root,parent_id,depth) AS (
 SELECT id,parent_id,1 FROM chosen WHERE ?3 AND kind IN ('folder','document')
 UNION ALL SELECT l.root,n.parent_id,l.depth+1 FROM levels l JOIN kb_nodes n ON n.id=l.parent_id WHERE l.depth<64
)
SELECT kind,id,revision,deleted_at,inherited FROM chosen ORDER BY
 CASE WHEN kind='book' THEN 0 ELSE 1 END, (SELECT max(depth) FROM levels l WHERE l.root=chosen.id),kind,id`, string(data), p.All, restore)
	if err != nil {
		return nil, err
	}
	refs, err := collect(rows, func(s scanner) (recycleRef, error) {
		var ref recycleRef
		var inherited bool
		err := s.Scan(&ref.Kind, &ref.ID, &ref.Revision, &ref.DeletedAt, &inherited)
		if err == nil && inherited && (!restore || p.BookID == "") {
			return ref, errRestore
		}
		return ref, err
	})
	if err != nil {
		return nil, err
	}
	if !p.All && len(refs) != len(p.Items) {
		return nil, errConflict
	}
	return refs, nil
}

func recycleName(tx *sql.Tx, name, bookID, parent string) (string, error) {
	query := "SELECT name FROM kb_books WHERE deleted_at IS NULL"
	args := []any{}
	if bookID != "" {
		query = "SELECT title FROM kb_nodes WHERE book_id=? AND parent_id IS nullif(?,'') AND deleted_at IS NULL"
		args = []any{bookID, parent}
	}
	rows, err := tx.Query(query, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	names := map[string]bool{}
	for rows.Next() {
		var current string
		if err = rows.Scan(&current); err != nil {
			return "", err
		}
		names[strings.ToLower(current)] = true
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	candidate := name
	for i := 1; names[strings.ToLower(candidate)]; i++ {
		suffix := fmt.Sprintf("（恢复 %d）", i)
		limit := 200 - utf8.RuneCountInString(suffix)
		title := []rune(name)
		candidate = string(title[:min(len(title), limit)]) + suffix
	}
	return candidate, nil
}

func restoreRecycle(tx *sql.Tx, p recycleInput) (map[string]int, error) {
	if p.BookID == "" && p.ParentID != "" {
		return nil, errInput
	}
	refs, err := recycleSelection(tx, p, true)
	if err != nil {
		return nil, err
	}
	if p.BookID != "" {
		if _, err = book(tx, p.BookID, false); err != nil {
			return nil, err
		}
	}
	for _, r := range refs {
		if p.BookID != "" && (r.Kind == "note" || r.Kind == "book") {
			return nil, errInput
		}
		c := change{r.ID, r.Revision}
		switch r.Kind {
		case "note":
			_, err = noteChange("restore")(tx, c)
		case "book":
			_, err = bookVisibility(true)(tx, c)
		default:
			if p.BookID != "" {
				// 同一批次内已随选中父目录恢复的子项保持层级，不重复移到目标根目录。
				n, e := node(tx, r.ID, false)
				if e == nil && n.BookID == p.BookID {
					continue
				}
				if e != nil && e != sql.ErrNoRows {
					return nil, e
				}
				err = restoreAt(tx, r.ID, p.BookID, p.ParentID)
			} else {
				// 上级恢复后使用当前事务内的新版本。版本和原批次在操作前已整体校验。
				n, e := node(tx, r.ID, true)
				if e == sql.ErrNoRows {
					return nil, errRestore
				}
				if e != nil {
					return nil, e
				}
				_, err = restoreNode(tx, change{n.ID, n.Revision})
			}
		}
		if err != nil {
			return nil, err
		}
	}
	if _, err = storage.EnsureKnowledgeSearch(tx, false); err != nil {
		return nil, err
	}
	return map[string]int{"restored": len(refs)}, nil
}

// 可从隐藏的库或目录单独取出一棵子树。只恢复同一批次，其他批次随父节点迁移并保持删除。
func restoreAt(tx *sql.Tx, id, bookID, parent string) error {
	var source, title string
	var batch sql.NullString
	err := tx.QueryRow(`SELECT n.book_id,n.title,n.delete_batch FROM kb_nodes n JOIN kb_books b ON b.id=n.book_id
 WHERE n.id=? AND (n.deleted_at IS NOT NULL OR b.deleted_at IS NOT NULL)`, id).Scan(&source, &title, &batch)
	if err == sql.ErrNoRows {
		return errConflict
	}
	if err != nil {
		return err
	}
	depth, err := parentDepth(tx, bookID, parent, id)
	if err != nil {
		return err
	}
	var height int
	if err = tx.QueryRow(subtree+"SELECT max(depth) FROM branch", id).Scan(&height); err != nil {
		return err
	}
	if height+depth > maxDepth {
		return errDepth
	}
	order, err := insertionOrder(tx, moveInput{change: change{ID: id}, BookID: bookID, ParentID: parent})
	if err != nil {
		return err
	}
	name, err := recycleName(tx, title, bookID, parent)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(subtree+`DELETE FROM kb_recycle_paths WHERE node_id IN (
 SELECT n.id FROM kb_nodes n JOIN branch b ON b.id=n.id WHERE n.delete_batch IS ?2)`, id, batch); err != nil {
		return err
	}
	if _, err = tx.Exec(subtree+`UPDATE kb_nodes SET book_id=?2,updated_at=?3,revision=revision+1,
 parent_id=CASE WHEN id=?1 THEN nullif(?4,'') ELSE parent_id END,
 sort_order=CASE WHEN id=?1 THEN ?5 ELSE sort_order END,
 title=CASE WHEN id=?1 THEN ?6 ELSE title END,
 deleted_at=CASE WHEN delete_batch IS ?7 THEN NULL ELSE deleted_at END,
 delete_batch=CASE WHEN delete_batch IS ?7 THEN NULL ELSE delete_batch END
 WHERE id IN (SELECT id FROM branch)`, id, bookID, time.Now().UnixMilli(), parent, order, name, batch); err != nil {
		return err
	}
	if source != bookID {
		if err = changed(tx.Exec("UPDATE kb_books SET tree_revision=tree_revision+1 WHERE id=?", source)); err != nil {
			return err
		}
	}
	return bumpTree(tx, bookID)
}
