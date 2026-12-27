package tasks

import (
	"database/sql"
	"fmt"
	"time"
)

const alertCatchup = 24 * time.Hour

// 改区触发器只重新启用活动任务的跳时失败项。非活动任务暂时转为暂停，
// 待其恢复时由生命周期触发器重新计算。已关闭、已延后和固定提醒不受影响。
func pauseInvalidAlerts(tx *sql.Tx) error {
	var exists bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema
		WHERE type='table' AND name='task_alerts')`).Scan(&exists); err != nil || !exists {
		return err
	}
	_, err := tx.Exec(`UPDATE task_alerts SET state='cancelled',reason='',revision=revision+1
		WHERE kind='relative' AND enabled=1 AND snoozed=0 AND dismissed=0
		AND state='failed' AND fire_at=0 AND EXISTS(
			SELECT 1 FROM task_meta m WHERE m.record_id=task_alerts.record_id
			AND (m.status='done' OR m.archived_at IS NOT NULL OR m.deleted_at IS NOT NULL))`)
	return err
}

// 全天任务按截止日最后一分钟提醒，提前一天为提前 1440 分钟。
func relativeAt(date, clock string, minutes int, loc *time.Location) (int64, error) {
	if date == "" {
		return 0, fmt.Errorf("%w：请先选择截止日期", ErrInvalid)
	}
	if clock == "" {
		clock = "23:59"
	}
	due, err := TimePoint(date, clock, loc)
	if err != nil {
		return 0, err
	}
	return due.Unix() - int64(minutes)*60, nil
}

// 复制相对定义，固定时刻、临时延后、已读及关闭状态仅归属原实例。
// 完成后原提醒处于取消状态，但仍需复制用户没有主动移除的定义。
func cloneAlerts(tx *sql.Tx, fromID, toID int64) error {
	_, err := tx.Exec(`INSERT INTO task_alerts(record_id,kind,minutes,fire_at,dirty,state)
        SELECT m.record_id,'relative',a.minutes,0,m.due_date<>'',
          CASE WHEN m.due_date='' THEN 'cancelled' ELSE 'pending' END
        FROM task_alerts a JOIN task_meta m ON m.record_id=?
        WHERE a.record_id=? AND a.enabled=1 AND a.kind='relative'`, toID, fromID)
	return err
}

// 仅重算改期、改区或刚生成的提醒。读取列表时也通过 relativeAt 投影最新时间，
// 不依赖调度器是否已经执行下一轮。
func refreshAlerts(tx *sql.Tx, loc *time.Location) error {
	rows, err := tx.Query(`SELECT a.id,m.due_date,m.due_time,a.minutes
        FROM task_alerts a INDEXED BY task_alerts_dirty JOIN task_meta m ON a.record_id=m.record_id
        WHERE a.dirty=1 LIMIT 512`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type update struct {
		id, at        int64
		state, reason string
	}
	var changes []update
	for rows.Next() {
		var date, clock string
		var minutes int
		item := update{state: "pending"}
		if err = rows.Scan(&item.id, &date, &clock, &minutes); err != nil {
			return err
		}
		if item.at, err = relativeAt(date, clock, minutes, loc); err != nil {
			item.state, item.reason = "failed", err.Error()
		}
		changes = append(changes, item)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(changes) == 0 {
		return nil
	}
	stmt, err := tx.Prepare("UPDATE task_alerts SET fire_at=?,state=?,reason=?,dirty=0 WHERE id=?")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, item := range changes {
		if _, err = stmt.Exec(item.at, item.state, item.reason, item.id); err != nil {
			return err
		}
	}
	return nil
}

// DispatchAlerts 由原提醒调度器驱动。没有外部调用，领取和入箱在同一 SQLite
// 事务内完成。进程中断或写入失败会回滚到 pending，下一轮可以重新领取。
func DispatchAlerts(db *sql.DB, now time.Time) error {
	_, err := transaction(db, func(tx *sql.Tx) (int, error) {
		var dirty, due bool
		err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM task_alerts WHERE dirty=1),
            EXISTS(SELECT 1 FROM task_alerts WHERE state='pending' AND dirty=0 AND fire_at<=?)`, now.Unix()).Scan(&dirty, &due)
		if err != nil || (!dirty && !due) {
			return 0, err
		}
		if dirty {
			loc, e := Location(tx)
			if e != nil {
				return 0, e
			}
			if e = refreshAlerts(tx, loc); e != nil {
				return 0, e
			}
		}
		// 只领取有索引的到期待处理项，复核任务仍可见。
		if _, err = tx.Exec(`UPDATE task_alerts SET state='processing'
          WHERE id IN (SELECT a.id FROM task_alerts a INDEXED BY task_alerts_due
            JOIN task_meta m ON m.record_id=a.record_id
            WHERE a.state='pending' AND a.dirty=0 AND a.fire_at<=?
              AND m.status<>'done' AND m.deleted_at IS NULL AND m.archived_at IS NULL
            ORDER BY a.fire_at LIMIT 512)`, now.Unix()); err != nil {
			return 0, err
		}
		_, err = tx.Exec(`UPDATE task_alerts SET
            state=CASE WHEN fire_at<?1 THEN 'failed' ELSE 'sent' END,
            sent_at=CASE WHEN fire_at<?1 THEN 0 ELSE ?2 END,
            reason=CASE WHEN fire_at<?1 THEN '已超出 24 小时补发范围，可延后重新提醒' ELSE '' END,
            revision=revision+1
            WHERE state='processing'`, now.Add(-alertCatchup).Unix(), now.Unix())
		return 0, err
	})
	return err
}
