package knowledge

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
)

type graphOptions struct {
	scope, id, bookID, tagID string
	depth, limit             int
	hideIsolated             bool
}

type graphNode struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	BookID    string `json:"bookId,omitempty"`
	Book      string `json:"book,omitempty"`
	UpdatedAt int64  `json:"updatedAt,omitempty"`
	Degree    int    `json:"degree"`
}

type graphEdge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
	Count  int    `json:"count"`
}

type graphResult struct {
	Nodes     []graphNode `json:"nodes"`
	Edges     []graphEdge `json:"edges"`
	Truncated bool        `json:"truncated"`
}

func graphRoute(r *http.Request) (operation, error) {
	q := r.URL.Query()
	p := graphOptions{scope: q.Get("scope"), id: q.Get("id"), bookID: q.Get("bookId"), tagID: q.Get("tagId"),
		depth: 1, limit: 120, hideIsolated: q.Get("hideIsolated") == "1"}
	switch p.scope {
	case "", "global":
		p.scope = "global"
	case "book", "folder", "document", "tag":
		if p.id == "" {
			return nil, errInput
		}
	default:
		return nil, errInput
	}
	if q.Get("depth") != "" {
		p.depth, _ = strconv.Atoi(q.Get("depth"))
	}
	if q.Get("limit") != "" {
		p.limit, _ = strconv.Atoi(q.Get("limit"))
	}
	if p.depth < 1 || p.depth > 4 || p.limit < 3 || p.limit > 500 || len(p.id) > 128 || len(p.bookID) > 128 || len(p.tagID) > 128 {
		return nil, errInput
	}
	return func(tx *sql.Tx) (any, error) { return queryGraph(tx, p) }, nil
}

// 孤立只看其他可见文档的有效入链和出链，忽略自引、失效引用和归属关系。
const graphConnected = ` AND (
 EXISTS(SELECT 1 FROM kb_document_links l JOIN kb_visible_edits t ON t.id=l.target_id
    WHERE l.source_id=v.id AND l.target_id<>v.id)
 OR EXISTS(SELECT 1 FROM kb_document_links l JOIN kb_visible_edits s ON s.id=l.source_id
    WHERE l.target_id=v.id AND l.source_id<>v.id))`

// 用独立的交集条件，不让局部遍历越过筛选范围再绕回。
func (p graphOptions) filter() (string, []any) {
	where := ""
	var args []any
	for _, id := range []string{p.bookID, graphScopeID(p, "book")} {
		if id != "" {
			where += " AND v.book_id=?"
			args = append(args, id)
		}
	}
	for _, id := range []string{p.tagID, graphScopeID(p, "tag")} {
		if id != "" {
			where += " AND EXISTS(SELECT 1 FROM kb_document_tags WHERE node_id=v.id AND tag_id=?)"
			args = append(args, id)
		}
	}
	if p.hideIsolated {
		where += graphConnected
	}
	return where, args
}

func graphScopeID(p graphOptions, scope string) string {
	if p.scope == scope {
		return p.id
	}
	return ""
}

const graphFields = `v.id,v.title,v.book_id,v.book,v.edited_at`

func graphDocuments(tx *sql.Tx, query string, args ...any) ([]graphNode, error) {
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row scanner) (graphNode, error) {
		d := graphNode{Kind: "document"}
		err := row.Scan(&d.ID, &d.Title, &d.BookID, &d.Book, &d.UpdatedAt)
		return d, err
	})
}

func graphIDs(docs []graphNode) string {
	ids := make([]string, len(docs))
	for i, d := range docs {
		ids[i] = d.ID
	}
	data, _ := json.Marshal(ids)
	return string(data)
}

