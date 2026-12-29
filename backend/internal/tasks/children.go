package tasks

import (
	"context"
	"database/sql"
	"net/url"
)

// 仅取当前可见父任务的直接活动子项。点开时再按 ID 与库实例读取详情。
func children(ctx context.Context, db *sql.DB, parentID int64, raw string) (any, error) {
	q, err := url.ParseQuery(raw)
	if err != nil || len(q) != 1 || len(q["instance"]) != 1 || q.Get("instance") == "" {
		return nil, ErrInvalid
	}
	return transactionContext(ctx, db, func(tx *sql.Tx) (any, error) {
		instance := q.Get("instance")
		if err := checkInstance(tx, instance); err != nil {
			return nil, err
		}
		var visible bool
		err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM task_meta m WHERE m.record_id=? AND "+visibleTask+")", parentID).Scan(&visible)
		if err != nil {
			return nil, err
		}
		if !visible {
			return nil, ErrNotFound
		}
		rows, err := tx.QueryContext(ctx, `SELECT m.record_id,r.title,m.status,m.priority,m.version
 FROM task_meta m JOIN records r ON r.id=m.record_id AND r.kind='task'
 WHERE m.parent_id=? AND `+visibleTask+` ORDER BY m.sort_order,m.record_id`, parentID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		type child struct {
			ID       int64  `json:"id"`
			Title    string `json:"title"`
			Status   string `json:"status"`
			Priority int    `json:"priority"`
			Version  int64  `json:"version"`
		}
		items := []child{}
		for rows.Next() {
			var c child
			if err = rows.Scan(&c.ID, &c.Title, &c.Status, &c.Priority, &c.Version); err != nil {
				return nil, err
			}
			items = append(items, c)
		}
		return map[string]any{"instance": instance, "items": items}, rows.Err()
	})
}
