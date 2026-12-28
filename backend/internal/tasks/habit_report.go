package tasks

import (
	"database/sql"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// 全勤以有计划的自然日计，周目标只在完整周的周日参加。成就和连续共用此口径。
func countsForFullDay(d habitDay) bool {
	return d.Planned && (d.Goal.Kind != "weekly" || !d.Transition && habitWeekday(habitDate(d.Date)) == 7)
}

type habitReportQuery struct {
	view, period, instance, date, from, to string
	category                               string
	filterCategory                         bool
	id                                     int64
}

func parseHabitReport(raw string) (habitReportQuery, error) {
	p, err := url.ParseQuery(raw)
	q := habitReportQuery{view: p.Get("view"), period: p.Get("range"), instance: p.Get("instance"), date: p.Get("date"),
		from: p.Get("from"), to: p.Get("to"), category: p.Get("category"), filterCategory: p.Has("category")}
	if err != nil {
		return q, ErrInvalid
	}
	for k, values := range p {
		if len(values) != 1 || values[0] == "" && k != "category" {
			return q, ErrInvalid
		}
		switch k {
		case "view", "range", "date", "from", "to", "instance":
		case "category":
			if q.category != "" && !validText(q.category, 40) {
				return q, ErrInvalid
			}
		case "id":
			q.id, err = strconv.ParseInt(values[0], 10, 64)
			if err != nil || q.id < 0 {
				return q, ErrInvalid
			}
		default:
			return q, ErrInvalid
		}
	}
	if q.view == "" {
		q.view = "stats"
	}
	if q.view == "streak" {
		if q.period == "" {
			q.period = "year"
		}
		if q.from != "" || q.to != "" || q.date != "" && !ValidDate(q.date) {
			return q, ErrInvalid
		}
	} else if q.view == "stats" {
		if q.period == "" {
			q.period = "week"
		}
		if q.date != "" && (q.period != "week" && q.period != "month" || !ValidDate(q.date)) {
			return q, ErrInvalid
		}
		if q.period != "custom" && (q.from != "" || q.to != "") {
			return q, ErrInvalid
		}
	} else {
		return q, ErrInvalid
	}
	return q, nil
}

type habitReportWindow struct {
	Instance string `json:"instance"`
	Today    string `json:"today"`
	Timezone string `json:"timezone"`
	View     string `json:"view"`
	Range    string `json:"range"`
	From     string `json:"from"`
	To       string `json:"to"`
	Prev     string `json:"prev"`
	Next     string `json:"next"`
}

func (q habitReportQuery) window(now time.Time) (habitReportWindow, error) {
	w := habitReportWindow{Today: habitISO(now), Timezone: now.Location().String(), View: q.view, Range: q.period}
	if q.view == "streak" {
		return w.calendar(q.date)
	}
	switch q.period {
	case "year":
		w.From, w.To = w.Today[:4]+"-01-01", w.Today
	case "lastYear":
		last := strconv.Itoa(now.Year() - 1)
		w.From, w.To = last+"-01-01", last+"-12-31"
	case "week", "month", "lastWeek", "lastMonth":
		var err error
		w, err = w.calendar(q.date)
		if err != nil {
			return w, err
		}
		w.To = min(w.To, w.Today)
	case "today", "yesterday", "custom":
		period, err := insightPeriod(now, q.period, q.from, q.to)
		if err != nil {
			return w, err
		}
		w.From = habitISO(period.Start)
		w.To = habitISO(habitDate(habitISO(period.End)).AddDate(0, 0, -1))
	default:
		return w, ErrInvalid
	}
	if !ValidDate(w.From) || !ValidDate(w.To) || w.From > w.To || !habitDate(w.To).Before(habitDate(w.From).AddDate(0, 0, 367)) {
		return w, habitInvalid("请选择不超过 367 个自然日的日期范围")
	}
	return w, nil
}

// 连续页和周月报共用自然周期。先定位到首日再翻页，避免 31 日跨入下下月。
func (w habitReportWindow) calendar(anchor string) (habitReportWindow, error) {
	if anchor == "" {
		anchor = w.Today
	}
	if anchor > w.Today {
		return w, ErrInvalid
	}
	d := habitDate(anchor)
	var years, months, days int
	switch w.Range {
	case "week", "lastWeek":
		d, days = habitMonday(d), 7
	case "month", "lastMonth":
		d, months = d.AddDate(0, 0, 1-d.Day()), 1
	case "year":
		d, years = habitDate(anchor[:4]+"-01-01"), 1
	default:
		return w, ErrInvalid
	}
	if w.Range == "lastWeek" || w.Range == "lastMonth" {
		if w.View != "stats" {
			return w, ErrInvalid
		}
		d = d.AddDate(0, -months, -days)
	}
	w.From = habitISO(d)
	w.Prev = habitISO(d.AddDate(-years, -months, -days))
	next := d.AddDate(years, months, days)
	w.To, w.Next = habitISO(next.AddDate(0, 0, -1)), habitISO(next)
	if !ValidDate(w.Prev) {
		w.Prev = ""
	}
	if w.Next > w.Today || !ValidDate(w.Next) {
		w.Next = ""
	}
	return w, nil
}

// 周报、月报和完整上期共用同一份记录，向前补齐周期首日所在周以判定周目标归属。
func (w habitReportWindow) firstWeek() time.Time {
	if w.View == "stats" && w.Prev != "" {
		return habitMonday(habitDate(w.Prev))
	}
	return habitMonday(habitDate(w.From))
}

func serveHabitReport(db *sql.DB, r *http.Request) (any, error) {
	return habitReportAt(db, r, time.Time{})
}

func habitReportAt(db *sql.DB, r *http.Request, now time.Time) (habitReportData, error) {
	var out habitReportData
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return out, ErrNotFound
	}
	raw := r.URL.RawQuery
	export := r.URL.Path == "/api/tasks/habit-export"
	var opts exportOptions
	if export {
		var err error
		raw, opts, err = parseExport(r)
		if err != nil {
			return out, err
		}
	}
	q, err := parseHabitReport(raw)
	if err != nil {
		return out, err
	}
	list, err := transactionContext(r.Context(), db, func(tx *sql.Tx) ([]*habit, error) {
		instance, err := instanceID(tx)
		if err != nil {
			return nil, err
		}
		if q.instance != "" && q.instance != instance {
			return nil, ErrConflict
		}
		loc, err := Location(tx)
		if err != nil {
			return nil, err
		}
		if now.IsZero() {
			now = time.Now()
		}
		out.habitReportWindow, err = q.window(now.In(loc))
		if err != nil {
			return nil, err
		}
		out.Instance = instance
		// 统计只需要区间涉及的完整周。连续视图的三项指标以全部历史为准。
		first := out.firstWeek()
		last := habitMonday(habitDate(out.To)).AddDate(0, 0, 6)
		period := habitEntryRange{habitISO(first), min(out.Today, habitISO(last))}
		if q.view == "streak" {
			period = habitEntryRange{firstHabitGoal, out.Today}
		}
		list, err := readHabitData(tx, 0, habitRead{today: out.Today, periods: []habitEntryRange{period}})
		if err == nil && export {
			err = out.loadExport(tx, opts)
		}
		return list, err
	})
	if err != nil {
		return out, err
	}
	// 只在同一快照中批量取计划和记录，释放单连接后再扫描日期。
	err = out.populate(r.Context(), list, q)
	return out, err
}
