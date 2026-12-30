package tasks

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// 旧记录入口在分页、聚合前排除不可见任务，不影响其他种类。
const VisibleRecordsSQL = `NOT EXISTS (SELECT 1 FROM task_meta tm WHERE tm.record_id=records.id AND (tm.deleted_at IS NOT NULL OR tm.archived_at IS NOT NULL))`

type Filter struct {
	ListID, SectionID, TagID int64
	ParentID                 *int64 // 0 只取顶层任务
	Priority                 *int
	Status, Search           string
	syncToken                string // 工作区选择性校验，同一库内有效
	Scope                    string // 空或 active、archived、trash
	DueFrom, DueUntil        string // 截止日期的左闭右开范围
	StartFrom, StartUntil    string
	Dated, Children, Overdue *bool
	ExcludeDone              bool
	unscheduled              bool
	beforeID                 int64
	now                      time.Time // 一次请求内使用同一时钟和个人时区。
	Sort                     string    // manual、created、updated、due、priority、title
	Desc                     bool
	Limit, Offset            int
}

// 固定由 task_meta 驱动查询，避免默认分页从其他业务共用的 records 全表开始排序。
// 无统计信息的新库可能按状态重复遍历全部已完成项。进度始终按父项索引定位。
const projection = `SELECT r.id,r.title,r.body,` + taskColumns
const summaryProjection = `SELECT r.id,r.title,'',` + taskColumns
const taskColumns = taskFields + `
 CASE WHEN b.record_id IS NULL THEN '[]' ELSE
 (SELECT json_group_array(json_object('blockId',block_id,'startAt',start_at,'endAt',end_at,'timezone',tzid))
 FROM (SELECT block_id,start_at,end_at,tzid FROM task_segments WHERE record_id=m.record_id ORDER BY block_id)) END,0,0` + taskJoin + `
 LEFT JOIN task_time_blocks b ON b.record_id=m.record_id WHERE `
const taskFields = `r.remind,r.updated,
 m.list_id,coalesce(m.section_id,0),coalesce(m.parent_id,0),m.priority,m.status,
 m.start_date,m.start_time,m.due_date,m.due_time,m.all_day,m.sort_order,m.estimate_minutes,
 coalesce(m.series_id,0),m.created_at,m.completed_at,m.archived_at,m.deleted_at,m.version,
 (SELECT json_group_array(l.tag_id) FROM task_tag_links l WHERE l.record_id=m.record_id),
 (SELECT count(*) FROM task_meta c INDEXED BY task_by_parent WHERE c.parent_id=m.record_id AND c.deleted_at IS NULL AND c.archived_at IS NULL),
 (SELECT count(*) FROM task_meta c INDEXED BY task_by_parent WHERE c.parent_id=m.record_id AND c.deleted_at IS NULL AND c.archived_at IS NULL AND c.status='done'),
 m.status<>'done' AND EXISTS(SELECT 1 FROM task_series s WHERE s.id=m.series_id AND s.head_id=m.record_id AND s.stopped=0),
 (SELECT count(*) FROM task_alerts a WHERE a.record_id=m.record_id AND a.enabled=1 AND a.state<>'cancelled' AND a.dismissed=0),
 coalesce(b.start_at,0),coalesce(b.end_at,0),coalesce(b.tzid,''),`
const taskJoin = ` FROM task_meta m CROSS JOIN records r ON r.id=m.record_id AND r.kind='task'`

type scanner interface{ Scan(...any) error }

func scanTask(row scanner) (Task, error) {
	var t Task
	var block TimeBlock
	var tags, segments string
	err := row.Scan(&t.ID, &t.Title, &t.Body, &t.Remind, &t.UpdatedAt,
		&t.ListID, &t.SectionID, &t.ParentID, &t.Priority, &t.Status,
		&t.StartDate, &t.StartTime, &t.DueDate, &t.DueTime, &t.AllDay, &t.SortOrder, &t.EstimateMinutes,
		&t.SeriesID, &t.CreatedAt, &t.CompletedAt, &t.ArchivedAt, &t.DeletedAt, &t.Version, &tags, &t.ChildCount, &t.ChildDone,
		&t.Repeating, &t.AlertCount, &block.StartAt, &block.EndAt, &block.Timezone, &segments, &t.BlockID, &t.primaryBlockID)
	if block.Timezone != "" {
		t.TimeBlock = &block
		if err == nil && segments != "[]" {
			err = json.Unmarshal([]byte(segments), &t.TimeBlocks)
			if err == nil && len(t.TimeBlocks) > 0 {
				t.BlockID = t.TimeBlocks[0].BlockID
			}
		}
	}
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err == nil {
		err = json.Unmarshal([]byte(tags), &t.TagIDs)
	}
	return t, err
}

type reader interface{ QueryRow(string, ...any) *sql.Row }

// Get 默认只读当前可见任务，已删除和已归档任务由对应列表访问。
func Get(db reader, id int64) (Task, error) {
	if id <= 0 {
		return Task{}, ErrInvalid
	}
	return scanTask(db.QueryRow(projection+`m.record_id=? AND m.deleted_at IS NULL AND m.archived_at IS NULL`, id))
}

