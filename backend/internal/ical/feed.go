package ical

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/webapi"
)

// ServeFeed 验证订阅令牌，固定本次读取上界，防止持续写入使响应无法结束。
func ServeFeed(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	if !webapi.Match(strings.TrimSuffix(r.PathValue("token"), ".ics"), storage.Pref(db, "feed")) {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	var last int64
	if err := db.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM records").Scan(&last); err != nil {
		http.Error(w, "calendar unavailable", 500)
		return
	}
	// 同一次订阅的所有分页按请求开始时的任务时区解释。
	taskLoc, err := tasks.Location(db)
	if err != nil {
		http.Error(w, "calendar unavailable", 500)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	err = Stream(w, time.Local, func(emit func(Event) error) error {
		var cursor int64
		for cursor < last {
			batch, next, err := calendarBatch(ctx, db, cursor, last, taskLoc)
			if err != nil || next == cursor {
				return err
			}
			for _, event := range batch {
				if err := emit(event); err != nil {
					return err
				}
			}
			cursor = next
		}
		return nil
	})
	if err != nil {
		// 可能已经写入部分响应，中止传输以免客户端接收残缺的日历。
		panic(http.ErrAbortHandler)
	}
}

// 先关闭游标再写网络，避免慢客户端长期占用唯一的数据库连接。
func calendarBatch(ctx context.Context, db *sql.DB, after, last int64, taskLoc *time.Location) ([]Event, int64, error) {
	const size = 128
	// 订阅链接可能分享给第三方，不发布账目及其发生时间。
	rows, err := db.QueryContext(ctx, `SELECT id,kind,title,date,time,updated,done FROM records
 WHERE id>? AND id<=? AND kind NOT IN ('expense','income')
 AND (kind!='task' OR (date!='' AND `+tasks.VisibleRecordsSQL+`))
 AND (kind!='habit' OR (EXISTS(SELECT 1 FROM habit_meta h WHERE h.record_id=records.id AND h.archived_at IS NULL)
 AND (SELECT g.kind FROM habit_goals g WHERE g.record_id=records.id AND g.effective<=?
 ORDER BY g.effective DESC LIMIT 1) NOT IN ('weekly','weekdays')))
 AND NOT EXISTS(SELECT 1 FROM countdown_meta WHERE record_id=records.id AND archived=1)
 ORDER BY id LIMIT ?`, after, last, time.Now().In(taskLoc).Format(time.DateOnly), size)
	if err != nil {
		return nil, after, err
	}
	defer rows.Close()
	events := make([]Event, 0, size)
	for rows.Next() {
		var e Event
		var kind string
		var stamp int64
		var done bool
		if err = rows.Scan(&after, &kind, &e.Title, &e.Date, &e.Time, &stamp, &done); err != nil {
			return nil, after, err
		}
		if (kind == "task" || kind == "habit") && e.Time != "" {
			e.instant, err = tasks.TimePoint(e.Date, e.Time, taskLoc)
			if err != nil {
				// 切换时区后，旧时刻可能落入夏令时缺口。跳过该项，不截断后续事件。
				continue
			}
		}
		e.ID = kind + "-" + strconv.FormatInt(after, 10)
		e.Updated = time.Unix(stamp, 0)
		e.Daily = kind == "habit"
		e.Title = records.PublicTitle(kind, e.Title, "记录")
		if done {
			e.Title = "✓ " + e.Title
		}
		events = append(events, e)
	}
	return events, after, rows.Err()
}
