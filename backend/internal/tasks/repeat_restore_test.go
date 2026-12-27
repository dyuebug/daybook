package tasks

import (
	"errors"
	"testing"
	"time"
)

func TestConsumedRepeatRestored(t *testing.T) {
	for _, action := range []string{"skip", "delete"} {
		t.Run(action, func(t *testing.T) {
			db := openAlertDB(t, ":memory:")
			instance, err := instanceID(db)
			alertCheck(t, err)
			task, err := Create(db, Task{Title: "复习", Schedule: Schedule{DueDate: "2030-01-01", DueTime: "14:30"}})
			alertCheck(t, err)
			task = calendarChange(t, db, task, "set", &repeatRule{Unit: "day", Mode: "plan", Interval: 1})
			task = calendarChange(t, db, task, action, nil)
			state, err := readRepeat(db, task.ID)
			alertCheck(t, err)
			if !state.Skipped || state.NextID == 0 {
				t.Fatal(state)
			}
			report := func() taskReport {
				return taskStatsData(t, db, time.Now().Add(time.Second), "section=tasks&range=seven").(taskReport)
			}
			if v := report(); v.Pending != 1 || v.Created != 1 {
				t.Fatal(v)
			}
			restore := "restore"
			if action == "skip" {
				restore = "unarchive"
			}
			change := func(op string) {
				t.Helper()
				out, err := batch(db, batchRequest{Instance: instance, RequestID: op, Action: op, Items: []taskRef{{task.ID, task.Version}}}, time.UTC)
				alertCheck(t, err)
				task = out.Items[0].Task
			}
			change(restore)
			page := calendarRequest(t, db, "GET", "from=2030-01-01&until=2030-01-03", 200)
			if len(page.Items) != 2 || page.Items[0].ID != task.ID || page.Items[1].ID != state.NextID || task.Repeating {
				t.Errorf("恢复后日历或重复状态不符: %+v", page.Items)
			}
			if v := report(); v.Pending != 2 || v.Created != 2 {
				t.Errorf("恢复后统计不符: %+v", v)
			}
			change("complete")
			if v := report(); v.Completed != 1 || v.Pending != 1 || v.All != 1 {
				t.Errorf("再次完成后统计不符: %+v", v)
			}
			change("reopen")
			after, err := readRepeat(db, task.ID)
			alertCheck(t, err)
			if !after.Skipped || after.NextID != state.NextID || after.NextVersion != state.NextVersion || report().Pending != 2 {
				t.Fatal(after)
			}
			_, err = Update(db, task.ID, task.Version, Patch{Schedule: &Schedule{DueDate: "2030-01-03"}})
			alertCheck(t, err)
			page = calendarRequest(t, db, "GET", "from=2030-01-03&until=2030-01-04", 200)
			if len(page.Items) != 1 || page.Items[0].ID != task.ID || len(page.Previews) != 0 {
				t.Fatalf("已恢复实例应占用同系列的预览日期: %+v", page)
			}
		})
	}
}

func TestDeleteListRepeatTemplates(t *testing.T) {
	for _, mode := range []string{"move", "inbox", "trash"} {
		t.Run(mode, func(t *testing.T) {
			db := openAlertDB(t, ":memory:")
			old, err := CreateList(db, TaskList{Name: "原清单"})
			alertCheck(t, err)
			dest, err := CreateList(db, TaskList{Name: "目标清单"})
			alertCheck(t, err)
			group, err := CreateSection(db, Section{Name: "分组", ListID: old.ID})
			alertCheck(t, err)
			newSeries := func(list, section int64) Task {
				t.Helper()
				task, err := Create(db, Task{Title: "系列", ListID: list, SectionID: section, Schedule: Schedule{DueDate: "2030-01-01"}})
				alertCheck(t, err)
				return calendarChange(t, db, task, "set", &repeatRule{Unit: "day", Mode: "plan", Interval: 1})
			}
			task := newSeries(old.ID, group.ID)
			// 仅本次移入待删除清单，未来仍应留在收集箱。
			once := newSeries(InboxID, 0)
			_, err = Update(db, once.ID, once.Version, Patch{ListID: &old.ID})
			alertCheck(t, err)
			req := catalogRequest{ID: old.ID, Kind: "list", Action: "delete", Mode: mode, TargetID: dest.ID}
			_, err = transaction(db, req.apply)
			alertCheck(t, err)
			target := int64(InboxID)
			if mode == "move" {
				target = dest.ID
			}
			for _, id := range []int64{task.ID, once.ID} {
				current, err := scanTask(db.QueryRow(projection+"m.record_id=?", id))
				alertCheck(t, err)
				if current.ListID != target || current.SectionID != 0 || (current.DeletedAt != nil) != (mode == "trash") {
					t.Fatal(current)
				}
				if mode == "trash" {
					_, err = Restore(db, current.ID, current.Version)
					alertCheck(t, err)
				}
			}
			page := calendarRequest(t, db, "GET", "from=2030-01-02&until=2030-01-03", 200)
			if len(page.Previews) != 2 || page.Previews[0].ListID != target || page.Previews[0].SectionID != 0 || page.Previews[1].ListID != InboxID {
				t.Fatalf("预览清单不符: %+v", page.Previews)
			}
			for _, id := range []int64{task.ID, once.ID} {
				current, err := Get(db, id)
				alertCheck(t, err)
				done := Done
				_, err = Update(db, id, current.Version, Patch{Status: &done})
				alertCheck(t, err)
			}
			page = calendarRequest(t, db, "GET", "from=2030-01-02&until=2030-01-03", 200)
			if len(page.Items) != 2 || page.Items[0].ListID != target || page.Items[0].SectionID != 0 || page.Items[1].ListID != InboxID {
				t.Fatal(page.Items)
			}
		})
	}
}

