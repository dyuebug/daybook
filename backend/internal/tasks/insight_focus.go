package tasks

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"slices"
	"time"
)

// 只读快照。暂停和已结束会话取封口片段，运行中另补到 now 的尾段。
// 若调度器尚未结算已到期的会话，尾段最多计到目标时间。区间均左闭右开。
const insightFocusSpans = `WITH spans AS (
 SELECT g.session_id AS sid,max(g.started_at,?1) AS a,min(g.ended_at,?2) AS b
 FROM focus_segments g JOIN focus_sessions s ON s.id=g.session_id
 WHERE g.ended_at>?1 AND g.started_at<?2 AND s.deleted_at IS NULL
 AND s.state IN ('finished','paused','running') AND s.mode IN ('countup','pomodoro')
 UNION ALL
 SELECT id,max(resumed_at,?1),min(coalesce(target_at,?2),?2)
 FROM focus_sessions WHERE state IN ('running','paused') AND resumed_at IS NOT NULL
 AND deleted_at IS NULL AND mode IN ('countup','pomodoro')
), parts AS (SELECT * FROM spans WHERE b>a)
`

type focusTotals struct {
	Today   int64 `json:"todaySeconds"`
	Week    int64 `json:"weekSeconds"`
	Month   int64 `json:"monthSeconds"`
	Seconds int64 `json:"seconds"`
}

func insightFocusOverview(tx *sql.Tx, w insightWindow) (any, error) {
	var out focusTotals
	start := min(w.Start.Unix(), w.Week.Unix(), w.Month.Unix())
	err := tx.QueryRow(insightFocusSpans+`SELECT
        coalesce(sum(max(0,b-max(a,?3))),0),
        coalesce(sum(max(0,b-max(a,?4))),0),
        coalesce(sum(max(0,b-max(a,?5))),0),
        coalesce(sum(max(0,min(?7,b)-max(?6,a))),0)
        FROM parts WHERE b>min(?4,?5) OR a<?7`,
		start, w.Now.Unix(), w.Today.Unix(), w.Week.Unix(), w.Month.Unix(), w.Start.Unix(), w.End.Unix()).
		Scan(&out.Today, &out.Week, &out.Month, &out.Seconds)
	return out, err
}

type focusPoint struct {
	Date    string `json:"date"`
	Seconds int64  `json:"seconds"`
}
type focusShare struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Seconds   int64  `json:"seconds"`
	Available bool   `json:"available"`
}
type focusEntry struct {
	ID        int64  `json:"id"`
	TaskID    int64  `json:"taskId"`
	Title     string `json:"title"`
	Available bool   `json:"available"`
	Date      string `json:"date"`
	Clock     string `json:"clock"`
	Seconds   int64  `json:"seconds"`
	Note      string `json:"note"`
	Mode      string `json:"mode"`
	State     string `json:"state"`
}
type focusPage struct {
	Items []focusEntry `json:"items"`
	More  bool         `json:"more"`
}
type focusReport struct {
	focusTotals
	Count   int          `json:"count"`
	Average *int64       `json:"averageSeconds"`
	Daily   []focusPoint `json:"daily"`
	Weekly  []focusPoint `json:"weekly"`
	Hours   [24]int64    `json:"hours"`
	Tasks   []focusShare `json:"tasks"`
	Lists   []focusShare `json:"lists"`
	History focusPage    `json:"history"`
}

// 历史与汇总使用相同的片段。只为所需的 40 条记录读取标题及备注。
const focusInsightHistory = `
SELECT g.sid,g.seconds,s.started_at,s.mode,s.state,s.note,
 coalesce(s.task_id,0),coalesce(r.title,nullif(s.title,''),'自由专注'),
 m.record_id IS NOT NULL AND m.deleted_at IS NULL AND m.archived_at IS NULL
 FROM grouped g JOIN focus_sessions s ON s.id=g.sid
 LEFT JOIN task_meta m ON m.record_id=s.task_id LEFT JOIN records r ON r.id=m.record_id
 ORDER BY g.sid DESC`

func insightFocusRows(tx *sql.Tx, w insightWindow, offset int) (any, error) {
	query := insightFocusSpans + `, grouped AS (
 SELECT sid,sum(b-a) seconds FROM parts GROUP BY sid ORDER BY sid DESC LIMIT 41 OFFSET ?3
)`
	return readFocusPage(tx, w, query, w.Start.Unix(), min(w.Now.Unix(), w.End.Unix()), offset)
}

func readFocusPage(tx *sql.Tx, w insightWindow, query string, args ...any) (focusPage, error) {
	out := focusPage{Items: []focusEntry{}}
	rows, err := tx.Query(query+focusInsightHistory, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(out.Items) == 40 {
			out.More = true
			break
		}
		var s focusEntry
		var stamp int64
		if err = rows.Scan(&s.ID, &s.Seconds, &stamp, &s.Mode, &s.State, &s.Note, &s.TaskID, &s.Title, &s.Available); err != nil {
			return out, err
		}
		t := time.Unix(stamp, 0).In(w.Now.Location())
		s.Date, s.Clock = t.Format(time.DateOnly), t.Format("15:04")
		out.Items = append(out.Items, s)
	}
	return out, rows.Err()
}

