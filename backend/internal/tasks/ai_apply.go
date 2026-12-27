package tasks

import (
	"context"
	"database/sql"
	"fmt"
)

func (q aiRequest) apply(ctx context.Context, db *sql.DB) (any, error) {
	if !q.Confirm || q.Snapshot == "" || !requestKey.MatchString(q.RequestID) || len(q.Items) == 0 || len(q.Items) > 30 {
		return nil, ErrInvalid
	}
	return transaction(db, func(tx *sql.Tx) (any, error) {
		if err := checkInstance(tx, q.Instance); err != nil {
			return nil, err
		}
		fingerprint := aiDigest("task-ai", q)
		result := map[string]int{"applied": len(q.Items)}
		var previous string
		err := tx.QueryRow("SELECT fingerprint FROM task_requests WHERE request_id=?", q.RequestID).Scan(&previous)
		if err == nil {
			if previous != fingerprint {
				return nil, ErrConflict
			}
			return result, nil
		}
		if err != sql.ErrNoRows {
			return nil, err
		}
		s, err := q.source(tx)
		if err != nil {
			return nil, err
		}
		if s.Snapshot != q.Snapshot {
			return nil, ErrConflict
		}
		items, err := s.check(q, q.Items, true)
		if err != nil {
			return nil, err
		}
		if q.Op == "plan" {
			if err = aiPlan(tx, s.Now, q.Mode, s.Settings.Plan, items, true); err != nil {
				return nil, err
			}
		}
		for _, x := range items {
			if err = ctx.Err(); err != nil {
				return nil, err
			}
			if err = q.saveItem(tx, x); err != nil {
				return nil, err
			}
		}
		_, err = tx.Exec("INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES(?,?,?,0)", q.RequestID, []byte(fingerprint), len(items))
		return result, err
	})
}

// 每个操作只有固定白名单写入路径。模型没有设置状态、归档和删除的途径。
func (q aiRequest) saveItem(tx *sql.Tx, x aiItem) error {
	var p Patch
	switch q.Op {
	case "classify":
		if x.Original.ListID != x.ListID {
			var set string
			if err := tx.QueryRow("SELECT json_group_array(record_id) FROM task_meta WHERE parent_id=? AND deleted_at IS NULL AND archived_at IS NULL", x.ID).Scan(&set); err != nil {
				return err
			}
			if set != "[]" {
				if x.Original.SeriesID != 0 {
					return fmt.Errorf("%w：请在原任务中调整带子任务的重复系列清单", ErrInvalid)
				}
				if _, err := tx.Exec("UPDATE task_meta SET list_id=?,section_id=NULL WHERE record_id IN (SELECT value FROM json_each(?))", x.ListID, set); err != nil {
					return err
				}
				if err := touch(tx, set); err != nil {
					return err
				}
			}
		}
		p = Patch{ListID: &x.ListID, Priority: &x.Priority, EstimateMinutes: &x.EstimateMinutes, TagIDs: &x.TagIDs}
	case "estimate":
		p.EstimateMinutes = &x.EstimateMinutes
	case "describe":
		p.Body = &x.Body
	case "plan":
		p = Patch{Schedule: &x.Schedule, EstimateMinutes: &x.EstimateMinutes}
	case "parse", "split", "review":
		t := Task{Title: x.Title, Body: x.Body, Schedule: x.Schedule, Priority: x.Priority, ListID: x.ListID, TagIDs: x.TagIDs, EstimateMinutes: x.EstimateMinutes}
		if q.Op == "split" {
			t.ParentID = q.IDs[0]
		}
		created, err := create(tx, t)
		if err != nil {
			return err
		}
		if x.Repeat != "" {
			if err = setRepeat(tx, created, aiRule(x.Repeat), 1); err != nil {
				return err
			}
		}
		if x.Reminder != nil {
			_, err = (alertRequest{Kind: "relative", Minutes: *x.Reminder}).add(tx, created.ID, x.DueDate, x.DueTime)
		}
		return err
	default:
		return fmt.Errorf("%w：未知建议类型", ErrInvalid)
	}
	_, err := update(tx, *x.Original, p)
	return err
}
