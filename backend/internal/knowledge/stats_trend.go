package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

type trendDay struct {
	Date    string `json:"date"`
	Created int64  `json:"created"`
	Edited  *int64 `json:"edited"`
}
type knowledgeTrend struct {
	Since      int64      `json:"since"`
	Incomplete bool       `json:"incomplete"`
	Days       []trendDay `json:"days"`
}

// 将日期边界用 Go 时区规则转换为时间戳，SQLite 对索引列做范围计数。
// 覆盖期之前的日期返回 null，不用零填充未知历史。仅统计当前仍可访问的文档。
func statsTrend(ctx context.Context, tx *sql.Tx, f statsOptions, now time.Time) (knowledgeTrend, error) {
	var out knowledgeTrend
	err := tx.QueryRowContext(ctx, "SELECT since,incomplete FROM kb_edit_coverage WHERE id=1").Scan(&out.Since, &out.Incomplete)
	if err != nil {
		return out, err
	}
	var zone string
	if err = tx.QueryRowContext(ctx, "SELECT timezone FROM kb_daily_settings WHERE id=1").Scan(&zone); err != nil {
		return out, err
	}
	if zone == "" {
		zone = f.zone
	}
	if zone == "" {
		zone = "Local"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return out, errDailyZone
	}
	y, m, d := now.In(loc).Date()
	windows := make([][2]int64, f.days)
	out.Days = make([]trendDay, f.days)
	for i := range windows {
		day := d - f.days + i + 1
		start := time.Date(y, m, day, 0, 0, 0, 0, loc)
		end := time.Date(y, m, day+1, 0, 0, 0, 0, loc)
		windows[i] = [2]int64{start.UnixMilli(), end.UnixMilli()}
		out.Days[i].Date = time.Date(y, m, day, 12, 0, 0, 0, loc).Format(time.DateOnly)
	}
	data, err := json.Marshal(windows)
	if err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `WITH slots AS (
 SELECT key AS idx,json_extract(value,'$[0]') AS lo,json_extract(value,'$[1]') AS hi FROM json_each(?)
 )
 SELECT idx,
 (SELECT count(*) FROM kb_nodes n INDEXED BY kb_created_documents CROSS JOIN kb_books b ON b.id=n.book_id WHERE
 n.kind='document' AND n.deleted_at IS NULL AND b.deleted_at IS NULL AND n.created_at>=lo AND n.created_at<hi),
 (SELECT count(*) FROM kb_edit_events e INDEXED BY kb_events_by_date CROSS JOIN kb_visible_edits v ON v.id=e.node_id
 WHERE e.edited_at>=lo AND e.edited_at<hi)
 FROM slots`, string(data))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var index int
		var created, edited int64
		if err = rows.Scan(&index, &created, &edited); err != nil {
			return out, err
		}
		out.Days[index].Created = created
		if windows[index][1] > out.Since {
			out.Days[index].Edited = &edited
		}
	}
	return out, rows.Err()
}

type calendarDay struct {
	Date   string `json:"date"`
	ID     string `json:"id"`
	BookID string `json:"bookId"`
	Title  string `json:"title"`
}

func statsCalendar(ctx context.Context, tx *sql.Tx, month string) ([]calendarDay, error) {
	first, err := time.Parse("2006-01", month)
	if err != nil {
		return nil, errInput
	}
	rows, err := tx.QueryContext(ctx, `SELECT d.day,v.id,v.book_id,v.title
 FROM kb_daily_notes d JOIN kb_visible_edits v ON d.node_id=v.id
 WHERE d.day>=? AND d.day<? ORDER BY d.day`, first.Format(time.DateOnly), first.AddDate(0, 1, 0).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	return collect(rows, func(r scanner) (calendarDay, error) {
		var c calendarDay
		err := r.Scan(&c.Date, &c.ID, &c.BookID, &c.Title)
		return c, err
	})
}
