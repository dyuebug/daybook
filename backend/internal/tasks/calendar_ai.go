package tasks

import (
	"context"
	"database/sql"
	"strings"
)

// CalendarTaskDraft 只允许在收集箱新建待办。截止使用个人任务时区，不推断执行块。
type CalendarTaskDraft struct {
	Title           string `json:"title"`
	DueDate         string `json:"dueDate"`
	DueTime         string `json:"dueTime"`
	Priority        int    `json:"priority"`
	EstimateMinutes int    `json:"estimateMinutes"`
}

func (d CalendarTaskDraft) Validate(tx *sql.Tx) error {
	if d.EstimateMinutes > 525600 {
		return ErrInvalid
	}
	t := Task{Title: d.Title, ListID: InboxID, Status: Todo, Priority: d.Priority, EstimateMinutes: d.EstimateMinutes,
		Schedule: Schedule{DueDate: d.DueDate, DueTime: d.DueTime}}
	return validate(tx, &t, 0, 0, true)
}

func CreateCalendarTask(tx *sql.Tx, instance, requestID string, d CalendarTaskDraft) (Task, error) {
	if instance == "" || requestID == "" {
		return Task{}, ErrInvalid
	}
	m := mutation{Instance: instance, RequestID: requestID, edits: edits{
		Title: &d.Title, Priority: &d.Priority, EstimateMinutes: &d.EstimateMinutes, DueDate: &d.DueDate, DueTime: &d.DueTime,
	}}
	if err := m.validate("collection", 0); err != nil {
		return Task{}, err
	}
	out, err := mutateTx(tx, "collection", 0, m, func() error { return d.Validate(tx) })
	return out.task, err
}

// 与待安排面板共享可见性和执行块定义。另排除归档清单和用户在待办 AI 中锁定的任务。
const calendarCandidate = visibleTask + ` AND m.status<>'done' AND b.record_id IS NULL
 AND m.record_id NOT IN (SELECT value FROM json_each(?1) WHERE value IS NOT NULL)
 AND EXISTS(SELECT 1 FROM task_lists l WHERE l.id=m.list_id AND l.archived_at IS NULL)`

// CalendarPlanPreferences 只复用用户已保存的排程约束，未设置时由日历偏好决定。
func CalendarPlanPreferences(tx *sql.Tx) (aiPlanPrefs, bool, error) {
	settings, err := readAISettings(tx)
	return settings.Plan, settings.Revision > 0, err
}

// CalendarCandidates 只在本地按标题过滤实际任务，不读取正文，也不展开虚拟重复实例。
func CalendarCandidates(ctx context.Context, tx *sql.Tx, keyword string) ([]Task, error) {
	keyword = strings.ToLower(strings.TrimSpace(keyword))
	if len(keyword) > 1024 {
		return nil, ErrInvalid
	}
	p, err := readAISettings(tx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, summaryProjection+calendarCandidate+`
 AND (?2='' OR daybook_task_contains(r.title,?2))
 ORDER BY m.due_date='',m.due_date,m.due_time='',m.due_time,m.priority DESC,m.record_id LIMIT 200`, idSet(p.Plan.Locked), keyword)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, t)
	}
	return items, rows.Err()
}

// ScheduleCalendarTask 只允许从无到有。外层在同一事务内校验跨来源冲突。
// 先命中原请求回执再检查未安排状态，保证成功后重试不会被自己的执行块阻挡。
func ScheduleCalendarTask(tx *sql.Tx, instance, requestID string, id, version int64, b TimeBlock) (Task, error) {
	m := mutation{Instance: instance, RequestID: requestID, Version: version, Block: &blockChange{
		Action: "set", TimeBlock: &blockInput{StartAt: &b.StartAt, EndAt: &b.EndAt, Timezone: b.Timezone},
	}}
	if err := m.validate("time-block", id); err != nil {
		return Task{}, err
	}
	out, err := mutateTx(tx, "time-block", id, m, func() error {
		p, err := readAISettings(tx)
		if err != nil {
			return err
		}
		var eligible bool
		err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM task_meta m LEFT JOIN task_time_blocks b ON b.record_id=m.record_id
 WHERE m.record_id=?2 AND `+calendarCandidate+`)`, idSet(p.Plan.Locked), id).Scan(&eligible)
		if err != nil {
			return err
		}
		if !eligible {
			return ErrConflict
		}
		return nil
	})
	return out.task, err
}
