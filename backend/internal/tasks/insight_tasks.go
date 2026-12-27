package tasks

import (
	"database/sql"
	"slices"
	"time"
)

// skipped 防止再次消费已跳过的槽位。恢复后按真实任务计数，再次完成后归档也保留贡献。
const insightTaskBase = `m.deleted_at IS NULL AND (m.archived_at IS NULL OR m.status='done' OR m.series_id IS NULL OR NOT EXISTS
 (SELECT 1 FROM task_occurrences o WHERE o.record_id=m.record_id AND o.skipped=1))`
const insightPending = `m.archived_at IS NULL AND m.status<>'done'`
const insightDue = insightPending + ` AND m.due_date<>'' AND m.due_date<=?`

type taskTotals struct {
	Pending          int `json:"pending"`
	Overdue          int `json:"overdue"`
	Today            int `json:"today"`
	Week             int `json:"week"`
	All              int `json:"all"`
	Completed        int `json:"completed"`
	UnknownCompleted int `json:"unknownCompleted"`
	UnknownCreated   int `json:"unknownCreated"`
}

type taskCompletionDay struct {
	Date      string `json:"date"`
	Completed int    `json:"completed"`
}

type taskOverview struct {
	taskTotals
	Daily []taskCompletionDay `json:"daily"`
}

// 具体时刻沿用任务列表的截止分钟和回拨语义。无排期或当前时区不存在的时刻不判定准时性。
func taskDeadline(day, clock string, instant time.Time) (late, valid bool) {
	if clock == "" {
		return day < instant.Format(time.DateOnly), ValidDate(day)
	}
	due, err := TimePoint(day, clock, instant.Location())
	return instant.Unix() >= due.Unix()+60, err == nil
}

func insightTaskOverview(tx *sql.Tx, w insightWindow) (any, error) {
	totals, err := readTaskTotals(tx, w)
	if err != nil {
		return nil, err
	}
	out := taskOverview{taskTotals: totals, Daily: []taskCompletionDay{}}
	if out.Completed == 0 {
		return out, nil
	}
	start, end := taskEventRange(w)
	rows, err := tx.Query(taskCompletionTrend, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var timestamp int64
		var count int
		if err = rows.Scan(&timestamp, &count); err != nil {
			return nil, err
		}
		date := habitISO(time.Unix(timestamp, 0).In(w.Now.Location()))
		if n := len(out.Daily); n == 0 || out.Daily[n-1].Date != date {
			out.Daily = append(out.Daily, taskCompletionDay{Date: date})
		}
		out.Daily[len(out.Daily)-1].Completed += count
	}
	return out, rows.Err()
}

func taskEventRange(w insightWindow) (int64, int64) {
	return max(1, w.Start.Unix()), min(w.End.Unix(), w.Now.Unix()+1)
}

func readTaskTotals(tx *sql.Tx, w insightWindow) (taskTotals, error) {
	var out taskTotals
	start, end := taskEventRange(w)
	err := tx.QueryRow(`SELECT
 count(*) FILTER(WHERE `+insightPending+`),
 count(*) FILTER(WHERE status='done' AND completed_at BETWEEN ?1 AND ?3),
 count(*) FILTER(WHERE status='done' AND completed_at BETWEEN ?2 AND ?3),
 count(*) FILTER(WHERE status='done' AND completed_at BETWEEN 1 AND ?3),
 count(*) FILTER(WHERE status='done' AND completed_at>=?4 AND completed_at<?5),
 count(*) FILTER(WHERE status='done' AND coalesce(completed_at,0) NOT BETWEEN 1 AND ?3),
 count(*) FILTER(WHERE coalesce(created_at,0) NOT BETWEEN 1 AND ?3)
 FROM task_meta m WHERE `+insightTaskBase,
		w.Today.Unix(), w.Week.Unix(), w.Now.Unix(), start, end).
		Scan(&out.Pending, &out.Today, &out.Week, &out.All, &out.Completed, &out.UnknownCompleted, &out.UnknownCreated)
	if err != nil {
		return out, err
	}
	// 先按日期和时刻聚合候选集，避免 SQLite 依赖本机时区或把回拨日当成普通日。
	rows, err := tx.Query(`SELECT due_date,due_time,count(*) FROM task_meta m WHERE `+insightTaskBase+` AND `+insightDue+` GROUP BY due_date,due_time`, w.Today.Format(time.DateOnly))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var day, clock string
		var n int
		if err = rows.Scan(&day, &clock, &n); err != nil {
			return out, err
		}
		if late, ok := taskDeadline(day, clock, w.Now); ok && late {
			out.Overdue += n
		}
	}
	return out, rows.Err()
}

