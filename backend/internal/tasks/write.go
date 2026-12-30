package tasks

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"
)

var priorities = [...]string{"普通", "低优先级", "中优先级", "重要"}

func validate(tx *sql.Tx, t *Task, previousParent, previousList int64, checkSchedule bool) error {
	t.Title = strings.TrimSpace(t.Title)
	if !validText(t.Title, 120) || !utf8.ValidString(t.Body) || len(t.Body) > 60000 ||
		t.ListID <= 0 || t.SectionID < 0 || t.ParentID < 0 || t.Priority < 0 || t.Priority >= len(priorities) ||
		!validStatus(t.Status) || t.EstimateMinutes < 0 {
		return ErrInvalid
	}
	// 个人时区变化可能使旧时刻落入夏令时缺口，不能因此冻结完成及备注等操作。
	if checkSchedule {
		loc, err := Location(tx)
		if err != nil {
			return err
		}
		if err = t.Schedule.Normalize(loc); err != nil {
			return err
		}
		if _, clock := t.Legacy(); t.Remind && clock == "" {
			return ErrInvalid
		}
	}
	// 只允许关联到有效的顶层任务。原父项进回收站不冻结仍可见的子项。
	var ok bool
	// 清单归档后原任务仍可编辑，不接收新增或移入的任务。
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM task_lists WHERE id=?1 AND (archived_at IS NULL OR id=?6))
 AND (?2=0 OR EXISTS(SELECT 1 FROM task_sections WHERE list_id=?1 AND id=?2))
 AND (?3=0 OR ?3=?5 OR (?3<>?4 AND EXISTS(SELECT 1 FROM task_meta WHERE record_id=?3
  AND parent_id IS NULL AND deleted_at IS NULL AND archived_at IS NULL)
  AND NOT EXISTS(SELECT 1 FROM task_meta WHERE parent_id=?4)))`,
		t.ListID, t.SectionID, t.ParentID, t.ID, previousParent, previousList).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrInvalid
	}
	return nil
}

func replaceTags(tx *sql.Tx, id int64, tags []int64) error {
	if _, err := tx.Exec("DELETE FROM task_tag_links WHERE record_id=?", id); err != nil {
		return err
	}
	if len(tags) == 0 {
		return nil
	}
	data, err := json.Marshal(tags)
	if err != nil {
		return err
	}
	// 按集合写入。不存在或重复的标签导致整笔操作回滚。
	result, err := tx.Exec(`INSERT INTO task_tag_links(record_id,tag_id)
 SELECT ?,id FROM task_tags WHERE id IN (SELECT value FROM json_each(?))`, id, string(data))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(len(tags)) {
		return ErrInvalid
	}
	return nil
}

func storeMeta(tx *sql.Tx, t Task, expected int64) error {
	result, err := tx.Exec(`UPDATE task_meta SET list_id=?,section_id=nullif(?,0),parent_id=nullif(?,0),
 priority=?,status=?,start_date=?,start_time=?,due_date=?,due_time=?,all_day=?,
 sort_order=?,estimate_minutes=?,completed_at=?,version=?
 WHERE record_id=? AND version=? AND deleted_at IS NULL AND archived_at IS NULL`,
		t.ListID, t.SectionID, t.ParentID, t.Priority, t.Status, t.StartDate, t.StartTime, t.DueDate, t.DueTime, t.AllDay,
		t.SortOrder, t.EstimateMinutes, t.CompletedAt, t.Version, t.ID, expected)
	return checkChange(result, err)
}

func checkChange(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}

// Create 只需提供 Title。系列、版本及事件时间由服务管理。
func Create(db *sql.DB, t Task) (Task, error) {
	return transaction(db, func(tx *sql.Tx) (Task, error) { return create(tx, t) })
}

func create(tx *sql.Tx, t Task) (Task, error) {
	if t.BlockID != 0 || len(t.TimeBlocks) > 0 || t.TimeBlock != nil || t.ID != 0 || t.SeriesID != 0 || t.Version != 0 || t.CreatedAt != nil || t.CompletedAt != nil || t.DeletedAt != nil || t.ArchivedAt != nil || t.UpdatedAt != 0 {
		return Task{}, ErrInvalid
	}
	if t.ParentID > 0 {
		var listID int64
		err := tx.QueryRow("SELECT list_id FROM task_meta WHERE record_id=?", t.ParentID).Scan(&listID)
		if err == sql.ErrNoRows || err == nil && t.ListID != 0 && t.ListID != listID {
			return Task{}, ErrInvalid
		}
		if err != nil {
			return Task{}, err
		}
		t.ListID = listID
	}
	if t.ListID == 0 {
		t.ListID = InboxID
	}
	if t.Status == "" {
		t.Status = Todo
	}
	if err := validate(tx, &t, 0, 0, true); err != nil {
		return Task{}, err
	}
	date, clock := t.Legacy()
	now := time.Now().Unix()
	tag := ""
	if t.Priority != 0 {
		tag = priorities[t.Priority]
	}
	id, err := insertRecord(tx, LegacyInput{Title: t.Title, Body: t.Body, Date: date, Time: clock, Tag: tag, Done: t.Status == Done, Remind: t.Remind, Updated: now})
	if err != nil {
		return Task{}, err
	}
	t.ID, t.Version = id, 1
	if t.SortOrder == 0 {
		t.SortOrder = id
	}
	if t.Status == Done {
		t.CompletedAt = &now
	}
	if err = storeMeta(tx, t, 1); err != nil {
		return Task{}, err
	}
	if len(t.TagIDs) > 0 {
		if err = replaceTags(tx, id, t.TagIDs); err != nil {
			return Task{}, err
		}
	}
	return Get(tx, id)
}

// Update 先按读取版本检查，再由 SQL 条件更新。失败不留下局部变更。
func Update(db *sql.DB, id, version int64, p Patch) (Task, error) {
	if version < 1 || p == (Patch{}) {
		return Task{}, ErrInvalid
	}
	return transaction(db, func(tx *sql.Tx) (Task, error) {
		t, err := Get(tx, id)
		if err != nil {
			return Task{}, err
		}
		if t.Version != version {
			return Task{}, ErrConflict
		}
		return update(tx, t, p)
	})
}

func update(tx *sql.Tx, t Task, p Patch) (Task, error) {
	return updateScoped(tx, t, p, nil)
}

func updateScoped(tx *sql.Tx, t Task, p Patch, future *edits) (Task, error) {
	if future != nil && t.SeriesID == 0 {
		return Task{}, ErrInvalid
	}
	if future != nil && t.Status == Done {
		return Task{}, ErrConflict
	}
	if t.SeriesID != 0 && p.ListID != nil && *p.ListID != t.ListID {
		if err := checkActiveChildren(tx, idSet([]int64{t.ID})); err != nil {
			return Task{}, err
		}
	}
	previous, parent, listID, version := t.Status, t.ParentID, t.ListID, t.Version
	checkSchedule := p.Schedule != nil || (p.Remind != nil && *p.Remind && !t.Remind)
	p.apply(&t)
	if err := validate(tx, &t, parent, listID, checkSchedule); err != nil {
		return Task{}, err
	}
	now := time.Now().Unix()
	if previous != t.Status {
		t.CompletedAt = nil
		if t.Status == Done {
			t.CompletedAt = &now
		}
	}
	t.Version++
	if err := storeMeta(tx, t, version); err != nil {
		return Task{}, err
	}
	if p.TagIDs != nil {
		if err := replaceTags(tx, t.ID, t.TagIDs); err != nil {
			return Task{}, err
		}
	}
	// 旧 tag 若指向已移除的自定义标签，改为显示优先级，避免旧编辑器把它重新关联。
	day, clock := t.Legacy()
	_, err := tx.Exec(`UPDATE records SET title=?,body=?,date=?,time=?,done=?,remind=?,updated=?,
 tag=CASE WHEN ? OR (? AND EXISTS(
   SELECT 1 FROM task_tags t WHERE t.name=trim(records.tag)
   AND NOT EXISTS(SELECT 1 FROM task_tag_links l WHERE l.record_id=records.id AND l.tag_id=t.id)
 )) THEN ? ELSE tag END WHERE id=? AND kind='task'`,
		t.Title, t.Body, day, clock, t.Status == Done, t.Remind, now, p.Priority != nil, p.TagIDs != nil, priorities[t.Priority], t.ID)
	if err != nil {
		return Task{}, err
	}
	if t.SeriesID != 0 {
		if future != nil {
			if err = updateTemplate(tx, t, *future); err != nil {
				return Task{}, err
			}
		}
		if err = repeatTransition(tx, t, previous); err != nil {
			return Task{}, err
		}
	}
	return Get(tx, t.ID)
}

func SoftDelete(db *sql.DB, id, version int64) (Task, error) {
	return setDeleted(db, id, version, true)
}
func Restore(db *sql.DB, id, version int64) (Task, error) { return setDeleted(db, id, version, false) }

func setDeleted(db *sql.DB, id, version int64, deleting bool) (Task, error) {
	if id <= 0 || version <= 0 {
		return Task{}, ErrInvalid
	}
	return transaction(db, func(tx *sql.Tx) (Task, error) {
		return changeDeleted(tx, id, version, deleting)
	})
}

func changeDeleted(tx *sql.Tx, id, version int64, deleting bool) (Task, error) {
	if deleting {
		result, err := tx.Exec(`UPDATE task_meta SET deleted_at=unixepoch(),version=version+1
			WHERE record_id=? AND version=? AND deleted_at IS NULL`, id, version)
		if err = checkChange(result, err); err != nil {
			return Task{}, err
		}
		if _, err = tx.Exec("UPDATE records SET updated=unixepoch() WHERE id=? AND kind='task'", id); err != nil {
			return Task{}, err
		}
	} else {
		b := batchRequest{Action: "restore", Items: []taskRef{{id, version}}}
		ids, err := b.checkTargets(tx)
		if err != nil {
			return Task{}, err
		}
		if _, err = restoreDeleted(tx, ids); err != nil {
			return Task{}, err
		}
	}
	return scanTask(tx.QueryRow(projection+"m.record_id=?", id))
}
