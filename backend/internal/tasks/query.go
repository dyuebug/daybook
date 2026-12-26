package tasks

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// 旧记录入口在分页、聚合前排除不可见任务，不影响其他种类。
const VisibleRecordsSQL = `NOT EXISTS (SELECT 1 FROM task_meta tm WHERE tm.record_id=records.id AND (tm.deleted_at IS NOT NULL OR tm.archived_at IS NOT NULL))`

type Filter struct {
	ListID, SectionID, TagID int64
	ParentID                 *int64 // 0 只取顶层任务
	Priority                 *int
	Status, Search           string
	Scope                    string // 空或 active、archived、trash
	DueFrom, DueUntil        string // 截止日期的左闭右开范围
	Sort                     string // manual、created、updated、due、priority、title
	Desc                     bool
	Limit, Offset            int
}

// 固定由 task_meta 驱动查询，避免默认分页从其他业务共用的 records 全表开始排序。
// 无统计信息的新库可能按状态重复遍历全部已完成项。进度始终按父项索引定位。
const projection = `SELECT r.id,r.title,r.body,r.remind,r.updated,
 m.list_id,coalesce(m.section_id,0),coalesce(m.parent_id,0),m.priority,m.status,
 m.start_date,m.start_time,m.due_date,m.due_time,m.all_day,m.sort_order,m.estimate_minutes,
 coalesce(m.series_id,0),m.created_at,m.completed_at,m.archived_at,m.deleted_at,m.version,
 (SELECT json_group_array(l.tag_id) FROM task_tag_links l WHERE l.record_id=m.record_id),
 (SELECT count(*) FROM task_meta c INDEXED BY task_by_parent WHERE c.parent_id=m.record_id AND c.deleted_at IS NULL AND c.archived_at IS NULL),
 (SELECT count(*) FROM task_meta c INDEXED BY task_by_parent WHERE c.parent_id=m.record_id AND c.deleted_at IS NULL AND c.archived_at IS NULL AND c.status='done')
 FROM task_meta m CROSS JOIN records r ON r.id=m.record_id AND r.kind='task' WHERE `

type scanner interface{ Scan(...any) error }

func scanTask(row scanner) (Task, error) {
	var t Task
	var tags string
	err := row.Scan(&t.ID, &t.Title, &t.Body, &t.Remind, &t.UpdatedAt,
		&t.ListID, &t.SectionID, &t.ParentID, &t.Priority, &t.Status,
		&t.StartDate, &t.StartTime, &t.DueDate, &t.DueTime, &t.AllDay, &t.SortOrder, &t.EstimateMinutes,
		&t.SeriesID, &t.CreatedAt, &t.CompletedAt, &t.ArchivedAt, &t.DeletedAt, &t.Version, &tags, &t.ChildCount, &t.ChildDone)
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
		q += " AND (instr(lower(r.title),lower(?)) OR instr(lower(r.body),lower(?)))"
		args = append(args, term, term)
	}
	field := map[string]string{"": "m.sort_order", "manual": "m.sort_order", "created": "m.created_at", "updated": "r.updated", "priority": "m.priority", "title": "r.title COLLATE NOCASE", "due": "m.due_time"}[f.Sort]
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
	}
	q += field + direction + ",m.record_id" + direction + " LIMIT ? OFFSET ?"
	return projection + q, append(args, f.Limit, f.Offset), nil
}

// List 只有一条 SQL，标签按关联表主键在库内聚合，避免分页被多条关联记录放大。
func List(db *sql.DB, f Filter) ([]Task, error) {
	return list(db, f, false)
}

func list(db *sql.DB, f Filter, probeNext bool) ([]Task, error) {
	q, args, err := f.query()
	if err != nil {
		return nil, err
	}
	if probeNext {
		// 多读一条判断翻页，避免额外的 COUNT 全量查询。
		args[len(args)-2] = f.Limit + 1
	}
	rows, err := db.Query(q, args...)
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
		out = append(out, t)
	}
	return out, rows.Err()
}
