package tasks

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strconv"
	"time"
)

// TimeBlock 仅描述真实任务的计划执行时段。Unix 秒区间 [startAt,endAt)
// 不参与任务开始、截止、估时、重复模板、提醒或实际专注时长的计算。
type TimeBlock struct {
	StartAt  int64  `json:"startAt"`
	EndAt    int64  `json:"endAt"`
	Timezone string `json:"timezone"`
}

// 0 是合法的 Unix 秒，不能与缺失端点混淆。
type blockInput struct {
	StartAt  *int64 `json:"startAt"`
	EndAt    *int64 `json:"endAt"`
	Timezone string `json:"timezone"`
}

type Segment struct {
	BlockID int64 `json:"blockId"`
	TimeBlock
}

// IsPrimaryBlock 供日历保留历史首段键。
func (t Task) IsPrimaryBlock() bool { return t.primaryBlockID == t.BlockID }

type blockChange struct {
	BlockID   *int64      `json:"blockId,omitempty"`
	Action    string      `json:"action"`
	TimeBlock *blockInput `json:"timeBlock,omitempty"`
}

func (b blockChange) validate() error {
	v := b.TimeBlock
	if b.BlockID != nil && (*b.BlockID <= 0 || b.Action == "add") {
		return ErrInvalid
	}
	if b.Action == "clear" && v == nil {
		return nil
	}
	if (b.Action != "set" && b.Action != "add") || v == nil || v.StartAt == nil || v.EndAt == nil ||
		*v.StartAt >= *v.EndAt || *v.StartAt%60 != 0 || *v.EndAt%60 != 0 {
		return fmt.Errorf("%w：请提供有效的整分钟执行区间", ErrInvalid)
	}
	if len(v.Timezone) > 128 || v.Timezone == "Local" {
		return fmt.Errorf("%w：请指定明确的执行时区", ErrInvalid)
	}
	loc, err := taskZone(v.Timezone)
	if err != nil {
		return err
	}
	first := time.Date(1900, 1, 1, 0, 0, 0, 0, loc).Unix()
	last := time.Date(9999, 1, 1, 0, 0, 0, 0, loc).Unix()
	if *v.StartAt < first || *v.EndAt > last {
		return fmt.Errorf("%w：执行时间超出支持范围", ErrInvalid)
	}
	return nil
}

func (b blockChange) apply(tx *sql.Tx, t Task) (Task, error) {
	if err := b.validate(); err != nil {
		return Task{}, err
	}
	if t.Status == Done {
		return Task{}, fmt.Errorf("%w：已完成任务的执行计划只读", ErrConflict)
	}
	// 仅推进任务版本，不经过旧起止更新触发器。取消排程后旧请求仍会因版本不符而被拒绝。
	err := checkChange(tx.Exec(`UPDATE task_meta SET version=version+1
 WHERE record_id=? AND version=? AND deleted_at IS NULL AND archived_at IS NULL AND status<>'done'`, t.ID, t.Version))
	if err != nil {
		return Task{}, err
	}
	if err = b.writeSegment(tx, t); err != nil {
		return Task{}, err
	}
	if _, err = tx.Exec("UPDATE task_activity SET action='block' WHERE record_id=? AND version=?", t.ID, t.Version+1); err != nil {
		return Task{}, err
	}
	if err = checkChange(tx.Exec("UPDATE records SET updated=unixepoch() WHERE id=? AND kind='task'", t.ID)); err != nil {
		return Task{}, err
	}
	return Get(tx, t.ID)
}

// 原表保存首段。单删首段时在一个事务内提升下一段，不更改其 ID。
func (b blockChange) writeSegment(tx *sql.Tx, t Task) error {
	id := t.BlockID
	if b.BlockID != nil {
		id = *b.BlockID
	} else if b.Action != "add" && len(t.TimeBlocks) > 1 {
		return fmt.Errorf("%w：请指定要更改的执行分段", ErrConflict)
	}
	if b.Action == "clear" {
		if id == t.BlockID && len(t.TimeBlocks) == 1 {
			return checkChange(tx.Exec("DELETE FROM task_time_blocks WHERE record_id=?", t.ID))
		}
		if err := checkChange(tx.Exec("DELETE FROM task_segments WHERE record_id=? AND block_id=?", t.ID, id)); err != nil {
			return err
		}
		if id != t.BlockID {
			return nil
		}
		return checkChange(tx.Exec(`UPDATE task_time_blocks SET (start_at,end_at,tzid,updated_at)=
  (SELECT start_at,end_at,tzid,updated_at FROM task_segments WHERE record_id=? ORDER BY block_id LIMIT 1) WHERE record_id=?`, t.ID, t.ID))
	}
	v := b.TimeBlock
	if b.Action == "add" && t.BlockID != 0 {
		return checkChange(tx.Exec("INSERT INTO task_segments(record_id,start_at,end_at,tzid,updated_at) VALUES(?,?,?,?,unixepoch())", t.ID, *v.StartAt, *v.EndAt, v.Timezone))
	}
	if id == 0 {
		return checkChange(tx.Exec("INSERT INTO task_time_blocks(record_id,start_at,end_at,tzid,updated_at) VALUES(?,?,?,?,unixepoch())", t.ID, *v.StartAt, *v.EndAt, v.Timezone))
	}
	if id == t.BlockID {
		return checkChange(tx.Exec("UPDATE task_time_blocks SET start_at=?,end_at=?,tzid=?,updated_at=unixepoch() WHERE record_id=?", *v.StartAt, *v.EndAt, v.Timezone, t.ID))
	}
	return checkChange(tx.Exec("UPDATE task_segments SET start_at=?,end_at=?,tzid=?,updated_at=unixepoch() WHERE record_id=? AND block_id=?", *v.StartAt, *v.EndAt, v.Timezone, t.ID, id))
}

