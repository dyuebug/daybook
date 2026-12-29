package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"time"
)

type calendarPage struct {
	Snapshot string            `json:"snapshot"`
	Instance string            `json:"instance"`
	Timezone string            `json:"timezone"`
	Today    string            `json:"today"`
	Now      string            `json:"now"`
	NowUnix  int64             `json:"nowUnix"`
	Items    []taskView        `json:"items"`
	Previews []CalendarPreview `json:"previews"`
	Blocks   []calendarBlock   `json:"blocks"`
}

// CalendarPreview 没有真实 ID，编辑入口只能指向系列当前项。
type CalendarPreview struct {
	taskView
	SourceID int64 `json:"sourceId"`
	Ordinal  int   `json:"ordinal"`
	Preview  bool  `json:"preview"`
}

func calendarGet(db *sql.DB, raw string, now time.Time) (calendarPage, error) {
	return calendarContext(context.Background(), db, raw, now)
}

func calendarContext(ctx context.Context, db *sql.DB, raw string, now time.Time) (calendarPage, error) {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return calendarPage{}, ErrInvalid
	}
	for k, values := range q {
		if len(values) != 1 || values[0] == "" || k != "from" && k != "until" && k != "instance" {
			return calendarPage{}, ErrInvalid
		}
	}
	from, until := q.Get("from"), q.Get("until")
	if _, err = CalendarRange(from, until, time.UTC); err != nil ||
		naturalDate(until).After(naturalDate(from).AddDate(0, 0, 42)) {
		return calendarPage{}, fmt.Errorf("%w：日历范围应为 1 至 42 个自然日", ErrInvalid)
	}
	// 在同一个读快照内取任务与系列，避免并发完成时真实后继与虚拟预览并存。
	return transactionContext(ctx, db, func(tx *sql.Tx) (calendarPage, error) {
		page := calendarPage{Items: []taskView{}}
		var err error
		page.Instance, page.Snapshot, err = workspaceState(tx)
		if err != nil {
			return page, err
		}
		if expected := q.Get("instance"); expected != "" && page.Instance != expected {
			return page, ErrConflict
		}
		loc, err := Location(tx)
		if err != nil {
			return page, err
		}
		now = now.In(loc)
		page.Timezone, page.Today, page.Now, page.NowUnix = loc.String(), now.Format(time.DateOnly), now.Format("15:04"), now.Unix()
		if err = page.readScheduled(ctx, tx, from, until, now); err != nil {
			return page, err
		}
		if err = page.readPreviews(ctx, tx, from, until, now); err != nil {
			return page, err
		}
		window, err := CalendarRange(from, until, loc)
		if err != nil {
			return page, err
		}
		page.Blocks, err = calendarBlocks(ctx, tx, window)
		return page, err
	})
}

// 两个互斥的日期分支分别使用 task_by_due，避免 OR 使整个任务表被扫描。
// 只有一端时按该端自然日，双端按相交日期。跨天拆分由视图处理。
const calendarScheduled = projection + `m.record_id IN (
   SELECT record_id FROM task_meta WHERE archived_at IS NULL AND deleted_at IS NULL
     AND due_date>=?1 AND coalesce(nullif(start_date,''),due_date)<?2
   UNION ALL
   SELECT record_id FROM task_meta WHERE archived_at IS NULL AND deleted_at IS NULL
     AND due_date='' AND start_date>=?1 AND start_date<?2)
 ORDER BY m.record_id`

func (page *calendarPage) readScheduled(ctx context.Context, tx *sql.Tx, from, until string, now time.Time) error {
	rows, err := tx.QueryContext(ctx, calendarScheduled, from, until)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return err
		}
		if !endsAtWindowStart(t.Schedule, from) {
			page.Items = append(page.Items, view(t, now))
		}
	}
	return rows.Err()
}

// 跨天时间段不包含结束时刻。仅在零点截止的单时刻任务仍属于当天。
func endsAtWindowStart(s Schedule, from string) bool {
	return s.StartDate != "" && s.StartDate < from && s.DueDate == from && s.DueTime == "00:00"
}