func focusShares(data map[int64]focusShare) []focusShare {
	out := make([]focusShare, 0, len(data))
	for _, v := range data {
		out = append(out, v)
	}
	slices.SortFunc(out, func(a, b focusShare) int {
		return cmp.Or(cmp.Compare(b.Seconds, a.Seconds), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// 按所在地钟面切分。回拨的两个同名小时共同累计，跳过的小时保持零。
// 若时区切换不落在整点（例如 Lord Howe），先在偏移跳变处切分。
func (out *focusReport) addSpan(a, b int64, loc *time.Location, days map[string]int64) {
	for a < b {
		t := time.Unix(a, 0).In(loc)
		next := min(b, a+3600-int64(t.Minute()*60+t.Second()))
		if _, end := t.ZoneBounds(); !end.IsZero() && end.Unix() > a {
			next = min(next, end.Unix())
		}
		out.Hours[t.Hour()] += next - a
		days[t.Format(time.DateOnly)] += next - a
		a = next
	}
}

func (out *focusReport) series(w insightWindow, days map[string]int64) {
	// UTC 仅用于自然日标签迭代。实际秒数已按个人时区拆好。
	start, end := habitDate(w.Start.Format(time.DateOnly)), habitDate(w.End.Format(time.DateOnly))
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		day := d.Format(time.DateOnly)
		out.Daily = append(out.Daily, focusPoint{day, days[day]})
		if len(out.Weekly) == 0 || d.Weekday() == time.Monday {
			out.Weekly = append(out.Weekly, focusPoint{Date: habitMonday(d).Format(time.DateOnly)})
		}
		out.Weekly[len(out.Weekly)-1].Seconds += days[day]
	}
}

func insightFocus(tx *sql.Tx, w insightWindow) (any, error) {
	var out focusReport
	rows, err := tx.Query(insightFocusSpans+`SELECT p.sid,p.a,p.b,
 coalesce(s.task_id,CASE WHEN s.title='' THEN 0 ELSE -1 END),
 coalesce(r.title,CASE WHEN s.title='' THEN '自由专注' ELSE '已移除任务' END),
 m.record_id IS NOT NULL AND m.deleted_at IS NULL AND m.archived_at IS NULL,
 coalesce(l.id,0),coalesce(l.name,'无关联清单')
 FROM parts p JOIN focus_sessions s ON s.id=p.sid
 LEFT JOIN task_meta m ON m.record_id=s.task_id LEFT JOIN records r ON r.id=m.record_id
 LEFT JOIN task_lists l ON l.id=m.list_id
 WHERE p.b>min(?3,?4) OR p.a<?5 ORDER BY p.sid DESC`,
		min(w.Start.Unix(), w.Week.Unix(), w.Month.Unix()), w.Now.Unix(), w.Week.Unix(), w.Month.Unix(), w.End.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	days := map[string]int64{}
	tasks, lists := map[int64]focusShare{}, map[int64]focusShare{}
	// 倒序遍历时顺带收集首屏，不再扫描全部有效片段。
	first := make(map[int64]int64)
	var last int64
	for rows.Next() {
		var id, a, b int64
		var task, list focusShare
		if err = rows.Scan(&id, &a, &b, &task.ID, &task.Name, &task.Available, &list.ID, &list.Name); err != nil {
			return nil, err
		}
		out.Today += max(0, b-max(a, w.Today.Unix()))
		out.Week += max(0, b-max(a, w.Week.Unix()))
		out.Month += max(0, b-max(a, w.Month.Unix()))
		a, b = max(a, w.Start.Unix()), min(b, w.End.Unix())
		if a >= b {
			continue
		}
		if id != last {
			out.Count++
			last = id
		}
		if out.Count <= 40 {
			first[id] += b - a
		}
		out.Seconds += b - a
		task.Seconds = tasks[task.ID].Seconds + b - a
		list.Seconds = lists[list.ID].Seconds + b - a
		tasks[task.ID], lists[list.ID] = task, list
		out.addSpan(a, b, w.Now.Location(), days)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if out.Count > 0 {
		seconds := (out.Seconds + int64(out.Count)/2) / int64(out.Count)
		out.Average = &seconds
	}
	out.series(w, days)
	out.Tasks, out.Lists = focusShares(tasks), focusShares(lists)
	out.History.Items = []focusEntry{}
	if out.Count == 0 {
		return out, nil
	}
	raw, err := json.Marshal(first)
	if err != nil {
		return nil, err
	}
	out.History, err = readFocusPage(tx, w, `WITH grouped AS (
  SELECT CAST(key AS INTEGER) sid,value seconds FROM json_each(?)
)`, string(raw))
	out.History.More = out.Count > 40
	return out, err
}
