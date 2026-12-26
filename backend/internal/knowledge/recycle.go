package knowledge

import (
	"database/sql"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

func snapshotRecyclePaths(tx *sql.Tx, n Node) error {
	_, err := tx.Exec(`WITH RECURSIVE ancestors(parent_id,path) AS (
 SELECT parent_id,title FROM kb_nodes WHERE id=?2
 UNION ALL SELECT n.parent_id,n.title||' / '||a.path FROM kb_nodes n JOIN ancestors a ON a.parent_id=n.id
), paths(id,title,path) AS (
 SELECT id,title,coalesce((SELECT path FROM ancestors WHERE parent_id IS NULL),'') FROM kb_nodes WHERE id=?1
 UNION ALL SELECT n.id,n.title,CASE WHEN p.path='' THEN p.title ELSE p.path||' / '||p.title END
 FROM kb_nodes n JOIN paths p ON p.id=n.parent_id WHERE n.deleted_at IS NULL
)
INSERT INTO kb_recycle_paths(node_id,book_name,path)
SELECT p.id,b.name,p.path FROM paths p JOIN kb_books b ON b.id=?3`, n.ID, n.ParentID, n.BookID)
	return err
}

func recycleRoute(w http.ResponseWriter, r *http.Request) (operation, error) {
	q := r.URL.Query()
	switch r.Method + " " + r.URL.Path {
	case "GET /api/knowledge/recycle":
		return func(tx *sql.Tx) (any, error) { return listRecycle(tx, q) }, nil
	case "GET /api/knowledge/recycle/view":
		return func(tx *sql.Tx) (any, error) { return viewRecycle(tx, q.Get("kind"), q.Get("id")) }, nil
	case "POST /api/knowledge/recycle/restore":
		return post(w, r, restoreRecycle)
	case "POST /api/knowledge/recycle/impact":
		return post(w, r, recycleImpact)
	case "POST /api/knowledge/recycle/purge":
		return post(w, r, purgeRecycle)
	}
	return nil, sql.ErrNoRows
}

type recycleRef struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Revision  int64  `json:"revision"`
	DeletedAt int64  `json:"deletedAt"`
}
type recycleItem struct {
	recycleRef
	Name      string `json:"name"`
	BookID    string `json:"bookId"`
	Book      string `json:"book"`
	Path      string `json:"path"`
	Inherited bool   `json:"inherited"`
	Blocked   bool   `json:"blocked"`
}
type recyclePage struct {
	Items []recycleItem `json:"items"`
	More  bool          `json:"more"`
}

// 根列表只显示各删除批次的根。筛选及逐级浏览时也列出随上级删除的子节点。
const recycleRows = `WITH RECURSIVE hidden(id,title,path) AS (
 SELECT n.id,n.title,'' FROM kb_nodes n JOIN kb_books b ON n.book_id=b.id
 WHERE n.parent_id IS NULL AND n.deleted_at IS NULL AND b.deleted_at IS NOT NULL
 UNION ALL SELECT n.id,n.title,CASE WHEN h.path='' THEN h.title ELSE h.path||' / '||h.title END
 FROM kb_nodes n JOIN hidden h ON h.id=n.parent_id WHERE n.deleted_at IS NULL
), bin(kind,id,revision,deleted_at,name,book_id,book,path,inherited,blocked,parent_id) AS (
 SELECT 'book',id,revision,deleted_at,name,id,name,'',0,0,'' FROM kb_books WHERE deleted_at IS NOT NULL
 UNION ALL SELECT 'note',id,revision,deleted_at,substr(trim(body),1,64),'','快速笔记','',0,0,'' FROM kb_notes WHERE deleted_at IS NOT NULL
 UNION ALL SELECT n.kind,n.id,n.revision,coalesce(n.deleted_at,b.deleted_at),n.title,n.book_id,coalesce(s.book_name,b.name),coalesce(s.path,h.path,''),
 n.delete_batch IS NOT n.id,b.deleted_at IS NOT NULL OR p.deleted_at IS NOT NULL,coalesce(n.parent_id,'')
 FROM kb_nodes n JOIN kb_books b ON n.book_id=b.id LEFT JOIN kb_nodes p ON p.id=n.parent_id
 LEFT JOIN kb_recycle_paths s ON s.node_id=n.id LEFT JOIN hidden h ON h.id=n.id
 WHERE n.deleted_at IS NOT NULL OR b.deleted_at IS NOT NULL
) `

func listRecycle(tx *sql.Tx, q url.Values) (recyclePage, error) {
	text, kind := strings.TrimSpace(q.Get("q")), q.Get("kind")
	if utf8.RuneCountInString(text) > 200 {
		return recyclePage{}, errInput
	}
	offset := 0
	if value := q.Get("offset"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return recyclePage{}, errInput
		}
		offset = n
	}
	rows, err := tx.Query(recycleRows+`SELECT kind,id,revision,deleted_at,name,book_id,book,path,inherited,blocked FROM bin
 WHERE (?1='' OR kind=?1)
 AND ((?2='' AND (inherited=0 OR ?3<>'' OR ?1<>'')) OR
 (?2<>'' AND book_id=?2 AND parent_id=?4 AND kind IN ('folder','document')))
 AND (?3='' OR instr(lower(name||' '||book||' '||path),lower(?3))>0
 OR (kind='document' AND EXISTS(SELECT 1 FROM kb_documents WHERE node_id=bin.id AND instr(lower(body),lower(?3))>0))
 OR (kind='note' AND EXISTS(SELECT 1 FROM kb_notes WHERE id=bin.id AND instr(lower(body),lower(?3))>0)))
 ORDER BY deleted_at DESC,kind,id LIMIT 41 OFFSET ?5`, kind, q.Get("bookId"), text, q.Get("parentId"), offset)
	if err != nil {
		return recyclePage{}, err
	}
	items, err := collect(rows, func(s scanner) (recycleItem, error) {
		var i recycleItem
		err := s.Scan(&i.Kind, &i.ID, &i.Revision, &i.DeletedAt, &i.Name, &i.BookID, &i.Book, &i.Path, &i.Inherited, &i.Blocked)
		return i, err
	})
	return recyclePage{items[:min(len(items), 40)], len(items) > 40}, err
}

func viewRecycle(tx *sql.Tx, kind, id string) (map[string]string, error) {
	var query, body string
	switch kind {
	case "document":
		query = `SELECT d.body FROM kb_nodes n JOIN kb_documents d ON d.node_id=n.id JOIN kb_books b ON b.id=n.book_id
 WHERE n.id=? AND (n.deleted_at IS NOT NULL OR b.deleted_at IS NOT NULL)`
	case "note":
		query = "SELECT body FROM kb_notes WHERE id=? AND deleted_at IS NOT NULL"
	default:
		return nil, errInput
	}
	err := tx.QueryRow(query, id).Scan(&body)
	return map[string]string{"body": body}, err
}

type recycleInput struct {
	Items            []recycleRef
	BookID, ParentID string
	All              bool
	Token, Confirm   string
}