// 与生成真实后继的 resolveTemplate 保持相同的清单、分组、父项和标签回退规则。
// 去重不能只看当前窗口的任务。真实实例单独缩短跨度后可能在窗口外，
// 但同日截止的跨天预览仍会进入窗口。用系列序号索引一并取得之前的实际日期。
const headFields = `SELECT s.id,s.head_id,s.first_index,s.anchor_day,s.rule,
 o.ordinal,o.planned_day,coalesce(nullif(m.due_date,''),nullif(m.start_date,''),o.planned_day),
 (SELECT json_group_array(coalesce(nullif(h.due_date,''),h.start_date))
   FROM task_occurrences prev JOIN task_meta h ON h.record_id=prev.record_id
   WHERE prev.series_id=s.id AND prev.ordinal<o.ordinal
     AND h.deleted_at IS NULL AND h.archived_at IS NULL
     AND coalesce(nullif(h.due_date,''),h.start_date)>=?1),`
const headTables = ` FROM task_series s
 JOIN task_meta m ON m.record_id=s.head_id AND m.series_id=s.id
 JOIN task_occurrences o ON o.record_id=s.head_id AND o.series_id=s.id `
const headFilter = ` WHERE s.stopped=0 AND m.status<>'done' AND m.deleted_at IS NULL AND m.archived_at IS NULL
   AND o.skipped=0 ORDER BY s.id`
const calendarHeads = headFields + ` json_set(s.template,'$.Body','','$.ListID',coalesce(l.id,1),'$.SectionID',coalesce(g.id,0),
   '$.ParentID',CASE WHEN l.id IS NULL THEN 0 ELSE coalesce(p.record_id,0) END,
   '$.TagIDs',json((SELECT json_group_array(t.id)
     FROM json_each(s.template,'$.TagIDs') v JOIN task_tags t ON t.id=v.value)))` + headTables +
	` LEFT JOIN task_meta p ON p.record_id=json_extract(s.template,'$.ParentID')
   AND p.parent_id IS NULL AND p.deleted_at IS NULL AND p.archived_at IS NULL
 LEFT JOIN task_lists l ON l.id=coalesce(p.list_id,json_extract(s.template,'$.ListID')) AND l.archived_at IS NULL
 LEFT JOIN task_sections g ON g.id=json_extract(s.template,'$.SectionID') AND g.list_id=l.id` + headFilter

type previewQuery struct {
	markers bool
	items   []CalendarPreview
	days    map[string]int
	count   int
}

// 原待办日历和任务规划按开始至截止的跨度查相交预览。
func (page *calendarPage) readPreviews(ctx context.Context, tx *sql.Tx, from, until string, now time.Time) error {
	query := previewQuery{items: []CalendarPreview{}}
	err := query.read(ctx, tx, from, until, now)
	page.Previews = query.items
	return err
}

// CalendarPreviews 在调用方的读快照中按任务时区展开点标记。跨日任务即使
// 截止在窗口首日零点，仍须显示日期标记，不受原日历占用区间的排他端点限制。
func CalendarPreviews(ctx context.Context, tx *sql.Tx, from, until string, now time.Time) ([]CalendarPreview, error) {
	query := previewQuery{markers: true, items: []CalendarPreview{}}
	err := query.read(ctx, tx, from, until, now)
	return query.items, err
}

// CalendarPreviewDays 只累加虚拟实例的日期计数，不读取模板、标题和正文。
func CalendarPreviewDays(ctx context.Context, tx *sql.Tx, from, until string, now time.Time) (map[string]int, error) {
	query := previewQuery{markers: true, days: map[string]int{}}
	err := query.read(ctx, tx, from, until, now)
	return query.days, err
}

