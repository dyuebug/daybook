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

const homeDocs = `SELECT d.id,d.book_id,d.book,d.title,d.kind,d.edited_at,
 coalesce(v.visited_at,0),coalesce(v.position,0)
 FROM kb_visible_edits d LEFT JOIN kb_recent_views v ON v.node_id=d.id`

const homeFavorites = `SELECT id,book_id,book,title,kind,edited_at,visited_at,position FROM (
 SELECT d.id,d.book_id,d.book,d.title,d.kind,d.edited_at,
 coalesce(v.visited_at,0) AS visited_at,coalesce(v.position,0) AS position,f.created_at,f.rowid AS seq
 FROM kb_favorites f JOIN kb_visible_edits d ON d.id=f.node_id
 LEFT JOIN kb_recent_views v ON v.node_id=f.node_id
 UNION ALL
 SELECT b.id,b.id,b.name,b.name,'book',b.updated_at,0,0,f.created_at,f.rowid
 FROM kb_favorites f JOIN kb_books b ON b.id=f.book_id WHERE b.deleted_at IS NULL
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
		"edited": homeDocs + " ORDER BY d.edited_at DESC,d.id LIMIT 20",
		"recent": `SELECT d.id,d.book_id,d.book,d.title,d.kind,d.edited_at,v.visited_at,v.position
 FROM kb_recent_views v JOIN kb_visible_edits d ON d.id=v.node_id ORDER BY v.visited_at DESC,v.node_id LIMIT 20`,
		"pinned":    homeDocs + " JOIN kb_pins p ON p.node_id=d.id ORDER BY p.sort_order,p.node_id",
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
