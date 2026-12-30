package tasks

import (
	"fmt"
	"sync"
	"testing"
)

func TestTaskRelationCycleReplayAndStatus(t *testing.T) {
	c := newBlockClient(t)
	ids := []int64{}
	for _, name := range []string{"甲", "乙", "丙"} {
		task, err := Create(c.db, Task{Title: name})
		alertCheck(t, err)
		ids = append(ids, task.ID)
	}
	path := func(index int) string { return fmt.Sprintf("%d/relations", ids[index]) }
	read := func(index, waiting, n int) {
		t.Helper()
		var out struct {
			Blocked bool
			Waiting int
			Items   []relation
		}
		c.check(path(index)+"?instance="+c.instance, nil, 200, &out)
		if out.Blocked != (waiting > 0) || out.Waiting != waiting || len(out.Items) != n {
			t.Fatalf("dependency state %+v", out)
		}
	}
	q := structureAction{Instance: c.instance, RequestID: "ab", Action: "add", Version: 1, PeerID: ids[1], PeerVersion: 1, Direction: "before"}
	c.check(path(0)+"?instance=wrong", nil, 409, nil)
	q.Instance = "wrong"
	c.check(path(0), q, 409, nil)
	q.Instance = c.instance
	c.check(path(0), q, 200, nil)
	c.check(path(0), q, 200, nil)
	read(0, 1, 1)
	read(1, 0, 1)
	q.PeerID = ids[2]
	c.check(path(0), q, 409, nil)
	q.RequestID = "bc"
	c.check(path(1), q, 409, nil)
	q.Version = 2
	c.check(path(1), q, 200, nil)
	q.RequestID = "ca"
	q.PeerID = ids[0]
	q.PeerVersion = 2
	c.check(path(2), q, 400, nil)
	c.count("task_dependencies", 2)
	status := Done
	_, err := Update(c.db, ids[1], 3, Patch{Status: &status})
	alertCheck(t, err)
	read(0, 0, 1)
	status = Todo
	_, err = Update(c.db, ids[1], 4, Patch{Status: &status})
	alertCheck(t, err)
	read(0, 1, 1)
	q.RequestID = "remove"
	q.Direction = "after"
	q.Action = "remove"
	q.Version = 5
	c.check(path(1), q, 200, nil)
	read(0, 0, 0)
	c.count("task_dependencies", 1)
	deleted, err := SoftDelete(c.db, ids[2], 2)
	alertCheck(t, err)
	var out struct {
		Items   []relation
		Blocked bool
	}
	c.check(path(1)+"?instance="+c.instance, nil, 200, &out)
	if !out.Blocked || len(out.Items) != 1 || out.Items[0].Title != "" || out.Items[0].Status != "unavailable" {
		t.Fatal(out)
	}
	q.RequestID, q.Direction, q.PeerID, q.PeerVersion, q.Version = "detach", "before", deleted.ID, deleted.Version, 6
	c.check(path(1), q, 200, nil)
	c.count("task_dependencies", 0)
}

func TestTaskTemplatesChild(t *testing.T) {
	c := newBlockClient(t)
	root, err := Create(c.db, Task{Title: "父任务"})
	alertCheck(t, err)
	child, err := Create(c.db, Task{Title: "子任务", ParentID: root.ID, EstimateMinutes: 25})
	alertCheck(t, err)
	var tpl, created structureReceipt
	base := "2026-12-30"
	c.check("templates", structureAction{Instance: c.instance, RequestID: "save", Action: "saveTask", SourceID: child.ID, Version: child.Version, BaseDate: base, Name: "子项"}, 200, &tpl)
	q := structureAction{Instance: c.instance, RequestID: "apply", Action: "apply", TemplateID: tpl.ID, ParentID: child.ID, Version: child.Version, BaseDate: base}
	c.check("templates", q, 409, nil)
	q.ParentID = root.ID
	q.Version = root.Version
	c.check("templates", q, 200, &created)
	c.check("templates", q, 200, &created)
	got, err := Get(c.db, created.ID)
	alertCheck(t, err)
	if got.ParentID != root.ID || got.EstimateMinutes != 25 || got.ID == child.ID {
		t.Fatal(got)
	}
	c.count("task_meta", 3)
}