const blockOverlap = ` FROM task_segments WHERE start_at<?2 AND end_at>?1 AND ?1<?2`
const visibleTask = `m.deleted_at IS NULL AND m.archived_at IS NULL`

// TimeBlocks 按实际相交的执行区间查找，不以任务截止窗口限制候选。正文仅在详情中读取。
func TimeBlocks(ctx context.Context, tx *sql.Tx, start, end int64) ([]Task, error) {
	const query = `SELECT r.id,r.title,'',` + taskFields + `'[]',b.block_id,
 (SELECT min(block_id) FROM task_segments WHERE record_id=m.record_id)
 FROM task_segments b JOIN task_meta m ON m.record_id=b.record_id JOIN records r ON r.id=m.record_id AND r.kind='task'
 WHERE b.start_at<?2 AND b.end_at>?1 AND ?1<?2 AND ` + visibleTask + `
 ORDER BY b.start_at,m.record_id,b.block_id LIMIT 10001`
	return blockRows(ctx, tx, start, end, query, func(rows *sql.Rows) (Task, error) { return scanTask(rows) })
}

// TimeBlockSpans 为年密度提供同一快照下的轻量投影，不读取标题、正文或提醒。
func TimeBlockSpans(ctx context.Context, tx *sql.Tx, start, end int64) ([]TimeBlock, error) {
	const query = `SELECT start_at,end_at,tzid` + blockOverlap + ` AND EXISTS(
 SELECT 1 FROM task_meta m WHERE m.record_id=task_segments.record_id AND ` + visibleTask + `) LIMIT 10001`
	return blockRows(ctx, tx, start, end, query, func(rows *sql.Rows) (TimeBlock, error) {
		var block TimeBlock
		err := rows.Scan(&block.StartAt, &block.EndAt, &block.Timezone)
		return block, err
	})
}

func blockRows[T any](ctx context.Context, tx *sql.Tx, start, end int64, query string, scan func(*sql.Rows) (T, error)) ([]T, error) {
	rows, err := tx.QueryContext(ctx, query, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		if len(out) == 10000 {
			return nil, fmt.Errorf("%w：执行安排超过 10000 条，请缩小范围", ErrInvalid)
		}
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

type calendarBlock struct {
	Task
	PrimaryBlock bool   `json:"primaryBlock"`
	BlockStart   string `json:"blockStart"`
	BlockEnd     string `json:"blockEnd"`
}

func calendarBlocks(ctx context.Context, tx *sql.Tx, window DateRange) ([]calendarBlock, error) {
	items, err := TimeBlocks(ctx, tx, window.Start.Unix(), window.End.Unix())
	if err != nil {
		return nil, err
	}
	stamp := func(n int64) string {
		return time.Unix(n, 0).In(window.Start.Location()).Format(time.RFC3339)
	}
	out := make([]calendarBlock, 0, len(items))
	for _, t := range items {
		out = append(out, calendarBlock{t, t.IsPrimaryBlock(), stamp(t.TimeBlock.StartAt), stamp(t.TimeBlock.EndAt)})
	}
	return out, nil
}

func parseUnscheduled(raw string) (Filter, string, error) {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return Filter{}, "", ErrInvalid
	}
	criteria := make(map[string]string)
	for k, values := range q {
		if len(values) != 1 || values[0] == "" {
			return Filter{}, "", ErrInvalid
		}
		switch k {
		case "instance", "cursor", "limit":
		case "listId", "priority", "q":
			criteria[k] = values[0]
		default:
			return Filter{}, "", ErrInvalid
		}
	}
	f, err := parseCriteria(criteria)
	if err != nil {
		return Filter{}, "", err
	}
	f.unscheduled, f.ExcludeDone, f.Limit = true, true, 50
	if cursor := q.Get("cursor"); cursor != "" {
		f.beforeID, err = strconv.ParseInt(cursor, 10, 64)
		if err != nil || f.beforeID <= 0 || strconv.FormatInt(f.beforeID, 10) != cursor {
			return Filter{}, "", ErrInvalid
		}
	}
	if limit := q.Get("limit"); limit != "" {
		f.Limit, err = strconv.Atoi(limit)
		if err != nil || f.Limit < 1 || f.Limit > 100 {
			return Filter{}, "", ErrInvalid
		}
	}
	return f, q.Get("instance"), nil
}

func unscheduled(ctx context.Context, db *sql.DB, raw string) (any, error) {
	f, expected, err := parseUnscheduled(raw)
	if err != nil {
		return nil, err
	}
	return transactionContext(ctx, db, func(tx *sql.Tx) (any, error) {
		instance, err := instanceID(tx)
		if err != nil {
			return nil, err
		}
		if expected != "" && expected != instance {
			return nil, ErrConflict
		}
		loc, err := Location(tx)
		if err != nil {
			return nil, err
		}
		lists, err := Lists(tx)
		if err != nil {
			return nil, err
		}
		items, err := list(ctx, tx, f, true)
		if err != nil {
			return nil, err
		}
		cursor := ""
		if len(items) > f.Limit {
			items = items[:f.Limit]
			cursor = strconv.FormatInt(items[len(items)-1].ID, 10)
		}
		return map[string]any{"instance": instance, "items": items, "lists": lists, "nextCursor": cursor, "timezone": loc.String()}, nil
	})
}
