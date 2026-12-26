package knowledge

import "database/sql"

type homeItem struct {
	ID        string  `json:"id"`
	BookID    string  `json:"bookId"`
	Book      string  `json:"book"`
	Title     string  `json:"title"`
	Kind      string  `json:"kind"`
	UpdatedAt int64   `json:"updatedAt"`
	VisitedAt int64   `json:"visitedAt"`
	Position  float64 `json:"position"`
}

// 从时间、收藏或置顶记录开始查，避免为了首页的少量结果逐篇探测整库。
const homeFields = `SELECT n.id,n.book_id,b.name AS book,n.title,n.kind,e.edited_at,
 coalesce(v.visited_at,0) AS visited_at,coalesce(v.position,0) AS position`

const homeNodes = ` CROSS JOIN kb_nodes n ON n.id=e.node_id AND n.deleted_at IS NULL
 CROSS JOIN kb_books b ON b.id=n.book_id AND b.deleted_at IS NULL`

const homeVisits = ` LEFT JOIN kb_recent_views v ON v.node_id=e.node_id`

const homeEdited = homeFields + " FROM kb_document_edits e" + homeNodes + homeVisits +
	" ORDER BY e.edited_at DESC,e.node_id LIMIT 20"

const homePinned = homeFields + " FROM kb_pins p CROSS JOIN kb_document_edits e ON e.node_id=p.node_id" +
	homeNodes + homeVisits + " ORDER BY p.sort_order,p.node_id"

const homeRecent = homeFields + " FROM kb_recent_views v CROSS JOIN kb_document_edits e ON e.node_id=v.node_id" +
	homeNodes + " ORDER BY v.visited_at DESC,v.node_id LIMIT 20"

const homeFavorites = `SELECT id,book_id,book,title,kind,edited_at,visited_at,position FROM (
 ` + homeFields + `,f.created_at,f.rowid AS seq
 FROM kb_favorites f CROSS JOIN kb_document_edits e ON e.node_id=f.node_id` + homeNodes + homeVisits + `
 UNION ALL
 SELECT b.id,b.id,b.name,b.name,'book',b.updated_at,0,0,f.created_at,f.rowid
 FROM kb_favorites f CROSS JOIN kb_books b ON b.id=f.book_id WHERE b.deleted_at IS NULL
) ORDER BY created_at DESC,seq DESC`

func personalHome(tx *sql.Tx) (any, error) {
	var count, size int64
	err := tx.QueryRow(`SELECT (SELECT count(*) FROM kb_visible_edits),
 (SELECT coalesce(sum(size),0) FROM kb_attachments)`).Scan(&count, &size)
	if err != nil {
		return nil, err
	}
	result := map[string]any{"count": count, "bytes": size}
	for key, query := range map[string]string{
		"edited":    homeEdited,
		"recent":    homeRecent,
		"pinned":    homePinned,
		"favorites": homeFavorites,
	} {
		rows, err := tx.Query(query)
		if err != nil {
			return nil, err
		}
		items, err := collect(rows, func(row scanner) (homeItem, error) {
			var item homeItem
			err := row.Scan(&item.ID, &item.BookID, &item.Book, &item.Title, &item.Kind, &item.UpdatedAt, &item.VisitedAt, &item.Position)
			return item, err
		})
		if err != nil {
			return nil, err
		}
		result[key] = items
	}
	return result, nil
}