func graphCandidates(tx *sql.Tx, p graphOptions) ([]graphNode, error) {
	filter, args := p.filter()
	rootArgs := args
	query := `SELECT ` + graphFields + ` FROM kb_visible_edits v WHERE 1`
	order := " ORDER BY v.edited_at DESC,v.id LIMIT ?"
	switch p.scope {
	case "global":
		// 未指定库和标签时直接按编辑时间索引取最近的可见文档，避免全库排序。
		if p.bookID == "" && p.tagID == "" {
			query = `SELECT v.id,v.title,v.book_id,b.name,e.edited_at
 FROM kb_document_edits e CROSS JOIN kb_nodes v ON v.id=e.node_id
 CROSS JOIN kb_books b ON b.id=v.book_id WHERE v.deleted_at IS NULL AND b.deleted_at IS NULL`
			order = " ORDER BY e.edited_at DESC,e.rowid LIMIT ?"
		}
	case "folder":
		n, err := node(tx, p.id, false)
		if err != nil {
			return nil, err
		}
		if n.Kind != "folder" {
			return nil, errInput
		}
		query = subtree + query + " AND v.id IN (SELECT id FROM branch)"
		rootArgs = append([]any{p.id}, args...)
	case "document":
		query += " AND v.id=?"
		rootArgs = append([]any{p.id}, args...)
	}
	docs, err := graphDocuments(tx, query+filter+order, append(rootArgs, p.limit+1)...)
	if err != nil || p.scope != "document" {
		return docs, err
	}

	// 每轮只展开上轮新增文档。两方向独立走索引，限制当层去重后的结果数。
	frontier := docs
	for level := 0; level < p.depth && len(frontier) > 0 && len(docs) <= p.limit; level++ {
		next := `WITH adjacent(id) AS (
 SELECT l.target_id FROM json_each(?) f CROSS JOIN kb_document_links l ON l.source_id=f.value
 UNION ALL
 SELECT l.source_id FROM json_each(?) f CROSS JOIN kb_document_links l ON l.target_id=f.value
 )
 SELECT DISTINCT ` + graphFields + ` FROM adjacent a CROSS JOIN kb_visible_edits v ON v.id=a.id
 WHERE a.id NOT IN (SELECT value FROM json_each(?))` + filter + " LIMIT ?"
		ids := graphIDs(frontier)
		values := append([]any{ids, ids, graphIDs(docs)}, args...)
		frontier, err = graphDocuments(tx, next, append(values, p.limit+1-len(docs))...)
		if err != nil {
			return nil, err
		}
		docs = append(docs, frontier...)
	}
	return docs, nil
}

type graphTag struct{ doc, id, name string }

func graphTags(tx *sql.Tx, docs []graphNode, limit int) ([]graphTag, error) {
	rows, err := tx.Query(`SELECT d.value,t.id,t.name FROM json_each(?) d
 CROSS JOIN kb_document_tags dt ON dt.node_id=d.value
 JOIN kb_tags t ON t.id=dt.tag_id LIMIT ?`, graphIDs(docs), limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row scanner) (graphTag, error) {
		var t graphTag
		err := row.Scan(&t.doc, &t.id, &t.name)
		return t, err
	})
}

// 仅返回实际存在的有向边。同向多次引用保留次数，反链由目标端沿原边读取。
func graphLinks(tx *sql.Tx, docs []graphNode, limit int) ([]graphEdge, error) {
	// 正负向均有复合索引。用一元 + 阻止 SQLite 把两个 IN 展开成文档数平方次点查，
	// 仅按 source_id 取出其实际边后，检查目标是否在本图中。
	rows, err := tx.Query(`SELECT l.source_id,l.target_id,count(*) FROM kb_document_links l
 WHERE l.source_id IN (SELECT value FROM json_each(?1))
 AND +l.target_id IN (SELECT value FROM json_each(?1)) AND l.source_id<>l.target_id
 GROUP BY l.source_id,l.target_id ORDER BY l.source_id,l.target_id LIMIT ?2`, graphIDs(docs), limit)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row scanner) (graphEdge, error) {
		e := graphEdge{Kind: "link"}
		err := row.Scan(&e.Source, &e.Target, &e.Count)
		return e, err
	})
}