func TestTaskRelationConcurrentOpposite(t *testing.T) {
	c := newBlockClient(t)
	a, err := Create(c.db, Task{Title: "甲"})
	alertCheck(t, err)
	b, err := Create(c.db, Task{Title: "乙"})
	alertCheck(t, err)
	var wg sync.WaitGroup
	for _, dir := range []string{"before", "after"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := c.send(fmt.Sprintf("%d/relations", a.ID), structureAction{RequestID: dir, Instance: c.instance, Version: 1, PeerVersion: 1, Action: "add", Direction: dir, PeerID: b.ID})
			if r.Code != 200 && r.Code != 409 {
				t.Errorf("got %d", r.Code)
			}
		}()
	}
	wg.Wait()
	c.count("task_dependencies", 1)
}

func TestTaskTemplatesRelativeDatesRollbackAndReplay(t *testing.T) {
	c := newBlockClient(t)
	alertCheck(t, SetTimezone(c.db, "America/New_York"))
	list, err := CreateList(c.db, TaskList{Name: "筹备"})
	alertCheck(t, err)
	section, err := CreateSection(c.db, Section{ListID: list.ID, Name: "准备"})
	alertCheck(t, err)
	a, err := Create(c.db, Task{Title: "活动", ListID: list.ID, SectionID: section.ID, Priority: 3, EstimateMinutes: 40, Status: Done, Schedule: Schedule{StartDate: "2024-02-01", StartTime: "23:00", DueDate: "2024-02-02", DueTime: "10:00"}})
	alertCheck(t, err)
	_, err = Create(c.db, Task{Title: "预订", ParentID: a.ID, EstimateMinutes: 15, Schedule: Schedule{DueDate: "2024-02-02", DueTime: "02:15"}})
	alertCheck(t, err)
	q := structureAction{Instance: c.instance, RequestID: "template-1", Action: "saveTask", SourceID: a.ID, Version: a.Version + 1, BaseDate: a.StartDate, Name: "活动模板"}
	c.check("templates", q, 409, nil)
	q.Version = a.Version
	var task, listTpl, result structureReceipt
	c.check("templates", q, 200, &task)
	c.check("templates", q, 200, &task)
	c.count("task_templates", 1)
	q.RequestID = "template-2"
	q.SourceID = list.ID
	q.Version = 0
	q.Action = "saveList"
	c.check("templates", q, 200, &listTpl)
	q = structureAction{Instance: c.instance, RequestID: "apply", Action: "apply", TemplateID: listTpl.ID, BaseDate: "2024-03-09", Name: "新清单"}
	// 子项进入夏令时缺口，父项、清单、分区、回执均须回滚。
	c.check("templates", q, 400, nil)
	c.count("task_lists", 2)
	c.count("task_sections", 1)
	c.count("task_meta", 2)
	q.BaseDate = "2024-03-10"
	c.check("templates", q, 200, &result)
	c.check("templates", q, 200, &result)
	c.count("task_lists", 3)
	c.count("task_sections", 2)
	c.count("task_meta", 4)
	var parent, child int64
	alertCheck(t, c.db.QueryRow("SELECT record_id FROM task_meta WHERE parent_id IS NULL AND list_id=?", result.ID).Scan(&parent))
	alertCheck(t, c.db.QueryRow("SELECT record_id FROM task_meta WHERE parent_id=?", parent).Scan(&child))
	x, err := Get(c.db, parent)
	alertCheck(t, err)
	y, err := Get(c.db, child)
	alertCheck(t, err)
	if x.SectionID == section.ID || x.SectionID == 0 || x.Priority != 3 || x.EstimateMinutes != 40 || x.Status != Todo || x.StartDate != "2024-03-10" || x.DueDate != "2024-03-11" || y.DueDate != "2024-03-11" || y.EstimateMinutes != 15 {
		t.Fatal(x, y)
	}
	q = structureAction{Instance: c.instance, RequestID: "copy", Action: "apply", TemplateID: task.ID, BaseDate: "2024-03-08", ListID: InboxID}
	c.check("templates", q, 200, &result)
	c.check("templates", q, 200, &result)
	c.count("task_meta", 6)
	x, err = Get(c.db, result.ID)
	alertCheck(t, err)
	if x.ListID != InboxID || x.SectionID != 0 || x.ChildCount != 1 {
		t.Fatal(x)
	}
	c.check("templates?instance=wrong", nil, 409, nil)
	var index struct{ Items []templateEntry }
	c.check("templates?instance="+c.instance, nil, 200, &index)
	if len(index.Items) != 2 || index.Items[0].Count != 2 {
		t.Fatal(index)
	}
	c.check("templates", structureAction{Action: "delete", Instance: c.instance, RequestID: "del", TemplateID: task.ID}, 200, nil)
	c.check("templates", q, 200, nil)
	q.RequestID = "retry-after-delete"
	c.check("templates", q, 404, nil)
	c.count("task_meta", 6)
}