func (f Filter) query() (string, []any, error) {
	if f.Limit == 0 {
		f.Limit = 50
	}
	if f.Limit < 1 || f.Limit > 200 || f.Offset < 0 || f.ListID < 0 || f.SectionID < 0 || f.TagID < 0 ||
		f.ParentID != nil && *f.ParentID < 0 || f.Priority != nil && (*f.Priority < 0 || *f.Priority > 3) ||
		f.Status != "" && !validStatus(f.Status) || len(f.Search) > 1024 ||
		f.StartFrom != "" && !ValidDate(f.StartFrom) || f.StartUntil != "" && (!validUntil(f.StartUntil) || f.StartUntil <= f.StartFrom) ||
		f.DueFrom != "" && !ValidDate(f.DueFrom) || f.DueUntil != "" && (!validUntil(f.DueUntil) || f.DueUntil <= f.DueFrom) {
		return "", nil, ErrInvalid
	}
	var q string
	switch f.Scope {
	case "", "active":
		q = "m.deleted_at IS NULL AND m.archived_at IS NULL"
	case "archived":
		q = "m.deleted_at IS NULL AND m.archived_at IS NOT NULL"
	case "trash":
		q = "m.deleted_at IS NOT NULL"
	default:
		return "", nil, ErrInvalid
	}
	var args []any
	add := func(cond string, v any) { q += " AND " + cond; args = append(args, v) }
	if f.ListID != 0 {
		add("m.list_id=?", f.ListID)
	}
	if f.SectionID != 0 {
		add("m.section_id=?", f.SectionID)
	}
	if f.ParentID != nil {
		if *f.ParentID == 0 {
			q += " AND m.parent_id IS NULL"
		} else {
			add("m.parent_id=?", *f.ParentID)
		}
	}
	if f.TagID != 0 {
		add("m.record_id IN (SELECT record_id FROM task_tag_links WHERE tag_id=?)", f.TagID)
	}
	if f.Status != "" {
		add("m.status=?", f.Status)
	}
	if f.ExcludeDone {
		q += " AND m.status<>'done'"
	}
	if f.Overdue != nil && *f.Overdue {
		q += " AND m.status<>'done' AND m.due_date<>'' AND m.deleted_at IS NULL AND m.archived_at IS NULL"
	}
	if f.Dated != nil {
		add("(m.start_date<>'' OR m.due_date<>'')=?", *f.Dated)
	}
	if f.Children != nil {
		add("EXISTS(SELECT 1 FROM task_meta c INDEXED BY task_by_parent WHERE c.parent_id=m.record_id AND c.deleted_at IS NULL AND c.archived_at IS NULL)=?", *f.Children)
	}
	if f.StartFrom != "" {
		add("m.start_date>=?", f.StartFrom)
	}
	if f.StartUntil != "" {
		add("m.start_date<>'' AND m.start_date<?", f.StartUntil)
	}
	if f.Priority != nil {
		add("m.priority=?", *f.Priority)
	}
	if f.DueFrom != "" {
		add("m.due_date>=?", f.DueFrom)
	}
	if f.DueUntil != "" {
		add("m.due_date<>'' AND m.due_date<?", f.DueUntil)
	}
	if term := strings.TrimSpace(f.Search); term != "" {
		// 先按名称找到相关清单和标签。IN 子查询与外层无关联，不因一项多个标签而重复任务。
		term = strings.ToLower(term)
		q += ` AND (daybook_task_contains(r.title,?) OR daybook_task_contains(r.body,?)
			OR m.list_id IN (SELECT id FROM task_lists WHERE daybook_task_contains(name,?))
			OR m.record_id IN (SELECT record_id FROM task_tag_links WHERE tag_id IN
				(SELECT id FROM task_tags WHERE daybook_task_contains(name,?))))`
		args = append(args, term, term, term, term)
	}
	if f.unscheduled {
		if f.beforeID > 0 {
			add("m.record_id<?", f.beforeID)
		}
		return summaryProjection + q + " AND b.record_id IS NULL ORDER BY m.record_id DESC LIMIT ? OFFSET ?", append(args, f.Limit, 0), nil
	}
	field := map[string]string{"": "m.sort_order", "manual": "m.sort_order", "created": "m.created_at", "updated": "r.updated", "priority": "m.priority", "title": "r.title COLLATE daybook_task_title", "due": "m.due_time"}[f.Sort]
	if field == "" {
		return "", nil, ErrInvalid
	}
	direction := " ASC"
	if f.Desc {
		direction = " DESC"
	}
	q += " ORDER BY "
	if f.Sort == "due" {
		q += "m.due_date='',m.due_date" + direction + ",m.due_time='',"
	} else if f.Sort == "created" {
		q += "m.created_at IS NULL,"
	}
	q += field + direction + ",m.record_id" + direction
	if f.Overdue != nil {
		// 个人时区含回拨与跳时，SQLite 本机时间不可靠。按排序流式过滤后再计页。
		return projection + q, args, nil
	}
	return projection + q + " LIMIT ? OFFSET ?", append(args, f.Limit, f.Offset), nil
}

// List 只有一条 SQL，标签按关联表主键在库内聚合，避免分页被多条关联记录放大。
func List(db *sql.DB, f Filter) ([]Task, error) {
	return list(context.Background(), db, f, false)
}

func list(ctx context.Context, db interface {
	reader
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, f Filter, probeNext bool) ([]Task, error) {
	if f.Limit == 0 {
		f.Limit = 50
	}
	q, args, err := f.query()
	if err != nil {
		return nil, err
	}
	if probeNext {
		// 多读一条判断翻页，避免额外的 COUNT 全量查询。
		f.Limit++
		if f.Overdue == nil {
			args[len(args)-2] = f.Limit
		}
	}
	if f.Overdue != nil && f.now.IsZero() {
		loc, err := Location(db)
		if err != nil {
			return nil, err
		}
		f.now = time.Now().In(loc)
	}
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		if f.Overdue != nil {
			if view(t, f.now).Overdue != *f.Overdue {
				continue
			}
			if f.Offset > 0 {
				f.Offset--
				continue
			}
		}
		out = append(out, t)
		if len(out) == f.Limit {
			break
		}
	}
	return out, rows.Err()
}
