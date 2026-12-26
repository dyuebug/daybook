package tasks_test

import (
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"

	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

func ptr[T any](v T) *T { return &v }
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestTaskLifecycle(t *testing.T) {
	db := testutil.Open(t)
	initial := must(tasks.Create(db, tasks.Task{Title: "  草稿  "}))
	if initial.Title != "草稿" || initial.ID <= 0 || initial.ListID != tasks.InboxID || initial.Status != tasks.Todo ||
		initial.Version != 1 || initial.AllDay || initial.DueDate != "" || initial.CreatedAt == nil || initial.CompletedAt != nil {
		t.Fatalf("仅标题任务默认值不正确: %+v", initial)
	}
	schedule := tasks.Schedule{StartDate: "2028-02-28", StartTime: "23:30", DueDate: "2028-02-29", DueTime: "00:30"}
	doing := must(tasks.Update(db, initial.ID, initial.Version, tasks.Patch{
		Body: ptr("保留这段备注"), Status: ptr(tasks.Doing), Schedule: &schedule, EstimateMinutes: ptr(60), Priority: ptr(3), Remind: ptr(true),
	}))
	if doing.Status != tasks.Doing || doing.Version != 2 || doing.Title != initial.Title || doing.CompletedAt != nil {
		t.Fatal(doing)
	}
	// 旧编辑器只能表达一个日期。原样保存时必须保留时间段和进行中状态。
	rows := must(records.List(db, records.Filter{Day: "2028-02-29"}))
	if len(rows) != 1 || rows[0].Time != "00:30" || rows[0].Tag != "重要" || !rows[0].Remind {
		t.Fatal(rows)
	}
	rows[0].Title = "新标题"
	if err := records.Save(db, &rows[0]); err != nil {
		t.Fatal(err)
	}
	saved := must(tasks.Get(db, doing.ID))
	if saved.Status != tasks.Doing || saved.Schedule != schedule || saved.Title != "新标题" || saved.EstimateMinutes != 60 || saved.Version != 3 {
		t.Fatal(saved)
	}
	completed := must(tasks.Update(db, saved.ID, saved.Version, tasks.Patch{Status: ptr(tasks.Done)}))
	if completed.CompletedAt == nil || completed.Body != "保留这段备注" {
		t.Fatal(completed)
	}
	must(tasks.MarkByID(db, completed.ID, true))
	deleted := must(tasks.SoftDelete(db, completed.ID, completed.Version))
	if deleted.DeletedAt == nil || deleted.Status != tasks.Done || deleted.Version != completed.Version+1 {
		t.Fatal(deleted)
	}
	if _, err := tasks.Get(db, saved.ID); !errors.Is(err, tasks.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := tasks.Update(db, saved.ID, deleted.Version, tasks.Patch{Title: ptr("错误覆盖")}); !errors.Is(err, tasks.ErrNotFound) {
		t.Fatal(err)
	}
	if len(must(tasks.List(db, tasks.Filter{}))) != 0 || len(must(tasks.List(db, tasks.Filter{Scope: "trash"}))) != 1 {
		t.Fatal("回收站隔离失败")
	}
	if _, err := tasks.Restore(db, saved.ID, completed.Version); !errors.Is(err, tasks.ErrConflict) {
		t.Fatal(err)
	}
	restored := must(tasks.Restore(db, saved.ID, deleted.Version))
	if restored.DeletedAt != nil || restored.Schedule != schedule || restored.CompletedAt == nil || *restored.CompletedAt != *completed.CompletedAt {
		t.Fatal(restored)
	}
	clear := must(tasks.Update(db, saved.ID, restored.Version, tasks.Patch{Schedule: &tasks.Schedule{}, Remind: ptr(false), Status: ptr(tasks.Todo), Body: ptr(""), Priority: ptr(0)}))
	if clear.CompletedAt != nil || clear.AllDay || clear.DueDate != "" || clear.Body != "" || clear.Priority != 0 || clear.Remind {
		t.Fatal(clear)
	}
}

func TestCatalogAndRollback(t *testing.T) {
	db := testutil.Open(t)
	folder := must(tasks.CreateFolder(db, tasks.Folder{Name: "个人"}))
	list := must(tasks.CreateList(db, tasks.TaskList{Name: "阅读", FolderID: folder.ID}))
	section := must(tasks.CreateSection(db, tasks.Section{Name: "本月", ListID: list.ID}))
	tag := must(tasks.CreateTag(db, tasks.Tag{Name: "中文"}))
	another := must(tasks.CreateTag(db, tasks.Tag{Name: "待购"}))
	if len(must(tasks.Folders(db))) != 1 || len(must(tasks.Lists(db))) != 2 || len(must(tasks.Sections(db))) != 1 || len(must(tasks.Tags(db))) != 2 {
		t.Fatal("分类列表不完整")
	}
	if _, err := tasks.CreateTag(db, tasks.Tag{Name: " 中文 "}); !errors.Is(err, tasks.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := tasks.CreateList(db, tasks.TaskList{Name: "不存在", FolderID: 900}); !errors.Is(err, tasks.ErrInvalid) {
		t.Fatal(err)
	}
	in := tasks.Task{Title: "书目", ListID: list.ID, SectionID: section.ID, TagIDs: []int64{tag.ID, another.ID}}
	parent := must(tasks.Create(db, in))
	sub := must(tasks.Create(db, tasks.Task{Title: "查目录", ParentID: parent.ID, ListID: list.ID}))
	if len(must(tasks.List(db, tasks.Filter{ParentID: &parent.ID}))) != 1 {
		t.Fatal("子任务查询失败")
	}
	if len(must(tasks.List(db, tasks.Filter{TagID: tag.ID, SectionID: section.ID, ListID: list.ID}))) != 1 {
		t.Fatal("组合查询失败")
	}
	for _, bad := range []tasks.Task{
		{Title: "错误分组", SectionID: section.ID},
		{Title: "多级", ParentID: sub.ID},
		{Title: "无效标签", TagIDs: []int64{tag.ID, 777}},
		{Title: "重复标签", TagIDs: []int64{tag.ID, tag.ID}},
		{Title: "  "}, {Title: "坏状态", Status: "deleted"}, {Title: "提醒", Remind: true},
		{Title: "坏日期", Schedule: tasks.Schedule{DueDate: "2025-02-29"}},
	} {
		if _, err := tasks.Create(db, bad); !errors.Is(err, tasks.ErrInvalid) {
			t.Fatalf("未拦截 %+v: %v", bad, err)
		}
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM records WHERE kind='task'").Scan(&count); err != nil || count != 2 {
		t.Fatalf("插入回滚失败 %d: %v", count, err)
	}
	for _, bad := range []tasks.Patch{
		{ParentID: &parent.ID}, {ParentID: &sub.ID}, {Priority: ptr(4)}, {EstimateMinutes: ptr(-1)},
		{Title: ptr("不能写入"), TagIDs: ptr([]int64{tag.ID, 777})},
	} {
		if _, err := tasks.Update(db, parent.ID, parent.Version, bad); !errors.Is(err, tasks.ErrInvalid) {
			t.Fatalf("非法更新 %+v: %v", bad, err)
		}
	}
	after := must(tasks.Get(db, parent.ID))
	if after.Title != in.Title || after.Version != parent.Version || len(after.TagIDs) != 2 || !slices.Contains(after.TagIDs, another.ID) {
		t.Fatalf("更新回滚失败 %+v", after)
	}
	moved := must(tasks.Update(db, parent.ID, parent.Version, tasks.Patch{ListID: ptr(tasks.InboxID), TagIDs: ptr([]int64{})}))
	if moved.SectionID != 0 || len(moved.TagIDs) != 0 || moved.ListID != 1 {
		t.Fatal(moved)
	}
	must(tasks.SoftDelete(db, moved.ID, moved.Version))
	must(tasks.Update(db, sub.ID, sub.Version, tasks.Patch{Title: ptr("子项仍可编辑")}))
	if _, err := tasks.Create(db, tasks.Task{Title: "无效关联", ParentID: moved.ID}); !errors.Is(err, tasks.ErrInvalid) {
		t.Fatalf("不应关联已删除父项: %v", err)
	}
}

func TestRemovedLegacyTagStaysRemoved(t *testing.T) {
	db := testutil.Open(t)
	row := testutil.Save(t, db, records.Record{Kind: "task", Title: "旧标签", Tag: "工作"})
	task := must(tasks.Get(db, row.ID))
	must(tasks.Update(db, row.ID, task.Version, tasks.Patch{TagIDs: ptr([]int64{})}))
	rows := must(records.List(db, records.Filter{Kind: "task", Day: "2026-01-01"}))
	if len(rows) != 1 || rows[0].Tag == "工作" {
		t.Fatalf("旧列表仍显示已移除的标签: %+v", rows)
	}
	if err := records.Save(db, &rows[0]); err != nil {
		t.Fatal(err)
	}
	if after := must(tasks.Get(db, row.ID)); len(after.TagIDs) != 0 {
		t.Fatalf("原样保存恢复了已移除的标签: %+v", after)
	}
}

func TestTaskReopenAndRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.db")
	db := must(storage.Open(path))
	defer func() { db.Close() }()
	reopen := func() {
		t.Helper()
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		db = must(storage.Open(path))
	}
	list := must(tasks.CreateList(db, tasks.TaskList{Name: "出行"}))
	tag := must(tasks.CreateTag(db, tasks.Tag{Name: "出发前"}))
	task := must(tasks.Create(db, tasks.Task{Title: "订票", ListID: list.ID, TagIDs: []int64{tag.ID}, Schedule: tasks.Schedule{DueDate: "2028-02-29", DueTime: "13:30"}}))
	task = must(tasks.Update(db, task.ID, task.Version, tasks.Patch{Status: ptr(tasks.Done), Body: ptr("靠窗")}))
	reopen()
	if got := must(tasks.Get(db, task.ID)); !reflect.DeepEqual(got, task) {
		t.Fatalf("重新打开后任务发生变化: %+v", got)
	}
	deleted := must(tasks.SoftDelete(db, task.ID, task.Version))
	reopen()
	if rows := must(tasks.List(db, tasks.Filter{Scope: "trash"})); len(rows) != 1 || !reflect.DeepEqual(rows[0], deleted) {
		t.Fatal(rows)
	}
	restored := must(tasks.Restore(db, task.ID, deleted.Version))
	reopen()
	if got := must(tasks.Get(db, task.ID)); !reflect.DeepEqual(got, restored) || got.CompletedAt == nil || *got.CompletedAt != *task.CompletedAt {
		t.Fatalf("恢复后数据不一致: %+v", got)
	}
}

func TestTaskPaginationAndInput(t *testing.T) {
	db := testutil.Open(t)
	for i, date := range []string{"2026-03-01", "2026-02-28", "", "2026-03-02", "9998-12-31"} {
		must(tasks.Create(db, tasks.Task{Title: "记录", Body: "Find me", Priority: i % 4, Schedule: tasks.Schedule{DueDate: date}}))
	}
	got := must(tasks.List(db, tasks.Filter{Sort: "due", DueFrom: "2026-02-28", DueUntil: "2026-03-02", Search: "FIND", Offset: 1, Limit: 1}))
	if len(got) != 1 || got[0].DueDate != "2026-03-01" || !got[0].AllDay {
		t.Fatal(got)
	}
	last := must(tasks.List(db, tasks.Filter{DueFrom: "9998-12-31", DueUntil: "9999-01-01"}))
	if len(last) != 1 {
		t.Fatal(last)
	}
	all := must(tasks.List(db, tasks.Filter{Sort: "priority", Desc: true}))
	if len(all) != 5 || all[0].Priority != 3 || all[3].ID < all[4].ID {
		t.Fatal(all)
	}
	for _, f := range []tasks.Filter{{Sort: "id; DELETE FROM records"}, {Limit: 201}, {Offset: -1}, {Priority: ptr(-1)}, {Status: "bad"}, {Scope: "bad"}, {DueFrom: "2024-05-01", DueUntil: "2024-04-01"}} {
		if _, err := tasks.List(db, f); !errors.Is(err, tasks.ErrInvalid) {
			t.Fatal(f, err)
		}
	}
	if got := must(tasks.List(db, tasks.Filter{Search: "' OR 1=1"})); got == nil || len(got) != 0 {
		t.Fatal(got)
	}
}

func TestTaskConcurrentVersion(t *testing.T) {
	db := testutil.Open(t)
	task := must(tasks.Create(db, tasks.Task{Title: "原任务"}))
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, title := range []string{"电脑", "手机"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := tasks.Update(db, task.ID, task.Version, tasks.Patch{Title: &title})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	var success, conflict int
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, tasks.ErrConflict):
			conflict++
		default:
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 || must(tasks.Get(db, task.ID)).Version != 2 {
		t.Fatalf("成功 %d，冲突 %d", success, conflict)
	}
}
