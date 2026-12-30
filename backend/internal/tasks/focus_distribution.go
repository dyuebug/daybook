package tasks

import (
	"database/sql"
	"encoding/json"
	"time"
)

type focusDay struct {
	Date    string    `json:"date"`
	Today   string    `json:"today"`
	Hours   [24]int64 `json:"hours"`
	Seconds int64     `json:"seconds"`
}

// 分布使用与复盘一致的片段、时区跳变和小时边界。todaySeconds 继续只含封口片段，
// 前端自 resumedAt 起走时，避免当前运行段累计两次。
func (out *focusResult) distribute(tx *sql.Tx, now time.Time, period DateRange) error {
	start, end := period.Start.Unix(), min(period.End.Unix(), now.Unix())
	rows, err := tx.Query(insightFocusSpans+"SELECT a,b FROM parts", start, end)
	if err != nil {
		return err
	}
	defer rows.Close()
	d := &out.Distribution
	d.Today, d.Date = now.Format(time.DateOnly), period.Start.Format(time.DateOnly)
	var report focusReport
	days := make(map[string]int64)
	for rows.Next() {
		var a, b int64
		if err = rows.Scan(&a, &b); err != nil {
			return err
		}
		report.addSpan(a, b, now.Location(), days)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	d.Hours, d.Seconds = report.Hours, days[d.Date]
	if d.Date == d.Today {
		out.TodaySeconds = d.Seconds
		if a := out.Active; a != nil && a.State == "running" && !focusBreak(a.Mode) {
			out.TodaySeconds -= max(0, end-max(start, a.ResumedAt))
		}
		return nil
	}
	return tx.QueryRow(`SELECT coalesce(sum(min(g.ended_at,?2)-max(g.started_at,?1)),0)
 FROM focus_segments g JOIN focus_sessions s ON s.id=g.session_id
 WHERE g.ended_at>?1 AND g.started_at<?2 AND s.deleted_at IS NULL
 AND s.state IN ('running','paused','finished')`, out.DayStart, out.DayEnd).Scan(&out.TodaySeconds)
}

type focusTaskTotal struct {
	EstimateMinutes int64 `json:"estimateMinutes"`
	SavedSeconds    int64 `json:"savedSeconds"`
}

// 任务详情只读取时间和模式，不读取标题、备注或其他任务的会话。
type taskFocusSession struct {
	ID        int64  `json:"id"`
	StartedAt int64  `json:"startedAt"`
	EndedAt   int64  `json:"endedAt"`
	Elapsed   int64  `json:"elapsed"`
	Mode      string `json:"mode"`
}

func taskFocusSummary(tx *sql.Tx, id int64, expected string, sessions bool) (map[string]any, error) {
	instance, err := instanceID(tx)
	if err != nil {
		return nil, err
	}
	if expected != "" && expected != instance {
		return nil, ErrConflict
	}
	const saved = " FROM focus_sessions WHERE " + focusSaved + " AND task_id=?"
	var total, count int64
	if err = tx.QueryRow("SELECT coalesce(sum(elapsed),0),count(*)"+saved, id).Scan(&total, &count); err != nil {
		return nil, err
	}
	out := map[string]any{"instance": instance, "taskId": id, "totalSeconds": total, "count": count}
	if !sessions {
		return out, nil
	}
	var available bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM task_meta WHERE record_id=? AND deleted_at IS NULL)", id).Scan(&available); err != nil {
		return nil, err
	}
	if !available {
		return nil, ErrNotFound
	}
	rows, err := tx.Query("SELECT id,started_at,ended_at,elapsed,mode"+saved+
		" AND elapsed>0 ORDER BY ended_at DESC,id DESC LIMIT 20", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []taskFocusSession{}
	for rows.Next() {
		var item taskFocusSession
		if err = rows.Scan(&item.ID, &item.StartedAt, &item.EndedAt, &item.Elapsed, &item.Mode); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	out["sessions"] = items
	return out, rows.Err()
}

type focusGap struct {
	Start   string `json:"start"`
	End     string `json:"end"`
	Seconds int64  `json:"seconds"`
}

type focusInterruptions struct {
	Count   int        `json:"count"`
	Seconds int64      `json:"seconds"`
	Gaps    []focusGap `json:"gaps"`
}

// 仅对当前页及活动会话回查。有效片段之间的间隔是暂停时间，历史不臆造暂停原因。
func (out *focusResult) details(tx *sql.Tx, now time.Time) error {
	out.TaskTotals = make(map[int64]focusTaskTotal)
	out.Interruptions = make(map[int64]focusInterruptions)
	ids, tasks := []int64{}, []int64{}
	last, until := map[int64]int64{}, map[int64]int64{}
	include := func(s focusSession) {
		ids = append(ids, s.ID)
		last[s.ID], until[s.ID] = s.StartedAt, s.EndedAt
		if s.State == "running" {
			until[s.ID] = s.ResumedAt
		} else if s.State == "paused" {
			until[s.ID] = now.Unix()
		}
		if s.TaskID > 0 {
			tasks = append(tasks, s.TaskID)
		}
	}
	for _, s := range out.Records {
		include(s)
	}
	if a := out.Active; a != nil && !focusBreak(a.Mode) {
		include(*a)
	}
	if len(ids) == 0 {
		return nil
	}
	if len(tasks) > 0 {
		if err := out.readTaskTotals(tx, tasks); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT session_id,started_at,ended_at FROM focus_segments
 WHERE session_id IN (SELECT value FROM json_each(?)) ORDER BY session_id,started_at`, string(raw))
	if err != nil {
		return err
	}
	defer rows.Close()
	clock := func(t int64) string {
		return time.Unix(t, 0).In(now.Location()).Format("01-02 15:04:05 MST")
	}
	gap := func(id, end int64) {
		start := last[id]
		if end <= start {
			return
		}
		info := out.Interruptions[id]
		info.Count++
		info.Seconds += end - start
		if len(info.Gaps) < 20 {
			info.Gaps = append(info.Gaps, focusGap{clock(start), clock(end), end - start})
		}
		out.Interruptions[id] = info
	}
	for rows.Next() {
		var id, a, b int64
		if err = rows.Scan(&id, &a, &b); err != nil {
			return err
		}
		gap(id, a)
		last[id] = b
	}
	for id, end := range until {
		gap(id, end)
	}
	return rows.Err()
}

func (out *focusResult) readTaskTotals(tx *sql.Tx, tasks []int64) error {
	raw, err := json.Marshal(tasks)
	if err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT record_id,estimate_minutes,
 (SELECT coalesce(sum(elapsed),0) FROM focus_sessions WHERE task_id=record_id AND `+focusSaved+`)
 FROM task_meta WHERE record_id IN (SELECT value FROM json_each(?))`, string(raw))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var total focusTaskTotal
		if err = rows.Scan(&id, &total.EstimateMinutes, &total.SavedSeconds); err != nil {
			return err
		}
		out.TaskTotals[id] = total
	}
	return rows.Err()
}
