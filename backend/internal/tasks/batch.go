package tasks

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

type taskRef struct {
	ID      int64 `json:"id"`
	Version int64 `json:"version"`
}

type batchRequest struct {
	Action      string    `json:"action"`
	Items       []taskRef `json:"items"`
	Instance    string    `json:"instance"`
	RequestID   string    `json:"requestId"`
	Priority    *int      `json:"priority"`
	ListID      *int64    `json:"listId"`
	DueDate     *string   `json:"dueDate"`
	Confirm     bool      `json:"confirm"`
	UndoToken   string    `json:"undoToken"`
	RepeatScope string    `json:"repeatScope,omitempty"`
}

type batchResponse struct {
	Items     []taskView `json:"items"`
	Removed   []int64    `json:"removed"`
	UndoToken string     `json:"undoToken,omitempty"`
}

// 只保留结果编号和版本，断线重试时回读，避免在幂等表中复制用户内容。
type receipt struct {
	Items   []taskRef
	Removed []int64
}

func (b batchRequest) validate() error {
	if b.RepeatScope != "" && (b.Action != "move" || b.RepeatScope != "one" && b.RepeatScope != "future") {
		return ErrInvalid
	}
	if b.Instance == "" || !requestKey.MatchString(b.RequestID) || len(b.Items) > 10000 {
		return ErrInvalid
	}
	if (b.Action == "priority") != (b.Priority != nil) || b.Priority != nil && (*b.Priority < 0 || *b.Priority >= len(priorities)) ||
		(b.Action == "move") != (b.ListID != nil) || b.ListID != nil && *b.ListID <= 0 ||
		(b.Action == "date") != (b.DueDate != nil) || b.DueDate != nil && *b.DueDate != "" && !ValidDate(*b.DueDate) ||
		(b.Action == "purge" || b.Action == "empty") != b.Confirm {
		return ErrInvalid
	}
	if b.Action == "undo" {
		if len(b.Items) != 0 || !requestKey.MatchString(b.UndoToken) {
			return ErrInvalid
		}
		return nil
	}
	if len(b.Items) == 0 || b.UndoToken != "" {
		return ErrInvalid
	}
	seen := make(map[int64]bool, len(b.Items))
	for _, item := range b.Items {
		if item.ID <= 0 || item.Version < 1 || seen[item.ID] {
			return ErrInvalid
		}
		seen[item.ID] = true
	}
	return nil
}

func batch(db *sql.DB, b batchRequest, loc *time.Location) (batchResponse, error) {
	if err := b.validate(); err != nil {
		return batchResponse{}, err
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return batchResponse{}, err
	}
	sum := sha256.Sum256(raw)
	return transaction(db, func(tx *sql.Tx) (batchResponse, error) {
		var out batchResponse
		if err := checkInstance(tx, b.Instance); err != nil {
			return out, err
		}
		var fingerprint []byte
		var saved string
		err := tx.QueryRow(`SELECT r.fingerprint,coalesce(b.receipt,'') FROM task_requests r
			LEFT JOIN task_batches b USING(request_id) WHERE r.request_id=?`, b.RequestID).Scan(&fingerprint, &saved)
		if err == nil {
			if saved == "" || !bytes.Equal(fingerprint, sum[:]) {
				return out, ErrConflict
			}
			var previous receipt
			if err = json.Unmarshal([]byte(saved), &previous); err != nil {
				return out, err
			}
			ids := make([]int64, len(previous.Items))
			for i, it := range previous.Items {
				ids[i] = it.ID
			}
			if out.Items, err = batchViews(tx, ids, loc); err != nil {
				return out, err
			}
			for i, it := range out.Items {
				if it.Version != previous.Items[i].Version {
					return out, ErrConflict
				}
			}
			out.Removed = previous.Removed
			out.UndoToken, err = replayToken(tx, b.RequestID)
			return out, err
		}
		if err != sql.ErrNoRows {
			return out, err
		}
		ids, removed, token, err := b.apply(tx, loc)
		if err != nil {
			return out, err
		}
		out.Removed, out.UndoToken = removed, token
		out.Items, err = batchViews(tx, ids, loc)
		if err != nil {
			return out, err
		}
		r := receipt{Removed: removed}
		for _, it := range out.Items {
			r.Items = append(r.Items, taskRef{it.ID, it.Version})
		}
		data, err := json.Marshal(r)
		if err != nil {
			return out, err
		}
		if _, err = tx.Exec("INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES(?,?,0,0)", b.RequestID, sum[:]); err != nil {
			return out, err
		}
		_, err = tx.Exec("INSERT INTO task_batches(request_id,receipt) VALUES(?,?)", b.RequestID, string(data))
		return out, err
	})
}

// 以下集合只含 Go 整数，编码不会失败。单个数组参数避开 SQLite 绑定变量上限。
func idSet(ids []int64) string {
	raw, _ := json.Marshal(ids)
	return string(raw)
}

