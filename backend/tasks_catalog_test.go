package backend

import (
	"fmt"
	"path/filepath"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

type catalogPage struct {
	taskPage
	Folders         []tasks.Folder
	Sections        []tasks.Section
	CatalogRevision int64
	Filters         []struct {
		ID       int64
		Name     string
		Criteria map[string]string
	}
}

type catalogReply struct{ ID, Revision int64 }

func (c *taskClient) catalog() catalogPage {
	c.t.Helper()
	return taskResponse[catalogPage](c.t, c.h, "", "")
}

func (c *taskClient) catalogBody(fields string, revision int64) string {
	c.n++
	return fmt.Sprintf(`{"instance":"%s","requestId":"catalog-%d-%d","revision":%d,%s}`, c.instance, revision, c.n, revision, fields)
}

func (c *taskClient) manage(fields string) int64 {
	c.t.Helper()
	revision := c.catalog().CatalogRevision
	body := c.catalogBody(fields, revision)
	out := taskResponse[catalogReply](c.t, c.h, "/catalog", body)
	if out.Revision != revision+1 || taskResponse[catalogReply](c.t, c.h, "/catalog", body) != out {
		c.t.Fatal("分类版本或幂等异常", out)
	}
	return out.ID
}

func (c *taskClient) badCatalog(fields string) {
	c.t.Helper()
	testutil.Request(c.t, c.h, "/api/tasks/catalog", c.catalogBody(fields, c.catalog().CatalogRevision), 400)
}

func TestTaskCatalogRevision(t *testing.T) {
	h := testApp(t).routes()
	c := newTaskClient(t, h)
	payload := c.catalogBody(`"kind":"folder","action":"create","name":"新建"`, 0)
	testutil.Request(t, h, "/api/tasks/lists", `{"name":"旧入口","requestId":"catalog-legacy"}`, 200)
	testutil.Request(t, h, "/api/tasks/lists", `{"name":"旧入口","requestId":"catalog-legacy"}`, 200)
	testutil.Request(t, h, "/api/tasks/catalog", payload, 409)
	if got := c.catalog(); got.CatalogRevision != 1 || len(got.Lists) != 2 || len(got.Folders) != 0 {
		t.Fatal(got)
	}
	body := c.catalogBody(`"kind":"folder","action":"create","name":"成功"`, 1)
	taskResponse[catalogReply](t, h, "/catalog", body)
	c.n--
	testutil.Request(t, h, "/api/tasks/catalog", c.catalogBody(`"kind":"folder","action":"create","name":"重复请求号"`, 1), 409)
	if got := c.catalog(); got.CatalogRevision != 2 || len(got.Folders) != 1 || got.Folders[0].Name != "成功" {
		t.Fatal(got)
	}
	snapshot := taskResponse[catalogPage](t, h, "/catalog", "")
	if snapshot.Instance != c.instance || snapshot.CatalogRevision != 2 || len(snapshot.Folders) != 1 || len(snapshot.Lists) != 2 || snapshot.Items != nil {
		t.Fatal("目录读取不应携带任务分页", snapshot)
	}
}

func TestTaskCatalogUndoMixedEdits(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	c := newTaskClient(t, h)
	testutil.Save(t, a.db, Record{Kind: "task", Title: "旧入口任务", Tag: "旧标签"})
	c.manage(`"kind":"section","action":"create","name":"新分组","listId":1`)
	c.manage(`"kind":"tag","action":"create","name":"新标签"`)
	// 详情防抖窗口内的分类和优先级变更会合并进同一个请求。
	type saved struct{ UndoToken string }
	out := taskResponse[saved](t, h, "/1", `{"version":1,"sectionId":1,"tagIds":[2],"priority":3}`)
	c.undo(out.UndoToken)
	got := c.get(1)
	if got.Priority != 0 || got.SectionID != 1 || len(got.TagIDs) != 1 || got.TagIDs[0] != 2 {
		t.Errorf("撤销优先级不应回退分组和标签 %+v", got)
	}
	var tag string
	if err := a.db.QueryRow("SELECT tag FROM records WHERE id=1").Scan(&tag); err != nil || tag != "普通" {
		t.Errorf("旧版投影不应重新显示已移除的标签 %q %v", tag, err)
	}

	// 跨清单撤销仍应恢复原分组，并保留未移除的旧标签。
	testutil.Save(t, a.db, Record{Kind: "task", Title: "另一个任务", Tag: "旧标签"})
	c.manage(`"kind":"list","action":"create","name":"其他清单"`)
	c.manage(`"kind":"section","action":"create","name":"其他分组","listId":2`)
	taskResponse[apiTask](t, h, "/2", `{"version":1,"sectionId":1}`)
	out = taskResponse[saved](t, h, "/2", `{"version":2,"listId":2,"sectionId":2,"tagIds":[1,2],"priority":2}`)
	c.undo(out.UndoToken)
	if got = c.get(2); got.ListID != 1 || got.SectionID != 1 || got.Priority != 0 || len(got.TagIDs) != 2 {
		t.Errorf("撤销跨清单移动未恢复原分组或丢失标签 %+v", got)
	}
	if err := a.db.QueryRow("SELECT tag FROM records WHERE id=2").Scan(&tag); err != nil || tag != "旧标签" {
		t.Errorf("保留的旧标签投影不应丢失 %q %v", tag, err)
	}
}

func TestTaskCatalogOrganization(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	c := newTaskClient(t, h)
	initial := c.catalog()
	if initial.CatalogRevision != 0 || initial.Sections == nil || initial.Folders == nil || initial.Filters == nil {
		t.Fatal(initial)
	}
	c.badCatalog(`"kind":"list","action":"delete","id":1,"mode":"trash"`)
	c.badCatalog(`"kind":"list","action":"archive","id":1`)
	c.badCatalog(`"kind":"list","action":"create","name":" 收集箱 "`)
	testutil.Request(t, h, "/api/tasks/lists", `{"name":"收集箱"}`, 400)
	c.badCatalog(`"kind":"list","action":"create","name":"无效","icon":"<script>"`)
	c.badCatalog(`"kind":"tag","action":"create","name":"无效","color":"blue"`)
	c.manage(`"kind":"folder","action":"create","name":"工作"`)
	testutil.Request(t, h, "/api/tasks/catalog", c.catalogBody(`"kind":"folder","action":"delete","id":1`, 0), 409)
	c.manage(`"kind":"folder","action":"create","name":"个人"`)
	c.manage(`"kind":"folder","action":"update","id":1,"name":"办公"`)
	c.manage(`"kind":"folder","action":"reorder","ids":[2,1]`)
	c.manage(`"kind":"list","action":"create","name":"待整理","folderId":1`)
	c.manage(`"kind":"list","action":"create","name":"日常","folderId":1`)
	c.manage(`"kind":"list","action":"update","id":2,"name":"日报","icon":"book","color":"#338877"`)
	c.badCatalog(`"kind":"list","action":"reorder","folderId":1,"ids":[2,2]`)
	c.badCatalog(`"kind":"list","action":"reorder","folderId":2,"ids":[3,2]`)
	c.manage(`"kind":"list","action":"reorder","folderId":1,"ids":[3,2]`)
	c.manage(`"kind":"section","action":"create","listId":2,"name":"草拟"`)
	c.manage(`"kind":"section","action":"create","listId":2,"name":"复核"`)
	c.manage(`"kind":"section","action":"update","id":1,"name":"起草"`)
	c.manage(`"kind":"section","action":"reorder","listId":2,"ids":[2,1]`)
	got := c.catalog()
	l := got.Lists[2]
	if got.Folders[1].Name != "办公" || l.ID != 2 || l.FolderID != 1 || l.Icon != "book" || l.Color != "#338877" || l.Name != "日报" || got.Sections[1].Name != "起草" {
		t.Fatal(got)
	}
	taskResponse[apiTask](t, h, "", `{"title":"起草邮件","listId":2,"sectionId":1}`)
	c.manage(`"kind":"list","action":"update","id":3,"folderId":2`)
	if c.catalog().Lists[1].FolderID != 2 {
		t.Fatal("移入文件夹失败")
	}
	c.manage(`"kind":"list","action":"update","id":3,"folderId":0`)
	c.manage(`"kind":"folder","action":"delete","id":1`)
	if got = c.catalog(); len(got.Lists) != 3 || got.Lists[1].FolderID != 0 || got.Lists[2].FolderID != 0 || got.Items[0].ListID != 2 {
		t.Fatal(got)
	}
	c.manage(`"kind":"section","action":"delete","id":1`)
	if item := c.get(1); item.SectionID != 0 || item.ListID != 2 || item.Version != 2 {
		t.Fatal(item)
	}
	c.manage(`"kind":"list","action":"archive","id":2`)
	testutil.Request(t, h, "/api/tasks", `{"title":"不能移入","listId":2}`, 400)
	taskResponse[apiTask](t, h, "/1", `{"body":"仍可编辑","version":2}`)
	c.manage(`"kind":"list","action":"restore","id":2`)
	c.manage(`"kind":"list","action":"delete","id":2,"mode":"move","targetId":3`)
	if item := c.get(1); item.ListID != 3 || item.Body != "仍可编辑" || item.Version != 4 {
		t.Fatal(item)
	}
	c.manage(`"kind":"list","action":"delete","id":3,"mode":"inbox"`)
	if item := c.get(1); item.ListID != 1 || item.Version != 5 {
		t.Fatal(item)
	}
}

func TestTaskCatalogTrashAndRollback(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	c := newTaskClient(t, h)
	c.manage(`"kind":"list","action":"create","name":"回收测试"`)
	c.manage(`"kind":"section","action":"create","name":"第一组","listId":2`)
	taskResponse[apiTask](t, h, "", `{"title":"父项","listId":2,"sectionId":1}`)
	taskResponse[apiTask](t, h, "", `{"title":"联动子项","parentId":1}`)
	s := taskResponse[apiTask](t, h, "", `{"title":"单删子项","parentId":1}`)
	c.run("delete", "", s)
	c.badCatalog(`"kind":"list","action":"delete","id":2,"mode":"move","targetId":2`)
	c.badCatalog(`"kind":"list","action":"delete","id":2`)
	batchSQL(t, a.db, `CREATE TRIGGER fail_receipt BEFORE INSERT ON task_requests BEGIN SELECT RAISE(ABORT,'测试回滚'); END`)
	const trash = `"kind":"list","action":"delete","id":2,"mode":"trash"`
	testutil.Request(t, h, "/api/tasks/catalog", c.catalogBody(trash, 2), 500)
	if page := c.catalog(); page.CatalogRevision != 2 || len(page.Items) != 2 || page.Items[0].Version != 1 || page.Items[0].SectionID != 1 || len(page.Lists) != 2 {
		t.Fatal(page)
	}
	batchSQL(t, a.db, "DROP TRIGGER fail_receipt")
	c.manage(trash)
	deleted := taskResponse[taskPage](t, h, "?scope=trash", "").Items
	if len(deleted) != 3 || len(c.catalog().Items) != 0 {
		t.Fatal(deleted)
	}
	restored := c.run("restore", "", deleted[0])
	if len(restored.Items) != 2 || restored.Items[1].Title != "联动子项" || restored.Items[0].ListID != 1 || restored.Items[0].SectionID != 0 {
		t.Fatal(restored)
	}
	if got := taskResponse[taskPage](t, h, "?scope=trash", "").Items; len(got) != 1 || got[0].ID != s.ID {
		t.Fatal(got)
	}
}

func TestTaskCatalogKeepTrashBatch(t *testing.T) {
	h := testApp(t).routes()
	c := newTaskClient(t, h)
	c.manage(`"kind":"list","action":"create","name":"待办清单"`)
	c.manage(`"kind":"tag","action":"create","name":"重要事务"`)
	parent := taskResponse[apiTask](t, h, "", `{"title":"父任务","listId":2,"tagIds":[1]}`)
	child := taskResponse[apiTask](t, h, "", `{"title":"子任务","parentId":1}`)
	separate := taskResponse[apiTask](t, h, "", `{"title":"单独移除","parentId":1}`)
	c.run("delete", "", separate)
	del := c.run("delete", "", parent, child)
	c.manage(`"kind":"tag","action":"delete","id":1`)
	c.reject(409, "undo", `,"undoToken":"`+del.UndoToken+`"`)
	c.manage(`"kind":"list","action":"delete","id":2,"mode":"inbox"`)
	deleted := taskResponse[taskPage](t, h, "?scope=trash", "").Items
	if len(deleted) != 3 || *deleted[0].DeletedAt != *del.Items[0].DeletedAt {
		t.Fatal(deleted)
	}
	out := c.run("restore", "", deleted[0])
	if len(out.Items) != 2 || out.Items[1].ID != child.ID || out.Items[0].ListID != 1 || len(out.Items[0].TagIDs) != 0 {
		t.Fatal(out)
	}
}

func TestTaskCatalogTagsAndSavedFilters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.db")
	var filterID int64
	for i := 0; i < 2; i++ {
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		h := newApp(db, true).routes()
		c := newTaskClient(t, h)
		if i == 0 {
			testutil.Save(t, db, Record{Kind: "task", Title: "账簿", Tag: "旧标签"})
			c.manage(`"kind":"tag","action":"create","name":"工作","color":"#aa1234"`)
			c.badCatalog(`"kind":"tag","action":"update","id":2,"name":"旧标签"`)
			c.manage(`"kind":"tag","action":"update","id":1,"name":"新标签","color":"#123abc"`)
			var tag string
			if err = db.QueryRow("SELECT tag FROM records WHERE id=1").Scan(&tag); err != nil || tag != "新标签" {
				t.Fatal(tag, err)
			}
			c.badCatalog(`"kind":"filter","action":"create","name":"无效日期","criteria":{"dueTo":"2029-02-29"}`)
			c.badCatalog(`"kind":"filter","action":"create","name":"不存在","criteria":{"tagId":"9"}`)
			filterID = c.manage(`"kind":"filter","action":"create","name":"组合筛选","criteria":{"tagId":"1","q":"账","listId":"1","priority":"0","children":"0","dated":"0","status":"todo","overdue":"0","includeDone":"0"}`)
			c.manage(fmt.Sprintf(`"kind":"filter","action":"update","id":%d,"name":"改名","criteria":{"tagId":"1","priority":"0","startTo":"2028-02-29"}`, filterID))
			c.run("delete", "", c.get(1))
			c.manage(`"kind":"tag","action":"delete","id":1`)
			if err = db.QueryRow("SELECT tag FROM records WHERE id=1").Scan(&tag); err != nil || tag != "普通" {
				t.Fatal(tag, err)
			}
			deleted := taskResponse[taskPage](t, h, "?scope=trash", "").Items
			c.run("restore", "", deleted...)
		} else {
			got := c.catalog()
			if len(got.Items) != 1 || len(got.Items[0].TagIDs) != 0 || len(got.Tags) != 1 || got.Tags[0].Color != "#aa1234" {
				t.Fatal(got)
			}
			if len(got.Filters) != 1 || got.Filters[0].Name != "改名" || got.Filters[0].Criteria["tagId"] != "1" || got.Filters[0].Criteria["startTo"] != "2028-02-29" {
				t.Fatal(got)
			}
			c.manage(fmt.Sprintf(`"kind":"filter","action":"delete","id":%d`, filterID))
			if len(c.catalog().Filters) != 0 {
				t.Fatal("筛选删除失败")
			}
		}
		if err = db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
