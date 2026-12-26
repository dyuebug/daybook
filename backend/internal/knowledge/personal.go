package knowledge

import (
	"database/sql"
	"net/http"
	"time"
)

func personalRoute(w http.ResponseWriter, r *http.Request) (operation, error) {
	switch r.Method + " " + r.URL.Path {
	case "GET /api/knowledge/home":
		return personalHome, nil
	case "GET /api/knowledge/personal":
		return func(tx *sql.Tx) (any, error) { return personalState(tx, r.URL.Query().Get("id")) }, nil
	case "POST /api/knowledge/favorites/set":
		return post(w, r, setFavorite)
	case "POST /api/knowledge/pins/set":
		return post(w, r, setPin)
	case "POST /api/knowledge/pins/reorder":
		return post(w, r, reorderPins)
	case "POST /api/knowledge/recent/visit":
		return post(w, r, recordVisit)
	case "POST /api/knowledge/recent/clear":
		return post(w, r, clearVisits)
	}
	return nil, sql.ErrNoRows
}

type visitState struct {
	VisitedAt int64   `json:"visitedAt"`
	Position  float64 `json:"position"`
}

type readingState struct {
	Day      string `json:"day,omitempty"`
	Favorite bool   `json:"favorite"`
	Pinned   bool   `json:"pinned"`
	visitState
}

func personalState(tx *sql.Tx, id string) (readingState, error) {
	var s readingState
	if id == "" {
		return s, errInput
	}
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM kb_favorites WHERE node_id=?1),
        EXISTS(SELECT 1 FROM kb_pins WHERE node_id=?1),COALESCE(v.visited_at,0),COALESCE(v.position,0),
        coalesce((SELECT day FROM kb_daily_notes WHERE node_id=?1),'')
        FROM kb_visible_edits d LEFT JOIN kb_recent_views v ON v.node_id=d.id WHERE d.id=?1`, id).Scan(&s.Favorite, &s.Pinned, &s.VisitedAt, &s.Position, &s.Day)
	return s, err
}

func requireDocument(tx *sql.Tx, id string) error {
	n, err := node(tx, id, false)
	if err != nil {
		return err
	}
	if n.Kind != "document" {
		return errInput
	}
	return nil
}

type pinRequest struct {
	ID      string
	Enabled *bool
}

type favoriteRequest struct {
	pinRequest
	Kind string
}

func setFavorite(tx *sql.Tx, p favoriteRequest) (map[string]bool, error) {
	if p.Enabled == nil {
		return nil, errInput
	}
	var docID, bookID any
	switch p.Kind {
	case "document":
		if err := requireDocument(tx, p.ID); err != nil {
			return nil, err
		}
		docID = p.ID
	case "book":
		if _, err := book(tx, p.ID, false); err != nil {
			return nil, err
		}
		bookID = p.ID
	default:
		return nil, errInput
	}
	var err error
	if *p.Enabled {
		_, err = tx.Exec("INSERT INTO kb_favorites(node_id,book_id,created_at) VALUES(?,?,?) ON CONFLICT DO NOTHING", docID, bookID, time.Now().UnixMilli())
	} else {
		_, err = tx.Exec("DELETE FROM kb_favorites WHERE node_id=? OR book_id=?", docID, bookID)
	}
	return map[string]bool{"favorite": *p.Enabled}, err
}

func setPin(tx *sql.Tx, p pinRequest) (map[string]bool, error) {
	if p.Enabled == nil {
		return nil, errInput
	}
	if err := requireDocument(tx, p.ID); err != nil {
		return nil, err
	}
	var err error
	if *p.Enabled {
		_, err = tx.Exec(`INSERT INTO kb_pins(node_id,sort_order) VALUES(?,(SELECT COALESCE(MAX(sort_order),0)+1 FROM kb_pins))
            ON CONFLICT(node_id) DO NOTHING`, p.ID)
	} else {
		_, err = tx.Exec("DELETE FROM kb_pins WHERE node_id=?", p.ID)
	}
	return map[string]bool{"pinned": *p.Enabled}, err
}

type pinOrder struct{ IDs []string }

func reorderPins(tx *sql.Tx, p pinOrder) (map[string]int, error) {
	if p.IDs == nil {
		return nil, errInput
	}
	rows, err := tx.Query(`SELECT p.node_id,p.sort_order FROM kb_pins p JOIN kb_visible_edits d ON d.id=p.node_id ORDER BY p.sort_order`)
	if err != nil {
		return nil, err
	}
	// 仅重新分配当前可见的排序位置，已删除的文档恢复时仍回到原位。
	current := make(map[string]int64)
	slots, err := collect(rows, func(row scanner) (int64, error) {
		var id string
		var order int64
		err := row.Scan(&id, &order)
		current[id] = order
		return order, err
	})
	if err != nil {
		return nil, err
	}
	if len(slots) != len(p.IDs) {
		return nil, errConflict
	}
	for i, id := range p.IDs {
		order, ok := current[id]
		if !ok {
			return nil, errConflict
		}
		delete(current, id)
		if order != slots[i] {
			if err := changed(tx.Exec("UPDATE kb_pins SET sort_order=? WHERE node_id=?", slots[i], id)); err != nil {
				return nil, err
			}
		}
	}
	return map[string]int{"count": len(slots)}, nil
}

type visitInput struct {
	ID              string
	Position        *float64
	InitialPosition *float64
	VisitedAt       int64
}

func recordVisit(tx *sql.Tx, p visitInput) (visitState, error) {
	var v visitState
	if err := requireDocument(tx, p.ID); err != nil {
		return v, err
	}
	if p.Position != nil {
		if p.InitialPosition != nil || p.VisitedAt <= 0 || *p.Position < 0 || *p.Position > 1 {
			return v, errInput
		}
		// 进度上报只允许更新对应的那次访问，清空或在另一页重开后旧请求无效。
		_, err := tx.Exec("UPDATE kb_recent_views SET position=? WHERE node_id=? AND visited_at=?", *p.Position, p.ID, p.VisitedAt)
		if err != nil {
			return v, err
		}
		err = tx.QueryRow("SELECT visited_at,position FROM kb_recent_views WHERE node_id=?", p.ID).Scan(&v.VisitedAt, &v.Position)
		if err == sql.ErrNoRows {
			return v, nil
		}
		return v, err
	}
	if p.VisitedAt != 0 || (p.InitialPosition != nil && (*p.InitialPosition < 0 || *p.InitialPosition > 1)) {
		return v, errInput
	}
	err := tx.QueryRow("UPDATE kb_visit_clock SET last_ms=max(last_ms+1,?) WHERE id=1 RETURNING last_ms", time.Now().UnixMilli()).Scan(&v.VisitedAt)
	if err != nil {
		return v, err
	}
	// 仅首次访问允许带入老版本浏览器的本机进度。已有记录即使为 0 也以服务端为准。
	err = tx.QueryRow(`INSERT INTO kb_recent_views(node_id,visited_at,position) VALUES(?,?,coalesce(?,0))
        ON CONFLICT(node_id) DO UPDATE SET visited_at=excluded.visited_at RETURNING position`, p.ID, v.VisitedAt, p.InitialPosition).Scan(&v.Position)
	return v, err
}

func clearVisits(tx *sql.Tx, p *struct{}) (map[string]int64, error) {
	if p == nil {
		return nil, errInput
	}
	result, err := tx.Exec("DELETE FROM kb_recent_views")
	if err != nil {
		return nil, err
	}
	n, err := result.RowsAffected()
	return map[string]int64{"cleared": n}, err
}