func batchViews(tx *sql.Tx, ids []int64, loc *time.Location) ([]taskView, error) {
	items := make([]taskView, 0, len(ids))
	if len(ids) == 0 {
		return items, nil
	}
	rows, err := tx.Query(projection+"m.record_id IN (SELECT value FROM json_each(?)) ORDER BY m.record_id", idSet(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := time.Now().In(loc)
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, view(t, now))
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(items) != len(ids) {
		return nil, ErrConflict
	}
	return items, nil
}

func (b batchRequest) checkTargets(tx *sql.Tx) ([]int64, error) {
	scope := "m.deleted_at IS NULL AND m.archived_at IS NULL"
	switch b.Action {
	case "restore", "purge", "empty":
		scope = "m.deleted_at IS NOT NULL"
	case "delete":
		scope = "m.deleted_at IS NULL"
	case "unarchive":
		scope = "m.deleted_at IS NULL AND m.archived_at IS NOT NULL"
	case "complete", "reopen", "date", "priority", "move", "archive", "reorder":
	default:
		return nil, ErrInvalid
	}
	var count int
	refs, _ := json.Marshal(b.Items)
	// 固定从请求集合开始查主键，避免 SQLite 按活动索引逐行重新扫描整个 JSON。
	err := tx.QueryRow(`SELECT count(*) FROM json_each(?) j CROSS JOIN task_meta m
		ON m.record_id=json_extract(j.value,'$.id') AND m.version=json_extract(j.value,'$.version')
		CROSS JOIN records r ON r.id=m.record_id AND r.kind='task' WHERE `+scope, string(refs)).Scan(&count)
	if err != nil {
		return nil, err
	}
	if count != len(b.Items) {
		return nil, ErrConflict
	}
	if b.Action == "empty" {
		if err = tx.QueryRow("SELECT count(*) FROM task_meta WHERE deleted_at IS NOT NULL").Scan(&count); err != nil {
			return nil, err
		}
		if count != len(b.Items) {
			return nil, fmt.Errorf("%w：回收站内容已变化", ErrConflict)
		}
	}
	ids := make([]int64, len(b.Items))
	for i, item := range b.Items {
		ids[i] = item.ID
	}
	return ids, nil
}

func (b batchRequest) apply(tx *sql.Tx, loc *time.Location) (ids, removed []int64, token string, err error) {
	removed = []int64{}
	if b.Action == "undo" {
		ids, err = undo(tx, b.UndoToken)
		return
	}
	ids, err = b.checkTargets(tx)
	if err != nil {
		return
	}
	set := idSet(ids)
	if b.Action == "move" || b.Action == "delete" {
		if err = checkActiveChildren(tx, set); err != nil {
			return
		}
	}
	switch b.Action {
	case "purge", "empty":
		removed = ids
		ids, err = purge(tx, removed)
		return
	case "restore":
		ids, err = restoreDeleted(tx, ids)
		return
	case "complete", "reopen", "priority", "move", "reorder", "delete":
		token, err = saveUndo(tx, b.RequestID, ids)
		if err != nil {
			return
		}
	}
	switch b.Action {
	case "date":
		err = changeDates(tx, set, *b.DueDate, loc)
	case "reorder":
		err = reorder(tx, ids)
	case "delete":
		err = deleteBatch(tx, set)
	case "archive":
		_, err = tx.Exec("UPDATE task_meta SET archived_at=unixepoch() WHERE record_id IN (SELECT value FROM json_each(?))", set)
	case "unarchive":
		_, err = tx.Exec("UPDATE task_meta SET archived_at=NULL WHERE record_id IN (SELECT value FROM json_each(?))", set)
		if err == nil {
			err = fallbackInbox(tx, set)
		}
	case "complete", "reopen":
		var transitions []repeatStatus
		transitions, err = repeatStatuses(tx, "SELECT value FROM json_each(?)", set)
		if err != nil {
			return
		}
		done := b.Action == "complete"
		_, err = tx.Exec(`UPDATE task_meta SET status=CASE WHEN ?1 THEN 'done' WHEN status='done' THEN 'todo' ELSE status END,
			completed_at=CASE WHEN ?1 AND status='done' THEN completed_at WHEN ?1 THEN unixepoch() END
			WHERE record_id IN (SELECT value FROM json_each(?2))`, done, set)
		if err == nil {
			_, err = tx.Exec("UPDATE records SET done=? WHERE id IN (SELECT value FROM json_each(?))", done, set)
		}
		if err == nil {
			err = applyTransitions(tx, transitions)
		}
	case "priority":
		_, err = tx.Exec("UPDATE task_meta SET priority=? WHERE record_id IN (SELECT value FROM json_each(?))", *b.Priority, set)
		if err == nil {
			_, err = tx.Exec("UPDATE records SET tag=? WHERE id IN (SELECT value FROM json_each(?))", priorities[*b.Priority], set)
		}
	case "move":
		var ok bool
		err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM task_lists WHERE id=? AND archived_at IS NULL)", *b.ListID).Scan(&ok)
		if err != nil {
			return
		}
		if !ok {
			err = ErrInvalid
			return
		}
		_, err = tx.Exec(`UPDATE task_meta SET list_id=?1,section_id=CASE WHEN list_id=?1 THEN section_id END
			WHERE record_id IN (SELECT value FROM json_each(?2))`, *b.ListID, set)
		if err == nil && b.RepeatScope == "future" {
			err = moveTemplates(tx, set, token)
		}
	}
	if err == nil {
		err = touch(tx, set)
	}
	return
}

func touch(tx *sql.Tx, set string) error {
	if _, err := tx.Exec("UPDATE task_meta SET version=version+1 WHERE record_id IN (SELECT value FROM json_each(?))", set); err != nil {
		return err
	}
	_, err := tx.Exec("UPDATE records NOT INDEXED SET updated=unixepoch() WHERE kind='task' AND id IN (SELECT value FROM json_each(?))", set)
	return err
}
