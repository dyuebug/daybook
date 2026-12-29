package backend

import (
	"context"
	"database/sql"
	"net/url"

	"daybook/backend/internal/calendar"
)

type calendarRelation struct {
	Kind           string `json:"kind"`
	TargetID       string `json:"targetId"`
	TargetInstance string `json:"targetInstance"`
	Title          string `json:"title"`
	Version        int64  `json:"version"`
}

func calendarRelations(ctx context.Context, tx *sql.Tx, q url.Values, instance string) (any, error) {
	key := q.Get("occurrenceId")
	if q.Get("instance") == "" || key == "" {
		return nil, calendar.ErrInvalid
	}
	event, err := calendar.Detail(tx, q.Get("id"))
	if err != nil {
		return nil, err
	}
	if _, _, err = calendar.Selected(ctx, tx, event, key); err != nil {
		return nil, err
	}
	if q.Get("knowledge") == "1" {
		relations, err := calendar.KnowledgeRelations(ctx, tx, event, key)
		if err != nil {
			return nil, err
		}
		return map[string]any{"instance": instance, "relations": relations}, tx.Commit()
	}
	// 只读原件的当前标题和版本。已删、跨实例或类型不符的软引用不可见。
	rows, err := tx.QueryContext(ctx, `SELECT l.target_kind,l.target_id,l.target_instance,r.title,m.version
 FROM calendar_event_relations l JOIN records r ON r.id=l.target_id AND r.kind='note'
 JOIN note_meta m ON m.record_id=r.id
 WHERE l.event_id=? AND l.original_key=? AND l.target_kind='note' AND l.target_instance=?
 AND l.target_id=CAST(r.id AS TEXT) ORDER BY l.target_id`, event.ID, key, instance)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	relations := []calendarRelation{}
	for rows.Next() {
		var item calendarRelation
		if err = rows.Scan(&item.Kind, &item.TargetID, &item.TargetInstance, &item.Title, &item.Version); err != nil {
			return nil, err
		}
		relations = append(relations, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{"instance": instance, "relations": relations}, tx.Commit()
}