func (q *previewQuery) read(ctx context.Context, tx *sql.Tx, from, until string, now time.Time) error {
	if _, err := CalendarRange(from, until, time.UTC); err != nil || naturalDate(until).After(naturalDate(from).AddDate(0, 0, 370)) {
		return ErrInvalid
	}
	start, end := naturalDate(from), naturalDate(until)
	query := calendarHeads
	if q.days != nil {
		query = headFields + " '{}'" + headTables + headFilter
	}
	rows, err := tx.QueryContext(ctx, query, from)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p repeatPlan
		var series int64
		var rawRule, rawTemplate, current, previous string
		if err = rows.Scan(&series, &p.head, &p.first, &p.anchor, &rawRule, &p.index, &p.planned, &current, &previous, &rawTemplate); err != nil {
			return err
		}
		if err = json.Unmarshal([]byte(rawRule), &p.rule); err != nil {
			return err
		}
		if err = json.Unmarshal([]byte(rawTemplate), &p.template); err != nil {
			return err
		}
		var dates []string
		if err = json.Unmarshal([]byte(previous), &dates); err != nil {
			return err
		}
		occupied := map[string]bool{current: true}
		for _, date := range dates {
			occupied[date] = true
		}
		// 完成日未定，假设本次最早在今天按安排完成，后续实例按时完成。
		if p.rule.Mode == "completion" {
			p.planned = max(now.Format(time.DateOnly), current)
		}
		if err = q.previewSeries(ctx, p, series, occupied, start, end, now); err != nil {
			return err
		}
	}
	return rows.Err()
}

// 从第一个合法后继按完整周期跳到可见范围附近，避免远期跳转逐日遍历。
func firstPreview(p repeatPlan, from time.Time) (time.Time, int) {
	r := p.rule
	day := r.nextDate(naturalDate(p.planned), p.anchor)
	ordinal := p.index + 1
	if !day.Before(from) {
		return day, ordinal
	}
	days := int((from.Unix() - day.Unix()) / 86400)
	length, slots := r.Interval, 1
	switch r.Unit {
	case "weekday":
		length, slots = 7, 5
	case "week":
		length, slots = 7*r.Interval, max(1, len(r.Weekdays))
	case "month", "year":
		months := (from.Year()-day.Year())*12 + int(from.Month()-day.Month())
		if r.Unit == "year" {
			length *= 12
		}
		cycles := months / length
		if cycles > 0 {
			r.Interval *= cycles
			day = r.nextDate(day, p.anchor)
		}
		return day, ordinal + cycles
	}
	cycles := days / length
	return day.AddDate(0, 0, cycles*length), ordinal + cycles*slots
}

func (q *previewQuery) previewSeries(ctx context.Context, p repeatPlan, series int64, occupied map[string]bool, from, until, now time.Time) error {
	r := p.rule
	if r.Interval < 1 {
		return ErrInvalid
	}
	t := p.template.task()
	t.SeriesID, t.Repeating, t.Status = series, true, Todo
	// 避免在每一期预览中反复传输长正文。点击预览时读取真实任务。
	t.Body = ""
	if !q.markers && t.StartDate != "" && t.DueDate != "" {
		// 规则以截止日为锚点。截止日在窗口外但开始日在窗口内的预览也要返回。
		span := (naturalDate(t.DueDate).Unix() - naturalDate(t.StartDate).Unix()) / 86400
		until = until.AddDate(0, 0, int(span))
	}
	day, ordinal := firstPreview(p, from)
	first := from.Format(time.DateOnly)
	for day.Before(until) && day.Year() <= 9998 {
		if err := ctx.Err(); err != nil {
			return err
		}
		date := day.Format(time.DateOnly)
		if r.Count > 0 && ordinal-p.first >= r.Count || r.Until != "" && date > r.Until {
			break
		}
		if !day.Before(from) && !occupied[date] {
			// 异常跨度的每日任务可能同时覆盖数十万期，不能让一次浏览耗尽服务内存。
			q.count++
			if q.count > 100000 {
				return fmt.Errorf("%w：重复预览超过 10 万条，请缩短查看范围或调整跨天重复计划", ErrInvalid)
			}
			if q.days != nil {
				q.days[date]++
			} else {
				t.Schedule = repeatSchedule(p.template.Schedule, day, now.Location())
				if q.markers || !endsAtWindowStart(t.Schedule, first) {
					q.items = append(q.items, CalendarPreview{view(t, now), p.head, ordinal, true})
				}
			}
		}
		day = r.nextDate(day, p.anchor)
		ordinal++
	}
	return nil
}
