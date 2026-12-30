package backend

import (
	"fmt"
	"net/url"
	"testing"
	"time"
)

func TestLinksProjectBudgetReview(t *testing.T) {
	a := testApp(t)
	c, paired := calendarClients(t, a)
	project := c.linkCreate("project", "家庭装修")
	searchExec(t, a, `INSERT INTO finance_budgets(amount,info) VALUES(3400,'{"name":"专项预算","from":"2026-02-01"}')`)
	budget := c.links("?candidates=budget&finance=1", nil, 200).Items[0].Ref
	cmd := linkChange{Action: "link", RequestID: "budget", Ref: project, Target: budget, Finance: true}
	paired.links("", &cmd, 403)
	project = c.links("", &cmd, 200).Ref
	detail := linkDetail(project)
	if len(c.links(detail, nil, 200).Links) != 0 || len(paired.links(detail, nil, 200).Links) != 0 {
		t.Fatal("未显式请求的预算不应可见")
	}
	links := c.links(detail+"&finance=1", nil, 200).Links
	if len(links) != 1 || links[0].Ref != budget || links[0].Value != 3400 {
		t.Fatal(links)
	}
	c.linkWrite("delete", "delete", project, EntityRef{})
	linkRows(t, a, "SELECT count(*) FROM finance_budgets WHERE amount=3400", 1)
	linkRows(t, a, "SELECT count(*) FROM link_edges", 0)
}

func TestLinksCatalogDayAndPagination(t *testing.T) {
	a := testApp(t)
	c, _ := calendarClients(t, a)
	// 纽约夏令时首日仅 23 小时，不能按 UTC 日期或固定 24 小时筛选。
	searchExec(t, a, "INSERT OR REPLACE INTO prefs(key,value) VALUES('tasks.timezone','America/New_York')")
	start := time.Date(2024, 3, 10, 5, 0, 0, 0, time.UTC).Unix()
	end := start + 23*3600
	const name = "复核_%资料"
	searchExec(t, a, `WITH RECURSIVE seq(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM seq WHERE n<1000)
		INSERT INTO link_items SELECT printf('item-%04d',n),?,'inbox',?,'','quick','active','','',1,
		CASE n WHEN 1 THEN ? WHEN 2 THEN ? WHEN 3 THEN ? ELSE ? END,1,'{}' FROM seq`,
		c.instance, name, start-1, end, end-1, start)
	c.linkCreate("inbox", "复核其他资料")
	q := "?kind=inbox&q=" + url.QueryEscape(name)
	if got := c.links(q, nil, 200); got.Total != 1000 || len(got.Items) != 50 || !got.More {
		t.Fatalf("字面搜索或默认分页错误，共 %d 项，当前页 %d 项", got.Total, len(got.Items))
	}
	q += "&from=2024-03-10&to=2024-03-10&limit=100"
	seen := map[string]bool{}
	for offset := 0; offset < 998; offset += 100 {
		page := c.links(q+fmt.Sprintf("&offset=%d", offset), nil, 200)
		if page.Total != 998 || len(page.Items) != min(100, 998-offset) || page.More != (offset < 900) {
			t.Fatalf("偏移 %d 的总量或下一页标记不正确", offset)
		}
		for _, item := range page.Items {
			if item.Date != "2024-03-10" || seen[item.Ref.ID] {
				t.Fatalf("跨日或跨页重复的条目 %s", item.Ref.ID)
			}
			seen[item.Ref.ID] = true
		}
	}
	if !seen["item-0003"] || seen["item-0001"] || seen["item-0002"] {
		t.Fatal("当地零点的边界取值有误")
	}
	for _, query := range []string{"?limit=101", "?offset=-1", "?from=2024-03-10&to=2024-03-09", "?from=2025-02-29", "?limit=1&limit=2"} {
		c.links(query, nil, 400)
	}
}

func TestLinksEditConflictAndDeletedReplay(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	create := linkChange{Action: "create", RequestID: "project", Item: linkFields{Kind: "project", Title: "升级验证"}}
	ref := local.links("", &create, 200).Ref
	old := paired.links(linkDetail(ref), nil, 200).Item
	edit := linkChange{Action: "edit", RequestID: "same", Ref: ref, Item: old.linkFields}
	edit.Item.Title = "本机已保存"
	saved := local.links("", &edit, 200).Ref
	edit.Item.Title = "另一端旧稿"
	paired.links("", &edit, 409)
	current := paired.links(linkDetail(ref), nil, 200)
	if saved.Version != 2 || current.Item.Ref != saved || current.Item.Title != "本机已保存" || len(current.History) != 2 {
		t.Fatal("旧稿覆盖了另一端保存的版本")
	}
	linkRows(t, a, "SELECT count(*) FROM link_receipts", 2)
	edit.Ref = saved
	next := paired.links("", &edit, 200).Ref
	if next.Version != 3 || local.links(linkDetail(ref), nil, 200).Item.Title != edit.Item.Title {
		t.Fatal("核实版本后未保存另一端修改")
	}
	local.linkWrite("delete", "delete", next, EntityRef{})
	if replay := local.links("", &create, 200).Ref; replay != ref {
		t.Fatal("重放原创建请求时未返回最初回执")
	}
	paired.links(linkDetail(ref), nil, 404)
	linkRows(t, a, "SELECT count(*) FROM link_items", 0)
	linkRows(t, a, "SELECT count(*) FROM link_history", 0)
	linkRows(t, a, "SELECT count(*) FROM link_receipts", 4)
}

func TestLinksArchivedGoalProgressSnapshot(t *testing.T) {
	a := testApp(t)
	c, _ := calendarClients(t, a)
	goal := linkFields{Kind: "goal", Category: "quantity", Title: "本月交付", Start: "2024-02-01", End: "2024-02-29",
		linkOptions: linkOptions{Period: "month", Mode: "tasks", Total: 2}}
	g := c.links("", &linkChange{Action: "create", RequestID: "goal", Item: goal}, 200).Ref
	c.task("", calendarJSON{"requestId": "task", "title": "材料审阅"}, 200)
	task := c.links("?candidates=task", nil, 200).Items[0].Ref
	g = c.linkWrite("link", "attach", g, task)
	c.task("/"+task.ID, calendarJSON{"requestId": "finish", "version": task.Version, "status": "done"}, 200)
	g = c.linkWrite("archive", "archive", g, EntityRef{})
	searchExec(t, a, "UPDATE task_meta SET archived_at=unixepoch() WHERE record_id=?", task.ID)
	v := c.links(linkDetail(g), nil, 200)
	if len(v.Links) != 1 || !v.Links[0].Missing || v.Progress.Current != 0 || v.Progress.Total != 2 {
		t.Fatal("失效任务不应计入实时进度")
	}
	if len(v.History) != 3 || v.History[0].Action != "archive" || v.History[0].Current != 1 || v.History[0].Total != 2 {
		t.Fatal("归档时的进度快照应独立保留")
	}
	g = c.linkWrite("unlink", "detach", g, v.Links[0].Ref)
	g = c.linkWrite("restore", "restore", g, EntityRef{})
	if after := c.links(linkDetail(g), nil, 200); after.Item.Status != "active" || len(after.Links) != 0 || after.Progress.Current != 0 {
		t.Fatal("恢复时重新绑定了已解除的原件")
	}
	linkRows(t, a, "SELECT count(*) FROM task_meta WHERE archived_at IS NOT NULL", 1)
}
