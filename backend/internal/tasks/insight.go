package tasks

import (
	"database/sql"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// 所有统计共享同一快照、当前时刻和个人时区。End 为最后一天之后的自然日边界。
type insightWindow struct {
	Now, Today, Week, Month, Start, End time.Time
}

func insightPeriod(now time.Time, period, from, to string) (insightWindow, error) {
	loc := now.Location()
	day := habitDate(habitISO(now))
	week := habitMonday(day)
	month := day.AddDate(0, 0, 1-day.Day())
	w := insightWindow{Now: now, Today: dayStart(day, loc), Week: dayStart(week, loc), Month: dayStart(month, loc)}
	first, last := day, day
	if period != "custom" && (from != "" || to != "") {
		return w, ErrInvalid
	}
	switch period {
	case "today":
	case "yesterday":
		first = day.AddDate(0, 0, -1)
		last = first
	case "week":
		first = week
	case "lastWeek":
		first, last = week.AddDate(0, 0, -7), week.AddDate(0, 0, -1)
	case "seven":
		first = day.AddDate(0, 0, -6)
	case "thirty":
		first = day.AddDate(0, 0, -29)
	case "month":
		first = month
	case "lastMonth":
		first, last = month.AddDate(0, -1, 0), month.AddDate(0, 0, -1)
	case "custom":
		if !ValidDate(from) || !ValidDate(to) || from > to || to > habitISO(day) {
			return w, fmt.Errorf("%w：请选择截至今天的有效起止日期", ErrInvalid)
		}
		first, last = habitDate(from), habitDate(to)
		if !last.Before(first.AddDate(0, 0, 3660)) {
			return w, fmt.Errorf("%w：一次最多查看 3660 个自然日", ErrInvalid)
		}
	default:
		return w, ErrInvalid
	}
	bounds, err := CalendarRange(habitISO(first), habitISO(last.AddDate(0, 0, 1)), loc)
	if err != nil || !bounds.Start.Before(bounds.End) {
		return w, ErrInvalid
	}
	w.Start, w.End = bounds.Start, bounds.End
	return w, nil
}

type insightRequest struct {
	section, period, from, to, kind, instance string
	id                                        int64
	offset                                    int
}

func parseInsight(raw string) (insightRequest, error) {
	q, err := url.ParseQuery(raw)
	r := insightRequest{section: q.Get("section"), period: q.Get("range"), from: q.Get("from"), to: q.Get("to"), kind: q.Get("kind"), instance: q.Get("instance")}
	if err != nil {
		return r, ErrInvalid
	}
	if !q.Has("section") {
		r.section = "overview"
	}
	if !q.Has("range") {
		r.period = "seven"
	}
	for key, values := range q {
		if len(values) != 1 || values[0] == "" {
			return r, ErrInvalid
		}
		switch key {
		case "section", "range", "from", "to", "instance":
		case "offset":
			if r.section != "taskRows" && r.section != "focusRows" {
				return r, ErrInvalid
			}
			r.offset, err = strconv.Atoi(values[0])
			if err != nil || r.offset < 0 || r.offset > 10000000 {
				return r, ErrInvalid
			}
		case "kind":
			if r.section != "taskRows" {
				return r, ErrInvalid
			}
		case "id":
			if r.section != "taskRows" || r.kind != "list" && r.kind != "priority" {
				return r, ErrInvalid
			}
			r.id, err = strconv.ParseInt(values[0], 10, 64)
			if err != nil || r.id < 0 || r.kind == "priority" && r.id > 3 || r.kind == "list" && r.id == 0 {
				return r, ErrInvalid
			}
		default:
			return r, ErrInvalid
		}
	}
	switch r.section {
	case "overview", "tasks", "focus", "habits", "focusRows":
	case "taskRows":
		switch r.kind {
		case "pending", "overdue", "today", "week", "all", "completed", "created", "stale":
		case "list", "priority":
			if !q.Has("id") {
				return r, ErrInvalid
			}
		default:
			return r, ErrInvalid
		}
	default:
		return r, ErrInvalid
	}
	return r, nil
}

func (r insightRequest) data(tx *sql.Tx, w insightWindow) (any, error) {
	switch r.section {
	case "tasks":
		return insightTasks(tx, w)
	case "taskRows":
		return insightTaskRows(tx, w, r.kind, r.id, r.offset)
	case "focus":
		return insightFocus(tx, w)
	case "focusRows":
		return insightFocusRows(tx, w, r.offset)
	case "habits":
		return insightHabits(tx, w)
	}
	tasks, err := insightTaskOverview(tx, w)
	if err != nil {
		return nil, err
	}
	focus, err := insightFocusOverview(tx, w)
	if err != nil {
		return nil, err
	}
	habits, err := insightHabitOverview(tx, w)
	if err != nil {
		return nil, err
	}
	return map[string]any{"tasks": tasks, "focus": focus, "habits": habits}, nil
}

func insightGet(db *sql.DB, raw string, now time.Time) (any, error) {
	r, err := parseInsight(raw)
	if err != nil {
		return nil, err
	}
	return transaction(db, func(tx *sql.Tx) (any, error) {
		loc, err := Location(tx)
		if err != nil {
			return nil, err
		}
		// 连接可能排队，先读到事务快照再取时，避免把刚提交的记录当成未来数据。
		if now.IsZero() {
			now = time.Now()
		}
		w, err := insightPeriod(now.In(loc), r.period, r.from, r.to)
		if err != nil {
			return nil, err
		}
		instance, err := instanceID(tx)
		if err != nil {
			return nil, err
		}
		if r.instance != "" && r.instance != instance {
			return nil, ErrConflict
		}
		data, err := r.data(tx, w)
		if err != nil {
			return nil, err
		}
		return map[string]any{"instance": instance, "today": habitISO(w.Today), "timezone": loc.String(),
			"from": habitISO(w.Start), "to": habitISO(w.End.Add(-time.Second)), "section": r.section, "data": data}, nil
	})
}