func TestUndoRejectsRemovedTemplateList(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	instance, err := instanceID(db)
	alertCheck(t, err)
	old, err := CreateList(db, TaskList{Name: "原清单"})
	alertCheck(t, err)
	dest, err := CreateList(db, TaskList{Name: "目标清单"})
	alertCheck(t, err)
	task, err := Create(db, Task{Title: "系列", ListID: old.ID, Schedule: Schedule{DueDate: "2030-01-01"}})
	alertCheck(t, err)
	task = calendarChange(t, db, task, "set", &repeatRule{Unit: "day", Mode: "plan", Interval: 1})
	// 当前实例和模板原归属不同，删除旧模板清单并不会推进实例版本。
	inbox := InboxID
	task, err = Update(db, task.ID, task.Version, Patch{ListID: &inbox})
	alertCheck(t, err)
	result, err := batch(db, batchRequest{Action: "move", Instance: instance, RequestID: "future",
		ListID: &dest.ID, RepeatScope: "future", Items: []taskRef{{task.ID, task.Version}}}, time.UTC)
	alertCheck(t, err)
	req := catalogRequest{ID: old.ID, Kind: "list", Action: "delete", Mode: "move", TargetID: dest.ID}
	_, err = transaction(db, req.apply)
	alertCheck(t, err)
	_, err = batch(db, batchRequest{Action: "undo", Instance: instance, RequestID: "undo", UndoToken: result.UndoToken}, time.UTC)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("撤销不应恢复已删除的模板清单，得到 %v", err)
	}
}

func TestUndoMoveRechecksChildren(t *testing.T) {
	for _, op := range []string{"new", "restore", "priority"} {
		t.Run(op, func(t *testing.T) {
			db := openAlertDB(t, ":memory:")
			instance, err := instanceID(db)
			alertCheck(t, err)
			dest, err := CreateList(db, TaskList{Name: "目标清单"})
			alertCheck(t, err)
			parent, err := Create(db, Task{Title: "父项"})
			alertCheck(t, err)
			child := Task{Title: "子项", ParentID: parent.ID}
			if op == "restore" {
				child, err = Create(db, child)
				alertCheck(t, err)
				child, err = SoftDelete(db, child.ID, child.Version)
				alertCheck(t, err)
			}
			b := batchRequest{Action: "move", Instance: instance, RequestID: "before", ListID: &dest.ID, Items: []taskRef{{parent.ID, parent.Version}}}
			if op == "priority" {
				high := 3
				b.Action, b.Priority, b.ListID = "priority", &high, nil
			}
			result, err := batch(db, b, time.UTC)
			alertCheck(t, err)
			if op == "restore" {
				child, err = Restore(db, child.ID, child.Version)
			} else {
				child, err = Create(db, child)
			}
			alertCheck(t, err)
			undo := batchRequest{Action: "undo", Instance: instance, RequestID: "undo", UndoToken: result.UndoToken}
			_, err = batch(db, undo, time.UTC)
			if op != "priority" {
				if !errors.Is(err, ErrConflict) {
					t.Fatalf("应拒绝撤销，得到 %v", err)
				}
				var current Task
				current, err = Get(db, parent.ID)
				alertCheck(t, err)
				if current.ListID != dest.ID || current.Version != result.Items[0].Version {
					t.Fatal(current)
				}
				_, err = SoftDelete(db, child.ID, child.Version)
				alertCheck(t, err)
				_, err = batch(db, undo, time.UTC)
			}
			alertCheck(t, err)
			current, err := Get(db, parent.ID)
			alertCheck(t, err)
			if current.ListID != InboxID || current.Priority != 0 {
				t.Fatal(current)
			}
		})
	}
}