type taskTrendDay struct {
	Date      string `json:"date"`
	Created   int    `json:"created"`
	Completed int    `json:"completed"`
}
type taskBin struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}
type taskReport struct {
	taskTotals
	Daily      []taskTrendDay    `json:"daily"`
	Created    int               `json:"created"`
	CohortDone int               `json:"cohortDone"`
	OnTime     int               `json:"onTime"`
	Late       int               `json:"late"`
	Undated    int               `json:"undated"`
	Lists      []taskBin         `json:"lists"`
	Priorities []taskBin         `json:"priorities"`
	Recent     []taskInsightItem `json:"recent"`
	Stale      []taskInsightItem `json:"stale"`
}

func insightTasks(tx *sql.Tx, w insightWindow) (any, error) {
	totals, err := readTaskTotals(tx, w)
	if err != nil {
		return nil, err
	}
	out := taskReport{taskTotals: totals, Lists: []taskBin{}, Priorities: []taskBin{}}
	if err = out.trends(tx, w); err != nil {
		return nil, err
	}
	recent, err := readTaskInsightRows(tx, w, "completed", 0, 0, 8)
	if err != nil {
		return nil, err
	}
	stale, err := readTaskInsightRows(tx, w, "stale", 0, 0, 8)
	if err != nil {
		return nil, err
	}
	out.Recent, out.Stale = recent.Items, stale.Items
	return out, nil
}

// 总览只需有效完成秒数和该秒完成的数量。借助完成时间索引连续读取，再按个人时区归日。
const taskCompletionTrend = `SELECT m.completed_at,count(*) FROM task_meta m WHERE ` + insightTaskBase + `
 AND m.status='done' AND m.completed_at>=?1 AND m.completed_at<?2 GROUP BY m.completed_at ORDER BY m.completed_at`

func (out *taskReport) trends(tx *sql.Tx, w insightWindow) error {
	start, end := taskEventRange(w)
	// 一次只流式取区间内有事件的元数据，不加载正文、子任务、标签和提醒。
	q := `SELECT m.created_at,CASE WHEN m.status='done' THEN m.completed_at END,
 m.list_id,l.name,m.priority,m.due_date,m.due_time
 FROM task_meta m CROSS JOIN task_lists l ON l.id=m.list_id WHERE ` + insightTaskBase + `
 AND ((m.created_at>=?1 AND m.created_at<?2) OR
 (m.status='done' AND m.completed_at>=?1 AND m.completed_at<?2))`
	rows, err := tx.Query(q, start, end)
	if err != nil {
		return err
	}
	defer rows.Close()
	byDay := map[string]int{}
	endDay := naturalDate(w.End.Format(time.DateOnly))
	for d := naturalDate(w.Start.Format(time.DateOnly)); d.Before(endDay); d = d.AddDate(0, 0, 1) {
		date := d.Format(time.DateOnly)
		byDay[date] = len(out.Daily)
		out.Daily = append(out.Daily, taskTrendDay{Date: date})
	}
	lists := map[int64]int{}
	var levels [4]int
	for rows.Next() {
		var created, completed sql.NullInt64
		var listID int64
		var name, day, clock string
		var priority int
		if err = rows.Scan(&created, &completed, &listID, &name, &priority, &day, &clock); err != nil {
			return err
		}
		if created.Int64 >= start && created.Int64 < end {
			out.Created++
			date := time.Unix(created.Int64, 0).In(w.Now.Location()).Format(time.DateOnly)
			out.Daily[byDay[date]].Created++
			if completed.Int64 > 0 && completed.Int64 <= w.Now.Unix() {
				out.CohortDone++
			}
			levels[priority]++
			if _, ok := lists[listID]; !ok {
				lists[listID] = len(out.Lists)
				out.Lists = append(out.Lists, taskBin{ID: listID, Name: name})
			}
			out.Lists[lists[listID]].Count++
		}
		if completed.Int64 >= start && completed.Int64 < end {
			done := time.Unix(completed.Int64, 0).In(w.Now.Location())
			out.Daily[byDay[done.Format(time.DateOnly)]].Completed++
			late, ok := taskDeadline(day, clock, done)
			switch {
			case !ok:
				out.Undated++
			case late:
				out.Late++
			default:
				out.OnTime++
			}
		}
	}
	slices.SortStableFunc(out.Lists, func(a, b taskBin) int { return b.Count - a.Count })
	labels := [...]string{"无优先级", "低优先级", "中优先级", "高优先级"}
	for i := 3; i >= 0; i-- {
		if levels[i] > 0 {
			out.Priorities = append(out.Priorities, taskBin{ID: int64(i), Name: labels[i], Count: levels[i]})
		}
	}
	return rows.Err()
}

