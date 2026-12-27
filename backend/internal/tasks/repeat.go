package tasks

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// 未来模板独立于当前实例，单次改名、改期或调优先级不改变下一次。
type repeatTemplate struct {
	Title, Body                 string
	ListID, SectionID, ParentID int64
	Priority, EstimateMinutes   int
	TagIDs                      []int64
	Remind                      bool
	Schedule
}

func templateOf(t Task) repeatTemplate {
	return repeatTemplate{t.Title, t.Body, t.ListID, t.SectionID, t.ParentID, t.Priority, t.EstimateMinutes, t.TagIDs, t.Remind, t.Schedule}
}

func (p repeatTemplate) task() Task {
	return Task{Title: p.Title, Body: p.Body, ListID: p.ListID, SectionID: p.SectionID, ParentID: p.ParentID,
		Priority: p.Priority, EstimateMinutes: p.EstimateMinutes, TagIDs: p.TagIDs, Remind: p.Remind, Schedule: p.Schedule}
}

func setRepeat(tx *sql.Tx, t Task, rule repeatRule, index int) error {
	day, _ := t.Legacy()
	if err := rule.validate(day); err != nil {
		return err
	}
	raw, err := json.Marshal(rule)
	if err != nil {
		return err
	}
	template, err := json.Marshal(templateOf(t))
	if err != nil {
		return err
	}
	anchor := naturalDate(day).Day()
	if t.SeriesID == 0 {
		err = tx.QueryRow(`INSERT INTO task_series(head_id,rule,template,anchor_day,first_index)
    VALUES(?,?,?,?,1) RETURNING id`, t.ID, string(raw), string(template), anchor).Scan(&t.SeriesID)
		if err != nil {
			return err
		}
		if err = checkChange(tx.Exec("UPDATE task_meta SET series_id=? WHERE record_id=?", t.SeriesID, t.ID)); err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO task_occurrences(record_id,series_id,ordinal,planned_day,rule)
     VALUES(?,?,1,?,?)`, t.ID, t.SeriesID, day, string(raw))
		return err
	}
	if err = checkChange(tx.Exec(`UPDATE task_series SET rule=?,template=?,anchor_day=?,first_index=?,stopped=0
      WHERE id=? AND head_id=?`, string(raw), string(template), anchor, index, t.SeriesID, t.ID)); err != nil {
		return err
	}
	return checkChange(tx.Exec("UPDATE task_occurrences SET planned_day=?,rule=? WHERE record_id=?", day, string(raw), t.ID))
}

type repeatPlan struct {
	template             repeatTemplate
	rule                 repeatRule
	index, first, anchor int
	planned              string
	stopped              bool
	head                 int64
	skipped              bool
}

func planFor(tx *sql.Tx, t Task) (repeatPlan, error) {
	var p repeatPlan
	var template, rule string
	err := tx.QueryRow(`SELECT s.template,s.rule,o.ordinal,s.first_index,s.anchor_day,o.planned_day,s.stopped,coalesce(s.head_id,0),o.skipped
    FROM task_series s JOIN task_occurrences o ON o.series_id=s.id WHERE s.id=? AND o.record_id=?`, t.SeriesID, t.ID).
		Scan(&template, &rule, &p.index, &p.first, &p.anchor, &p.planned, &p.stopped, &p.head, &p.skipped)
	if err == sql.ErrNoRows {
		return p, ErrConflict
	}
	if err == nil {
		err = json.Unmarshal([]byte(rule), &p.rule)
	}
	if err == nil {
		err = json.Unmarshal([]byte(template), &p.template)
	}
	return p, err
}

func updateTemplate(tx *sql.Tx, t Task, fields edits) error {
	p, err := planFor(tx, t)
	if err != nil {
		return err
	}
	if p.stopped || p.head != t.ID || p.skipped {
		return fmt.Errorf("%w：请编辑当前重复实例", ErrConflict)
	}
	// 仅将此次提交的字段应用到模板，不能把早先的单次编辑顺带复制过去。
	item := p.template.task()
	patch := fields.patch(shiftRepeatDates(item.Schedule, naturalDate(p.planned)))
	patch.apply(&item)
	if patch.Title != nil {
		item.Title = t.Title
	}
	if patch.ListID != nil || patch.SectionID != nil {
		item.ListID, item.SectionID = t.ListID, t.SectionID
	}
	if patch.Schedule != nil {
		// 当前实例已按个人时区校验。模板只校验民用日期与时钟顺序，
		// 避免把夏令时缺口自动顺延的时刻写回后续所有计划。
		if err = item.Schedule.Normalize(time.UTC); err != nil {
			return fmt.Errorf("重复计划无效，请同时调整相关日期和时间：%w", err)
		}
		previous := p.planned
		p.planned, _ = item.Legacy()
		if p.planned == "" {
			return fmt.Errorf("%w：保留重复时必须指定日期", ErrInvalid)
		}
		// 在短月只调整时钟，不能把原始 31 日锚点重置成 28 日。
		if p.planned != previous {
			p.anchor = naturalDate(p.planned).Day()
		}
		if err = checkChange(tx.Exec("UPDATE task_occurrences SET planned_day=? WHERE record_id=?", p.planned, t.ID)); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(templateOf(item))
	if err != nil {
		return err
	}
	return checkChange(tx.Exec("UPDATE task_series SET template=?,anchor_day=? WHERE id=?", string(raw), p.anchor, t.SeriesID))
}

func repeatTransition(tx *sql.Tx, t Task, before string) error {
	if (before == Done) == (t.Status == Done) {
		return nil
	}
	if t.Status == Done {
		return advanceRepeat(tx, t)
	}
	return rewindRepeat(tx, t)
}

// 原计划模式只推进一个槽位。逾期多次也不循环补建，保留每个实际完成的时间。
func advanceRepeat(tx *sql.Tx, t Task) error {
	p, err := planFor(tx, t)
	if err != nil {
		return err
	}
	if p.head != t.ID || p.stopped || p.rule.Count > 0 && p.index-p.first+1 >= p.rule.Count {
		return nil
	}
	loc, err := Location(tx)
	if err != nil {
		return err
	}
	base := naturalDate(p.planned)
	if p.rule.Mode == "completion" && t.CompletedAt != nil {
		base = naturalDate(time.Unix(*t.CompletedAt, 0).In(loc).Format(time.DateOnly))
	}
	day := p.rule.nextDate(base, p.anchor)
	scheduled := day.Format(time.DateOnly)
	if !ValidDate(scheduled) || p.rule.Until != "" && scheduled > p.rule.Until {
		return nil
	}
	next := p.template.task()
	next.Schedule = repeatSchedule(next.Schedule, day, loc)
	if _, clock := next.Legacy(); clock == "" {
		next.Remind = false
	}
	if err = resolveTemplate(tx, &next); err != nil {
		return err
	}
	created, err := create(tx, next)
	if err != nil {
		return err
	}
	if err = checkChange(tx.Exec("UPDATE task_meta SET series_id=? WHERE record_id=?", t.SeriesID, created.ID)); err != nil {
		return err
	}
	if err = checkChange(tx.Exec(`INSERT INTO task_occurrences(record_id,series_id,ordinal,planned_day,rule)
    SELECT ?,id,?,?,rule FROM task_series WHERE id=? AND head_id=? AND stopped=0`,
		created.ID, p.index+1, scheduled, t.SeriesID, t.ID)); err != nil {
		return err
	}
	if err = checkChange(tx.Exec("UPDATE task_series SET head_id=? WHERE id=? AND head_id=?", created.ID, t.SeriesID, t.ID)); err != nil {
		return err
	}
	return cloneAlerts(tx, t.ID, created.ID)
}

// 分类可能已删除或归档，不能让失效的模板引用阻断完成或重新创建已删除的分类。
func resolveTemplate(tx *sql.Tx, t *Task) error {
	var list, section int64
	if t.ParentID > 0 {
		err := tx.QueryRow(`SELECT list_id FROM task_meta WHERE record_id=? AND deleted_at IS NULL
    AND archived_at IS NULL AND parent_id IS NULL`, t.ParentID).Scan(&t.ListID)
		if err == sql.ErrNoRows {
			t.ParentID = 0
		} else if err != nil {
			return err
		}
	}
	err := tx.QueryRow(`SELECT coalesce((SELECT id FROM task_lists WHERE id=?1 AND archived_at IS NULL),1),
  coalesce((SELECT id FROM task_sections WHERE list_id=?1 AND id=?2),0)`, t.ListID, t.SectionID).Scan(&list, &section)
	if err != nil {
		return err
	}
	if list != t.ListID {
		section = 0
		t.ParentID = 0
	}
	t.ListID, t.SectionID = list, section
	if len(t.TagIDs) == 0 {
		return nil
	}
	t.TagIDs, err = relatedIDs(tx, "SELECT id FROM task_tags WHERE id IN (SELECT value FROM json_each(?))", t.TagIDs)
	return err
}

func rewindRepeat(tx *sql.Tx, t Task) error {
	p, err := planFor(tx, t)
	if err != nil {
		return err
	}
	if p.head == t.ID || p.skipped {
		return nil
	}
	// 只允许撤回紧邻、从未编辑且没有任何子任务的自动实例。回收后还原为独立任务。
	var untouched bool
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM task_occurrences o JOIN task_meta m USING(record_id)
   WHERE o.series_id=? AND o.ordinal=? AND o.record_id=? AND m.version=1
   AND m.status='todo' AND m.deleted_at IS NULL AND m.archived_at IS NULL
   AND NOT EXISTS(SELECT 1 FROM task_meta WHERE parent_id=m.record_id)
   AND NOT EXISTS(SELECT 1 FROM task_alerts a WHERE a.record_id=m.record_id AND a.enabled=1
     AND (a.snoozed=1 OR a.is_read=1 OR a.dismissed=1)))`, t.SeriesID, p.index+1, p.head).Scan(&untouched)
	if err != nil {
		return err
	}
	if !untouched {
		return fmt.Errorf("%w：后续实例已编辑、已完成或已移除，已保留后续任务，无法自动撤销", ErrConflict)
	}
	if err = deleteOccurrence(tx, p.head); err != nil {
		return err
	}
	if err = checkChange(tx.Exec("UPDATE task_series SET head_id=? WHERE id=? AND head_id=?", t.ID, t.SeriesID, p.head)); err != nil {
		return err
	}
	if err = checkChange(tx.Exec("UPDATE task_meta SET series_id=NULL WHERE record_id=?", p.head)); err != nil {
		return err
	}
	return checkChange(tx.Exec("DELETE FROM task_occurrences WHERE record_id=?", p.head))
}
