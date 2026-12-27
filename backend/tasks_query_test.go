package backend

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"

	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

func TestTaskQueryCombination(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	batchSQL(t, a.db, `INSERT INTO task_lists(name) VALUES('工作区');
 INSERT INTO task_sections(list_id,name) VALUES(2,'初稿'),(1,'其他');
 INSERT INTO task_tags(name) VALUES('项目甲'),('项目乙');`)
	const body = `{"title":"April report","body":"正文 100%","priority":3,"listId":2,"sectionId":1,"tagIds":[2,1],"status":"doing","startDate":"2024-02-28","dueDate":"2024-02-29","requestId":"query-create"}`
	parent := taskResponse[apiTask](t, h, "", body)
	if parent.SectionID != 1 || !slices.Equal(parent.TagIDs, []int64{1, 2}) {
		t.Fatal(parent)
	}
	if got := taskResponse[apiTask](t, h, "", body); got.ID != parent.ID {
		t.Fatal(got)
	}
	taskResponse[apiTask](t, h, "", `{"parentId":1,"title":"子项"}`)
	taskResponse[apiTask](t, h, "", `{"title":"已完成","status":"done","dueDate":"2024-02-29","tagIds":[2]}`)
	taskResponse[apiTask](t, h, "", `{"title":"过期","dueDate":"2024-03-01"}`)

	expect := func(query string, want ...int64) {
		t.Helper()
		result := taskResponse[taskPage](t, h, "?"+query, "")
		var ids []int64
		for _, item := range result.Items {
			ids = append(ids, item.ID)
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("%s: got %v want %v", query, ids, want)
		}
	}
	expect("q=apRil", 1)
	expect("q="+url.QueryEscape("正文 100%"), 1)
	expect("q="+url.QueryEscape("项目"), 1, 3)
	expect("q="+url.QueryEscape("工作区"), 1, 2)
	expect("q="+url.QueryEscape("项目")+"&includeDone=0", 1)
	expect("listId=2&tagId=1&status=doing&priority=3&includeDone=1&dated=1&children=1&overdue=1&startFrom=2024-02-28&startTo=2024-02-28&dueFrom=2024-02-29&dueTo=2024-02-29", 1)
	expect("dated=0&children=0&priority=0", 2)
	expect("startTo=9998-12-31", 1)
	expect("dueTo=2024-02-29&children=0", 3)
	expect("children=1&tagId=2&status=done")
	expect("overdue=0", 2, 3)
	expect("overdue=1&limit=1&offset=1", 4)
	expect("overdue=1&limit=1", 1)
	expect("overdue=1&offset=2")
	if !taskResponse[taskPage](t, h, "?overdue=1&limit=1", "").More {
		t.Fatal("缺少逾期翻页标记")
	}

	const path = "/api/tasks/1"
	for _, bad := range []string{
		`{"version":1,"sectionId":2}`, `{"version":1,"tagIds":[2,2],"sectionId":0}`, `{"version":1,"tagIds":[3]}`,
	} {
		testutil.Request(t, h, path, bad, 400)
	}
	unchanged := taskResponse[apiTask](t, h, "/1", "")
	if unchanged.Version != 1 || unchanged.SectionID != 1 || !slices.Equal(unchanged.TagIDs, parent.TagIDs) {
		t.Fatal(unchanged)
	}
	changed := taskResponse[apiTask](t, h, "/1", `{"version":1,"sectionId":0,"tagIds":[]}`)
	if changed.Version != 2 || changed.SectionID != 0 || len(changed.TagIDs) != 0 {
		t.Fatal(changed)
	}
	expect("tagId=1")
	newTaskClient(t, h).badCatalog(`"kind":"filter","action":"create","name":"冲突条件","criteria":{"status":"done","includeDone":"0"}`)
	for _, bad := range []string{
		"startFrom=2024-03-01&startTo=2024-02-29", "dueTo=2026-02-29", "dueTo=2026-02-01&dueFrom=2026-02-02",
		"tagId=-1", "listId=0", "priority=4", "priority=1&priority=3", "children=2", "dated=3", "overdue=true",
		"includeDone=2", "status=bad", "status=done&includeDone=0", "q=%FF", "direction=unknown", "sort=evil", "compact=bad", "q=abc&unknown=",
	} {
		testutil.Request(t, h, "/api/tasks?"+bad, "", 400)
	}
}

