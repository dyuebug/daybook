package tasks

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"

	"daybook/backend/internal/webapi"
)

type repeatChange struct {
	Action      string      `json:"action"`
	Rule        *repeatRule `json:"rule"`
	NextID      int64       `json:"nextId,omitempty"`
	NextVersion int64       `json:"nextVersion,omitempty"`
}

type repeatView struct {
	Instance    string      `json:"instance"`
	Version     int64       `json:"version"`
	Index       int         `json:"index"`
	Rule        *repeatRule `json:"rule"`
	Current     bool        `json:"current"`
	Active      bool        `json:"active"`
	Skipped     bool        `json:"skipped"`
	NextID      int64       `json:"nextId"`
	NextVersion int64       `json:"nextVersion"`
}

func readRepeat(q reader, id int64) (repeatView, error) {
	var out repeatView
	var raw string
	err := q.QueryRow(`SELECT (SELECT value FROM prefs WHERE key='tasks.instance'),m.version,coalesce(o.ordinal,0),coalesce(o.rule,'null'),
    m.series_id IS NULL OR s.head_id IS m.record_id,
    s.head_id IS m.record_id AND s.stopped=0 AND m.status<>'done' AND o.skipped=0
      AND m.deleted_at IS NULL AND m.archived_at IS NULL,
    coalesce(o.skipped,0),coalesce(n.record_id,0),coalesce(n.version,0)
 FROM task_meta m LEFT JOIN task_occurrences o ON o.record_id=m.record_id
 LEFT JOIN task_series s ON s.id=o.series_id
 LEFT JOIN task_meta n ON n.record_id=s.head_id AND n.record_id<>m.record_id
   AND n.status<>'done' AND n.deleted_at IS NULL
 WHERE m.record_id=?`, id).Scan(&out.Instance, &out.Version, &out.Index, &raw, &out.Current, &out.Active, &out.Skipped, &out.NextID, &out.NextVersion)
	if err == sql.ErrNoRows {
		return out, ErrNotFound
	}
	if err == nil {
		err = json.Unmarshal([]byte(raw), &out.Rule)
	}
	return out, err
}

func repeatInfo(db *sql.DB, id int64) (any, error) { return readRepeat(db, id) }

func repeatPost(db *sql.DB, w http.ResponseWriter, r *http.Request, id int64) (any, error) {
	var req struct {
		repeatChange
		Instance  string `json:"instance"`
		RequestID string `json:"requestId"`
		Version   int64  `json:"version"`
	}
	if err := webapi.Decode(w, r, &req); err != nil {
		return nil, fmt.Errorf("%w：%s", ErrInvalid, err)
	}
	_, err := mutate(db, "repeat", id, mutation{Instance: req.Instance, RequestID: req.RequestID, Version: req.Version, Repeat: &req.repeatChange})
	if err != nil {
		return nil, err
	}
	return repeatInfo(db, id)
}

func (c repeatChange) apply(tx *sql.Tx, t Task) (Task, error) {
	if (c.Action == "set") != (c.Rule != nil) || c.Action != "deleteFuture" && (c.NextID != 0 || c.NextVersion != 0) {
		return Task{}, ErrInvalid
	}
	state, err := readRepeat(tx, t.ID)
	if err != nil {
		return Task{}, err
	}
	switch c.Action {
	case "set":
		if !state.Current || t.Status == Done || state.Skipped {
			return Task{}, fmt.Errorf("%w：仅可为当前未完成实例设置规则", ErrInvalid)
		}
		err = setRepeat(tx, t, *c.Rule, max(1, state.Index))
	case "stop":
		if !state.Active {
			return Task{}, ErrConflict
		}
		err = stopRepeat(tx, t.SeriesID)
	case "deleteFuture":
		if c.NextID <= 0 || state.NextID != c.NextID || state.NextVersion != c.NextVersion {
			return Task{}, fmt.Errorf("%w：后续任务已变化，请重新确认", ErrConflict)
		}
		if err = deleteOccurrence(tx, c.NextID); err == nil {
			err = stopRepeat(tx, t.SeriesID)
		}
	case "delete", "skip":
		if !state.Active {
			return Task{}, ErrConflict
		}
		// 两种操作均消费本次计划，不计完成。恢复旧实例后再切换状态也不能撤回后继。
		if err = checkChange(tx.Exec("UPDATE task_occurrences SET skipped=1 WHERE record_id=?", t.ID)); err != nil {
			return Task{}, err
		}
		if c.Action == "delete" {
			err = checkActiveChildren(tx, idSet([]int64{t.ID}))
			if err == nil {
				_, err = tx.Exec("UPDATE task_meta SET deleted_at=unixepoch() WHERE record_id=?", t.ID)
			}
		} else {
			_, err = tx.Exec("UPDATE task_meta SET archived_at=unixepoch() WHERE record_id=?", t.ID)
		}
		if err == nil {
			err = advanceRepeat(tx, t)
		}
		if err == nil {
			// 达到次数或结束日期时没有后继，避免恢复已跳过或已删除的末次记录后重新启动。
			_, err = tx.Exec("UPDATE task_series SET stopped=1 WHERE id=? AND head_id=?", t.SeriesID, t.ID)
		}
	default:
		return Task{}, ErrInvalid
	}
	if err != nil {
		return Task{}, err
	}
	if err = touch(tx, idSet([]int64{t.ID})); err != nil {
		return Task{}, err
	}
	return scanTask(tx.QueryRow(projection+"m.record_id=?", t.ID))
}

func stopRepeat(tx *sql.Tx, seriesID int64) error {
	return checkChange(tx.Exec("UPDATE task_series SET stopped=1 WHERE id=?", seriesID))
}

func deleteOccurrence(tx *sql.Tx, id int64) error {
	set := idSet([]int64{id})
	if err := checkActiveChildren(tx, set); err != nil {
		return err
	}
	if err := deleteBatch(tx, set); err != nil {
		return err
	}
	return touch(tx, set)
}
