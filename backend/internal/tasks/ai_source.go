package tasks

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

type aiSource struct {
	Settings              aiSettings
	Now                   time.Time
	Lists                 []TaskList
	Tags                  []Tag
	Tasks                 map[int64]*Task
	Children              []string
	Data, Snapshot, Facts string
}

func (s *aiSource) catalog(tx *sql.Tx) error {
	var lists, tags string
	err := tx.QueryRow(`SELECT
 (SELECT json_group_array(json_object('id',id,'name',name)) FROM (SELECT id,name FROM task_lists WHERE archived_at IS NULL ORDER BY id)),
 (SELECT json_group_array(json_object('id',id,'name',name)) FROM (SELECT id,name FROM task_tags ORDER BY id))`).Scan(&lists, &tags)
	if err != nil {
		return err
	}
	if json.Unmarshal([]byte(lists), &s.Lists) != nil || json.Unmarshal([]byte(tags), &s.Tags) != nil {
		return ErrInvalid
	}
	return nil
}

func (s *aiSource) readSelected(tx *sql.Tx, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(projection+`m.record_id IN (SELECT value FROM json_each(?)) AND `+insightPending+`
	AND m.deleted_at IS NULL AND m.parent_id IS NULL
	AND EXISTS(SELECT 1 FROM task_lists WHERE id=m.list_id AND archived_at IS NULL)`, idSet(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return err
		}
		s.Tasks[t.ID] = &t
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(s.Tasks) != len(ids) {
		return fmt.Errorf("%w：请选择有效且未重复的未完成主任务", ErrInvalid)
	}
	return nil
}

func (q aiRequest) source(tx *sql.Tx) (*aiSource, error) {
	if err := checkInstance(tx, q.Instance); err != nil {
		return nil, err
	}
	loc, err := Location(tx)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(loc)
	if q.Stamp <= 0 || q.Stamp > now.Unix()+5 || now.Unix()-q.Stamp > 86400 {
		return nil, ErrConflict
	}
	settings, err := readAISettings(tx)
	if err != nil {
		return nil, err
	}
	s := &aiSource{Settings: settings, Now: now, Tasks: map[int64]*Task{}}
	data := map[string]any{"today": habitISO(now), "timezone": loc.String()}
	if len(q.Text) > 12000 || len(q.IDs) > 30 {
		return nil, fmt.Errorf("%w：最多选择 30 项，文字上限 12000 字节", ErrInvalid)
	}
	switch q.Op {
	case "parse":
		if strings.TrimSpace(q.Text) == "" || len(q.IDs) != 0 {
			return nil, fmt.Errorf("%w：请填写任务内容", ErrInvalid)
		}
	case "review":
		if len(q.IDs) != 0 || q.Text != "" {
			return nil, ErrInvalid
		}
		review, err := aiReview(tx, time.Unix(q.Stamp, 0).In(loc), q.Mode)
		if err != nil {
			return nil, err
		}
		// 复盘页面保留完整本地统计，外部模型仅接收任务和专注数据。
		s.Facts, data["facts"] = review.local, review.external
	case "split", "describe", "estimate":
		if len(q.IDs) != 1 {
			return nil, ErrInvalid
		}
	case "classify", "plan":
		if q.Op == "plan" && !slices.Contains([]string{"today", "tomorrow", "week", "overdue", "unscheduled", "replan"}, q.Mode) {
			return nil, fmt.Errorf("%w：请检查排期范围", ErrInvalid)
		}
		if len(q.IDs) == 0 {
			return nil, fmt.Errorf("%w：请先勾选任务", ErrInvalid)
		}
	default:
		return nil, ErrInvalid
	}
	if q.Op == "parse" || q.Op == "classify" {
		if err = s.catalog(tx); err != nil {
			return nil, err
		}
		lists, tags := map[int64]string{}, map[int64]string{}
		for _, l := range s.Lists {
			lists[l.ID] = l.Name
		}
		for _, t := range s.Tags {
			tags[t.ID] = t.Name
		}
		data["lists"], data["tags"] = lists, tags
	}
	if q.Text != "" {
		data["input"] = q.Text
	}
	if q.Op == "plan" {
		data["horizon"] = q.Mode
	}
	versions := []int64{}
	var children string
	if q.Op == "classify" {
		// 只将活动子项编号和版本纳入本地快照，不发送子项内容。
		err = tx.QueryRow(`SELECT json_group_array(json_array(record_id,version)) FROM
		 (SELECT record_id,version FROM task_meta WHERE parent_id IN (SELECT value FROM json_each(?))
		 AND deleted_at IS NULL AND archived_at IS NULL ORDER BY record_id)`, idSet(q.IDs)).Scan(&children)
		if err != nil {
			return nil, err
		}
	}
	tasks := []map[string]any{}
	if err = s.readSelected(tx, q.IDs); err != nil {
		return nil, err
	}
	for _, id := range q.IDs {
		t := s.Tasks[id]
		versions = append(versions, t.Version)
		d := map[string]any{"id": id, "title": t.Title, "dueDate": t.DueDate, "dueTime": t.DueTime, "priority": t.Priority, "estimateMinutes": t.EstimateMinutes}
		if q.Op == "classify" {
			d["listId"], d["tagIds"] = t.ListID, t.TagIDs
		}
		if q.Op == "plan" {
			d["schedule"], d["repeating"] = t.Schedule, t.Repeating
		}
		if q.Description {
			d["body"] = t.Body
		}
		if q.Op == "split" {
			var raw string
			if err = tx.QueryRow(`SELECT json_group_array(title) FROM (SELECT r.title FROM task_meta m JOIN records r ON r.id=m.record_id WHERE m.parent_id=? AND m.deleted_at IS NULL AND m.archived_at IS NULL ORDER BY m.record_id)`, id).Scan(&raw); err != nil {
				return nil, err
			}
			if json.Unmarshal([]byte(raw), &s.Children) != nil {
				return nil, ErrInvalid
			}
			d["existing"] = s.Children
		}
		tasks = append(tasks, d)
	}
	if len(tasks) > 0 {
		data["tasks"] = tasks
	}
	b, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if len(b) > 48000 && q.Action != "local" && q.Action != "apply" {
		return nil, fmt.Errorf("%w：发送内容过长，请减少勾选项或关闭描述", ErrInvalid)
	}
	s.Data = string(b)
	s.Snapshot = aiDigest(q.Instance, q.Op, q.Mode, s.Data, versions, children, settings.Revision)
	return s, nil
}

func (s *aiSource) localItems(q aiRequest) ([]aiItem, error) {
	var items []aiItem
	switch q.Op {
	case "parse":
		if q.Mode == "plain" {
			title := []rune(strings.Join(strings.Fields(q.Text), " "))
			x := aiItem{Title: string(title[:min(120, len(title))]), ListID: InboxID}
			if x.Title != q.Text {
				x.Body = q.Text
			}
			items = []aiItem{x}
		} else {
			items = aiLocal(q.Text, s.Now, s.Lists, s.Tags)
		}
	case "plan":
		for _, id := range q.IDs {
			items = append(items, aiItem{ID: id})
		}
		slices.SortStableFunc(items, func(a, b aiItem) int {
			x, y := s.Tasks[a.ID], s.Tasks[b.ID]
			if x.Priority != y.Priority {
				return y.Priority - x.Priority
			}
			return strings.Compare(aiDue(x), aiDue(y))
		})
	case "review":
		items = []aiItem{}
	default:
		return nil, ErrInvalid
	}
	return items, nil
}

// 本地预览只读取一次。模型返回后才需要重新核对发送前的快照。
func (q aiRequest) preview(db *sql.DB, sent *aiSource, items []aiItem) (any, error) {
	return transaction(db, func(tx *sql.Tx) (any, error) {
		s, err := q.source(tx)
		if err != nil {
			return nil, err
		}
		if q.Action == "local" {
			items, err = s.localItems(q)
			if err != nil {
				return nil, err
			}
		} else if sent == nil || sent.Snapshot != s.Snapshot {
			return nil, ErrConflict
		}
		if len(items) > 30 {
			return nil, fmt.Errorf("%w：请分批处理，每批最多 30 条", ErrInvalid)
		}
		if q.Op == "plan" || q.Op == "classify" || q.Op == "describe" || q.Op == "estimate" {
			if len(items) != len(q.IDs) {
				return nil, fmt.Errorf("%w：模型没有逐项返回结果", ErrInvalid)
			}
		}
		items, err = s.check(q, items, false)
		if err != nil {
			return nil, err
		}
		if q.Op == "plan" {
			if err = aiPlan(tx, s.Now, q.Mode, s.Settings.Plan, items, false); err != nil {
				return nil, err
			}
		}
		return map[string]any{"items": items, "snapshot": s.Snapshot, "stamp": q.Stamp, "facts": s.Facts}, nil
	})
}
func aiDue(t *Task) string {
	if t.DueDate == "" {
		return "9999"
	}
	if t.DueTime == "" {
		return t.DueDate + "23:59"
	}
	return t.DueDate + t.DueTime
}
