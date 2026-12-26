package tasks

import (
	"database/sql"
	"encoding/json"
	"time"
)

// 提交顺序就是目标顺序。只重新分配选中项的排序槽，不挪动被筛掉的其他任务。
func reorder(tx *sql.Tx, ids []int64) error {
	if len(ids) < 2 {
		return ErrInvalid
	}
	rows, err := tx.Query(`SELECT coalesce(parent_id,0),list_id,coalesce(section_id,0),sort_order FROM task_meta
		WHERE record_id IN (SELECT value FROM json_each(?)) ORDER BY sort_order,record_id`, idSet(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	type group struct{ parent, list, section int64 }
	var first group
	positions := make([][2]int64, 0, len(ids))
	for rows.Next() {
		var g group
		var pos int64
		if err = rows.Scan(&g.parent, &g.list, &g.section, &pos); err != nil {
			return err
		}
		i := len(positions)
		if i == 0 {
			first = g
		}
		if g.parent != first.parent || g.parent == 0 && g != first {
			return ErrInvalid
		}
		if i > 0 && pos <= positions[i-1][1] {
			// 旧数据可以有相同位置，必要时扩展本批的槽，不能再依赖 ID 打破并列。
			pos = positions[i-1][1] + 1
			if pos <= positions[i-1][1] {
				return ErrInvalid
			}
		}
		positions = append(positions, [2]int64{ids[i], pos})
	}
	if err = rows.Err(); err != nil {
		return err
	}
	data, _ := json.Marshal(positions)
	_, err = tx.Exec(`UPDATE task_meta AS m SET sort_order=json_extract(j.value,'$[1]') FROM json_each(?) j
		WHERE m.record_id=json_extract(j.value,'$[0]')`, string(data))
	return err
}

func changeDates(tx *sql.Tx, set, date string, loc *time.Location) error {
	rows, err := tx.Query(`SELECT record_id,start_date,start_time,due_time FROM task_meta
		WHERE record_id IN (SELECT value FROM json_each(?))`, set)
	if err != nil {
		return err
	}
	defer rows.Close()
	type change struct {
		ID int64
		Schedule
		Day, Clock string
	}
	var changes []change
	for rows.Next() {
		var c change
		if err = rows.Scan(&c.ID, &c.StartDate, &c.StartTime, &c.DueTime); err != nil {
			return err
		}
		c.DueDate = date
		if date == "" {
			c.DueTime = ""
		}
		if err = c.Normalize(loc); err != nil {
			return err
		}
		c.Day, c.Clock = c.Legacy()
		changes = append(changes, c)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(`UPDATE task_meta AS m SET due_date=json_extract(j.value,'$.dueDate'),
		due_time=json_extract(j.value,'$.dueTime'),all_day=json_extract(j.value,'$.allDay')
		FROM json_each(?) j WHERE m.record_id=json_extract(j.value,'$.ID')`, string(data)); err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE records AS r NOT INDEXED SET date=json_extract(j.value,'$.Day'),time=json_extract(j.value,'$.Clock'),
		remind=CASE WHEN json_extract(j.value,'$.Clock')='' THEN 0 ELSE remind END
		FROM json_each(?) j WHERE r.id=json_extract(j.value,'$.ID') AND r.kind='task'`, string(data))
	return err
}