func TestTaskQuerySortAndCompact(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	if err := tasks.SetTimezone(a.db, "America/New_York"); err != nil {
		t.Fatal(err)
	}
	taskResponse[apiTask](t, h, "", `{"title":"C","priority":3}`)
	taskResponse[apiTask](t, h, "", `{"title":"B","priority":2,"dueDate":"2024-07-01"}`)
	taskResponse[apiTask](t, h, "", `{"title":"A","priority":1,"dueDate":"2024-07-01","dueTime":"08:00"}`)
	taskResponse[apiTask](t, h, "", `{"title":"D","dueDate":"2024-07-01","dueTime":"09:00"}`)
	batchSQL(t, a.db, `UPDATE task_meta SET created_at=CASE WHEN record_id<>1 THEN record_id END;
 UPDATE records SET updated=100-id WHERE kind='task';`)
	for _, item := range []struct {
		sort      string
		asc, desc []int64
	}{
		{"created", []int64{2, 3, 4, 1}, []int64{4, 3, 2, 1}},
		{"priority", []int64{4, 3, 2, 1}, []int64{1, 2, 3, 4}},
		{"updated", []int64{4, 3, 2, 1}, []int64{1, 2, 3, 4}},
		{"manual", []int64{1, 2, 3, 4}, []int64{4, 3, 2, 1}},
		{"title", []int64{3, 2, 1, 4}, []int64{4, 1, 2, 3}},
		{"due", []int64{3, 4, 2, 1}, []int64{4, 3, 2, 1}},
	} {
		for direction, want := range map[string][]int64{"asc": item.asc, "desc": item.desc} {
			query := fmt.Sprintf("?sort=%s&direction=%s", item.sort, direction)
			var ids []int64
			for _, it := range taskResponse[taskPage](t, h, query, "").Items {
				ids = append(ids, it.ID)
			}
			if !slices.Equal(ids, want) {
				t.Fatalf("%s: got %v want %v", query, ids, want)
			}
		}
	}
	batchSQL(t, a.db, `UPDATE task_meta SET archived_at=1 WHERE record_id IN (1,2);
 UPDATE task_meta SET deleted_at=1 WHERE record_id=1;
 UPDATE task_meta SET completed_at=1704070800,status='done',due_date='',due_time='' WHERE record_id=3;`)
	type page struct {
		taskPage
		ArchivedCount, TrashCount int
		NextDayUnix               int64
	}
	first := taskResponse[page](t, h, "?limit=1&compact=1", "")
	loc, err := time.LoadLocation(first.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	day, err := tasks.Days(time.Unix(first.NowUnix, 0), loc, 0, 1)
	if err != nil || day.End.Unix() != first.NextDayUnix || first.ArchivedCount != 1 || first.TrashCount != 1 || !first.More || len(first.Lists) != 1 {
		t.Fatal(first, err)
	}
	completed := taskResponse[struct{ CompletedDate string }](t, h, "/3", "")
	if completed.CompletedDate != "2023-12-31" {
		t.Fatal(completed)
	}
	fields := taskResponse[map[string]json.RawMessage](t, h, "?offset=1&limit=1&compact=1", "")
	if len(fields) != 3 || fields["items"] == nil || fields["more"] == nil || fields["instance"] == nil {
		t.Fatal(fields)
	}
}

func TestTaskQueryArchivedListEdit(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	taskResponse[tasks.TaskList](t, h, "/lists", `{"name":"归档清单"}`)
	taskResponse[apiTask](t, h, "", `{"title":"原任务","listId":2}`)
	taskResponse[apiTask](t, h, "", `{"title":"普通任务"}`)
	batchSQL(t, a.db, "UPDATE task_lists SET archived_at=1 WHERE id=2")
	got := taskResponse[apiTask](t, h, "/1", `{"version":1,"title":"保留清单"}`)
	if got.Title != "保留清单" || got.ListID != 2 {
		t.Fatal(got)
	}
	testutil.Request(t, h, "/api/tasks", `{"title":"不能新增","listId":2}`, 400)
	testutil.Request(t, h, "/api/tasks/2", `{"version":1,"listId":2}`, 400)
	if result := taskResponse[apiTask](t, h, "/1", `{"version":2,"listId":1}`); result.ListID != 1 {
		t.Fatal(result)
	}
}
