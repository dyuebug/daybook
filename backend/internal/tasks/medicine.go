package tasks

import (
	"database/sql"
	"time"
)

// 消息只携带定位信息，不把药品名称、剂量或备注放入站内提醒和系统通知。
type medicineNotice struct {
	ID      int64  `json:"id"`
	Version int64  `json:"version"`
	Date    string `json:"date"`
	Time    string `json:"time"`
	At      int64  `json:"at"`
}

// 用药按个人时区的今日计划提醒。原时区内优先取精确瞬间，避免回拨小时提前提醒。
func MedicineDue(date, clock, zone string, measuredAt *time.Time, now time.Time) (int64, bool) {
	if date != now.Format(time.DateOnly) || clock == "" {
		return 0, false
	}
	if measuredAt != nil && zone == now.Location().String() {
		return measuredAt.Unix(), !measuredAt.After(now)
	}
	at, err := TimePoint(date, clock, now.Location())
	return at.Unix(), err == nil && !at.After(now)
}

func medicineNotices(tx *sql.Tx, now time.Time) ([]medicineNotice, error) {
	rows, err := tx.Query(`SELECT r.id,d.version,r.date,r.time,d.timezone,d.measured_at
 FROM records r JOIN health_details d ON d.record_id=r.id
 WHERE r.kind='med' AND r.date=? AND r.remind=1 AND r.done=0
 AND d.metric='med' AND d.deleted_at IS NULL AND d.notice_read_version!=d.version
 ORDER BY r.time DESC,r.id DESC`, now.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var notices []medicineNotice
	for rows.Next() {
		var n medicineNotice
		var zone string
		var stamp *int64
		if err := rows.Scan(&n.ID, &n.Version, &n.Date, &n.Time, &zone, &stamp); err != nil {
			return nil, err
		}
		var at *time.Time
		if stamp != nil {
			t := time.Unix(*stamp, 0)
			at = &t
		}
		if when, due := MedicineDue(n.Date, n.Time, zone, at, now); due {
			n.At = when
			notices = append(notices, n)
		}
	}
	return notices, rows.Err()
}