type taskInsightItem struct {
	ID            int64  `json:"id"`
	Title         string `json:"title"`
	Archived      bool   `json:"archived"`
	Status        string `json:"status"`
	ListID        int64  `json:"listId"`
	ListName      string `json:"listName"`
	Priority      int    `json:"priority"`
	CreatedDate   string `json:"createdDate"`
	CompletedDate string `json:"completedDate"`
	DueDate       string `json:"dueDate"`
	DueTime       string `json:"dueTime"`
}
type taskInsightPage struct {
	Items []taskInsightItem `json:"items"`
	More  bool              `json:"more"`
}

func insightTaskRows(tx *sql.Tx, w insightWindow, kind string, id int64, offset int) (any, error) {
	return readTaskInsightRows(tx, w, kind, id, offset, 40)
}

func readTaskInsightRows(tx *sql.Tx, w insightWindow, kind string, id int64, offset, limit int) (taskInsightPage, error) {
	page := taskInsightPage{Items: []taskInsightItem{}}
	if offset < 0 || id < 0 || (kind != "list" && kind != "priority" && id != 0) {
		return page, ErrInvalid
	}
	from, until := taskEventRange(w)
	order := "m.created_at DESC,m.record_id DESC"
	var args []any
	var cond string
	switch kind {
	case "pending":
		cond = insightPending
	case "overdue":
		cond = insightDue
		args = []any{w.Today.Format(time.DateOnly)}
		order = "m.due_date,m.due_time,m.record_id"
	case "stale":
		// 创建自然日早于今天前第 29 天，包含今天前第 30 天的全部时刻。
		cutoff := dayStart(naturalDate(w.Today.Format(time.DateOnly)).AddDate(0, 0, -29), w.Now.Location())
		cond = insightPending + " AND m.created_at>0 AND m.created_at<?"
		args = []any{cutoff.Unix()}
		order = "m.created_at,m.record_id"
	case "today", "week", "all", "completed":
		if kind != "completed" {
			from = map[string]int64{"today": w.Today.Unix(), "week": w.Week.Unix(), "all": 1}[kind]
			until = w.Now.Unix() + 1
		}
		cond = "m.status='done' AND m.completed_at>=? AND m.completed_at<?"
		args = []any{from, until}
		order = "m.completed_at DESC,m.record_id DESC"
	case "created", "list", "priority":
		cond = "m.created_at>=? AND m.created_at<?"
		args = []any{from, until}
		if kind == "list" || kind == "priority" {
			if kind == "list" && id == 0 || kind == "priority" && id > 3 {
				return page, ErrInvalid
			}
			cond += map[string]string{"list": " AND m.list_id=?", "priority": " AND m.priority=?"}[kind]
			args = append(args, id)
		}
	default:
		return page, ErrInvalid
	}
	query := `SELECT m.record_id,r.title,m.archived_at IS NOT NULL,m.status,m.list_id,l.name,m.priority,
 m.created_at,m.completed_at,m.due_date,m.due_time FROM task_meta m
 CROSS JOIN records r ON r.id=m.record_id CROSS JOIN task_lists l ON l.id=m.list_id
 WHERE ` + insightTaskBase + " AND " + cond + " ORDER BY " + order
	if kind != "overdue" {
		query += " LIMIT ? OFFSET ?"
		args = append(args, limit+1, offset)
		offset = 0
	}
	rows, err := tx.Query(query, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var item taskInsightItem
		var created, completed sql.NullInt64
		if err = rows.Scan(&item.ID, &item.Title, &item.Archived, &item.Status, &item.ListID, &item.ListName, &item.Priority,
			&created, &completed, &item.DueDate, &item.DueTime); err != nil {
			return page, err
		}
		if kind == "overdue" {
			if late, ok := taskDeadline(item.DueDate, item.DueTime, w.Now); !late || !ok {
				continue
			}
			if offset > 0 {
				offset--
				continue
			}
		}
		if len(page.Items) == limit {
			page.More = true
			break
		}
		if created.Int64 > 0 && created.Int64 <= w.Now.Unix() {
			item.CreatedDate = time.Unix(created.Int64, 0).In(w.Now.Location()).Format(time.DateOnly)
		}
		if item.Status == Done && completed.Int64 > 0 && completed.Int64 <= w.Now.Unix() {
			item.CompletedDate = time.Unix(completed.Int64, 0).In(w.Now.Location()).Format(time.DateOnly)
		}
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
}
