package backend

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"daybook/backend/internal/testutil"
)

type linkReply struct {
	Instance string
	Ref      EntityRef
	Item     linkItem
	View     RefView
	Items    []RefView
	Links    []linkRelated
	Progress linkProgress
	Total    int
	More     bool
	History  []struct {
		Action, Memo   string
		Current, Total int64
	}
}

func (c calendarClient) links(query string, cmd *linkChange, status int) linkReply {
	c.t.Helper()
	body := ""
	if cmd != nil {
		change := *cmd
		if change.Instance == "" {
			change.Instance = c.instance
		}
		b, err := json.Marshal(change)
		if err != nil {
			c.t.Fatal(err)
		}
		body = string(b)
	}
	headers := append([]string{"X-Daybook-Instance", c.instance}, c.headers...)
	w := testutil.Request(c.t, c.handler, "/api/links"+query, body, status, headers...)
	var out linkReply
	if status == 200 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Instance != c.instance || w.Header().Get("Cache-Control") != "no-store" {
			c.t.Fatalf("无效响应 %v", err)
		}
	}
	return out
}
func (c calendarClient) linkWrite(action, request string, ref, target EntityRef) EntityRef {
	c.t.Helper()
	return c.links("", &linkChange{Action: action, RequestID: request, Ref: ref, Target: target}, 200).Ref
}
func (c calendarClient) linkCreate(kind, title string) EntityRef {
	c.t.Helper()
	return c.links("", &linkChange{Action: "create", RequestID: "create-" + kind, Item: linkFields{Kind: kind, Title: title}}, 200).Ref
}
func linkQuery(r EntityRef) string {
	b, _ := json.Marshal(r)
	return "?ref=" + url.QueryEscape(string(b))
}
func linkDetail(r EntityRef) string { return "?kind=" + r.Kind + "&id=" + url.QueryEscape(r.ID) }
func linkRows(t *testing.T, a *App, query string, want int) {
	t.Helper()
	var n int
	if err := a.db.QueryRow(query).Scan(&n); err != nil || n != want {
		t.Fatalf("%s = %d, want %d (%v)", query, n, want, err)
	}
}

func TestLinksProjectLifecycle(t *testing.T) {
	a := testApp(t)
	c, paired := calendarClients(t, a)
	testutil.Request(t, paired.handler, "/api/links?kind=project", "", 401)
	stale := c
	stale.instance = "other"
	stale.links("?kind=project", nil, 409)
	create := linkChange{Action: "create", RequestID: "project-1", Item: linkFields{Kind: "project", Title: "项目复盘", Status: "paused", linkOptions: linkOptions{Milestones: []linkMilestone{{Title: "规划", Done: true}, {Title: "验收"}}}}}
	p := c.links("", &create, 200).Ref
	if p.Kind != "project" || p.ID == "" || p.Version != 1 || p != c.links("", &create, 200).Ref {
		t.Fatal("创建重放未保持原身份")
	}
	create.Item.Title = "其他内容"
	c.links("", &create, 409)
	create.Instance = "other"
	c.links("", &create, 409)
	linkRows(t, a, "SELECT count(*) FROM link_receipts", 1)
	if v := paired.links(linkDetail(p), nil, 200); v.Progress.Mode != "milestones" || v.Progress.Current != 1 || v.Progress.Total != 2 {
		t.Fatal(v.Progress)
	}
	for j := range 2 {
		c.task("", calendarJSON{"requestId": fmt.Sprint("task", j), "title": "同名任务"}, 200)
	}
	tasks := c.links("?candidates=task&q="+url.QueryEscape("同名任务"), nil, 200).Items
	if len(tasks) != 2 || tasks[0].Ref.ID == tasks[1].Ref.ID {
		t.Fatalf("同名任务被合并 %+v", tasks)
	}
	task := tasks[0].Ref
	old := p
	p = c.linkWrite("link", "link-1", p, task)
	if p.Version != 2 || p != c.linkWrite("link", "link-1", old, task) {
		t.Fatal("重放不应递增版本")
	}
	c.links("", &linkChange{Action: "link", RequestID: "stale", Ref: old, Target: tasks[1].Ref}, 409)
	invalid := tasks[1].Ref
	invalid.Instance = "other"
	c.links("", &linkChange{Action: "link", RequestID: "foreign", Ref: p, Target: invalid}, 409)
	c.linkWrite("link", "reverse", task, p)
	linkRows(t, a, "SELECT count(*) FROM link_edges", 1)
	p = c.linkWrite("link", "link-2", p, tasks[1].Ref)
	c.task("/"+task.ID, calendarJSON{"requestId": "finish", "version": task.Version, "status": "done"}, 200)
	c.links("", &linkChange{Action: "unlink", RequestID: "stale-target", Ref: p, Target: task}, 409)
	detail := c.links(linkDetail(p), nil, 200)
	if len(detail.Links) != 2 || detail.Progress.Mode != "tasks" || detail.Progress.Total != 2 || detail.Progress.Current != 1 || len(detail.History) != 3 {
		t.Fatal(detail)
	}
	note := testutil.Save(t, a.db, Record{Kind: "note", Title: "周会纪要", Date: "2028-02-28"})
	n := c.links("?candidates=note", nil, 200).Items[0].Ref
	if n.ID != fmt.Sprint(note.ID) {
		t.Fatal(n)
	}
	task = c.links(linkQuery(task), nil, 200).View.Ref
	c.linkWrite("link", "task-note", task, n)
	c.linkWrite("link", "note-task", n, task)
	if v := c.links(linkQuery(n), nil, 200); len(v.Links) != 1 || v.Links[0].Ref != task {
		t.Fatal(v.Links)
	}
	p = c.linkWrite("link", "project-note", p, n)
	p = c.linkWrite("archive", "archive", p, EntityRef{})
	if c.links("?kind=project", nil, 200).Total != 0 || c.links("?kind=project&archived=1", nil, 200).Total != 1 {
		t.Fatal("归档列表不正确")
	}
	tag := c.linkCreate("tag", "归档测试")
	c.links("", &linkChange{Action: "link", RequestID: "reverse-archived", Ref: tag, Target: p}, 400)
	c.links("", &linkChange{Action: "link", RequestID: "archived", Ref: p, Target: tag}, 400)
	p = c.linkWrite("restore", "restore", p, EntityRef{})
	if c.links(linkDetail(p), nil, 200).Item.Status != "paused" {
		t.Fatal("未保留归档前状态")
	}
	c.linkWrite("delete", "remove", p, EntityRef{})
	c.links(linkDetail(p), nil, 404)
	linkRows(t, a, "SELECT count(*) FROM records WHERE kind IN ('task','note')", 3)
	linkRows(t, a, "SELECT count(*) FROM link_edges", 1)
	if v := c.links(linkQuery(task), nil, 200); len(v.Links) != 1 || v.Links[0].Ref != n {
		t.Fatal(v.Links)
	}
}

func TestLinksGoalProgressAndReview(t *testing.T) {
	a := testApp(t)
	c, _ := calendarClients(t, a)
	cmd := linkChange{Action: "create", RequestID: "goal", Item: linkFields{Kind: "goal", Title: "季度目标", Start: "2028-01-01", End: "2028-03-30", Category: "quantity", linkOptions: linkOptions{Period: "quarter", Mode: "projects", Total: 3}}}
	c.links("", &cmd, 400)
	cmd.Item.End = "2028-03-31"
	g := c.links("", &cmd, 200).Ref
	p := c.linkCreate("project", "交付")
	g = c.linkWrite("link", "goal-project", g, p)
	if v := c.links(linkDetail(g), nil, 200); v.Progress.Total != 3 || v.Progress.Current != 0 {
		t.Fatal(v)
	}
	item := c.links(linkDetail(p), nil, 200).Item
	item.Status = "done"
	edit := linkChange{Action: "edit", RequestID: "complete", Ref: item.Ref, Item: item.linkFields}
	p = c.links("", &edit, 200).Ref
	review := linkChange{Action: "review", RequestID: "review", Ref: g, Memo: "本季完成一个"}
	g = c.links("", &review, 200).Ref
	if g != c.links("", &review, 200).Ref {
		t.Fatal("复盘重放失败")
	}
	c.linkWrite("delete", "project-remove", p, EntityRef{})
	v := c.links(linkDetail(g), nil, 200)
	if v.Progress.Current != 0 || len(v.History) != 3 || v.History[0].Action != "review" || v.History[0].Memo != review.Memo || v.History[0].Current != 1 || v.History[0].Total != 3 {
		t.Fatal("复盘快照不应随关联变化", v)
	}
	cmd.Item.Mode = "manual"
	cmd.Item.Current = 2
	cmd.Action = "edit"
	cmd.RequestID = "manual"
	cmd.Ref = g
	g = c.links("", &cmd, 200).Ref
	if v := c.links(linkDetail(g), nil, 200); v.Progress.Current != 2 || v.Progress.Mode != "manual" {
		t.Fatal(v)
	}
}

func TestLinksGoalHealthProjection(t *testing.T) {
	a := testApp(t)
	c, _ := calendarClients(t, a)
	const day = "2024-02-29"
	habit := c.task("/habits", calendarJSON{"requestId": "water-habit", "action": "create", "habit": calendarJSON{
		"name": "补水", "startDate": day, "step": 250, "goal": calendarJSON{"kind": "daily", "recordType": "quantity", "unit": "mL", "target": 600},
	}}, 200)
	c.task("/habits", calendarJSON{"requestId": "link-water", "action": "link", "id": habit["id"], "version": 1, "metric": "water", "mode": "sum", "validFrom": day}, 200)
	h := c.links("?candidates=habit", nil, 200).Items[0].Ref
	g := c.links("", &linkChange{Action: "create", RequestID: "water-goal", Item: linkFields{
		Kind: "goal", Title: "饮水达标天数", Start: day, End: day, Category: "quantity",
		linkOptions: linkOptions{Period: "custom", Mode: "habits", Total: 1},
	}}, 200).Ref
	g = c.linkWrite("link", "goal-habit", g, h)
	check := func(want int64) {
		t.Helper()
		p := c.links(linkDetail(g), nil, 200).Progress
		if p.Current != want || p.Total != 1 {
			t.Fatalf("期望 %d 个达标日，实际 %+v", want, p)
		}
	}
	health := func(key string, fields calendarJSON) calendarJSON {
		t.Helper()
		fields["instance"], fields["requestId"] = c.instance, key
		body, _ := json.Marshal(fields)
		resp := testutil.Request(t, c.handler, "/api/health", string(body), 200, c.headers...)
		var result calendarJSON
		if err := json.Unmarshal(resp.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := health("cup", calendarJSON{"action": "drink", "amount": 250, "date": day})
	check(0)
	for range 2 {
		health("mug", calendarJSON{"action": "drink", "amount": 350, "date": day})
		check(1)
	}
	linkRows(t, a, "SELECT count(*) FROM health_details WHERE metric='water'", 2)
	deleted := health("remove", calendarJSON{"action": "delete", "id": first["id"], "version": 1})
	check(0)
	health("recover", calendarJSON{"action": "restore", "id": first["id"], "version": deleted["version"]})
	check(1)
}

func TestLinksMergeTags(t *testing.T) {
	a := testApp(t)
	c, _ := calendarClients(t, a)
	source := c.linkCreate("tag", "工作")
	cmd := linkChange{Action: "create", RequestID: "tag-other", Item: linkFields{Kind: "tag", Title: "工作"}}
	c.links("", &cmd, 409)
	cmd.Item.Title = "开发"
	cmd.Item.Color = "#336699"
	target := c.links("", &cmd, 200).Ref
	cmd.Action = "edit"
	cmd.Ref = target
	cmd.Item.Title = "研发"
	cmd.RequestID = "tag-rename"
	target = c.links("", &cmd, 200).Ref
	for _, title := range []string{"资料", "记录"} {
		testutil.Save(t, a.db, Record{Kind: "note", Title: title, Date: "2028-02-28"})
	}
	notes := c.links("?candidates=note", nil, 200).Items
	source = c.linkWrite("link", "a", source, notes[0].Ref)
	source = c.linkWrite("link", "b", source, notes[1].Ref)
	target = c.linkWrite("link", "c", target, notes[0].Ref)
	result := c.linkWrite("merge", "merge", source, target)
	if result.ID != target.ID || result.Version != target.Version+1 || result != c.linkWrite("merge", "merge", source, target) {
		t.Fatal(result)
	}
	c.links(linkDetail(source), nil, 404)
	if v := c.links(linkDetail(target), nil, 200); v.Item.Title != "研发" || v.Item.Color != "#336699" || len(v.Links) != 2 {
		t.Fatal(v)
	}
	linkRows(t, a, "SELECT count(*) FROM link_edges", 2)
	searchExec(t, a, "DELETE FROM records WHERE kind='note'")
	if v := c.links(linkDetail(target), nil, 200); len(v.Links) != 2 || !v.Links[0].Missing || !v.Links[1].Missing {
		t.Fatal(v)
	}
	c.links(linkQuery(notes[0].Ref), nil, 404)
}

func TestLinksFinancePermissions(t *testing.T) {
	a := testApp(t)
	c, paired := calendarClients(t, a)
	p := c.linkCreate("project", "预算")
	testutil.Save(t, a.db, Record{Kind: "expense", Title: "本机私有账单", Date: discoverDay, Amount: 21.15})
	c.links("?candidates=transaction", nil, 403)
	paired.links("?candidates=transaction&finance=1", nil, 403)
	tx := c.links("?candidates=transaction&finance=1", nil, 200).Items[0]
	if tx.Value != 2115 {
		t.Fatal(tx)
	}
	cmd := linkChange{Action: "link", RequestID: "bill", Ref: p, Target: tx.Ref}
	c.links("", &cmd, 403)
	cmd.Finance = true
	paired.links("", &cmd, 403)
	p = c.links("", &cmd, 200).Ref
	detail := linkDetail(p)
	if len(c.links(detail, nil, 200).Links) != 0 || len(paired.links(detail, nil, 200).Links) != 0 || len(c.links(detail+"&finance=1", nil, 200).Links) != 1 {
		t.Fatal("财务关联未按显式授权过滤")
	}
	cmd = linkChange{Action: "create", RequestID: "money", Finance: true, Item: linkFields{Kind: "goal", Title: "金额目标", Start: "2028-01-01", End: "2028-12-31", Category: "money", linkOptions: linkOptions{Period: "year", Mode: "savings", Total: 5000}}}
	g := c.links("", &cmd, 200).Ref
	c.links(linkDetail(g), nil, 403)
	paired.links(linkDetail(g)+"&finance=1", nil, 403)
	if c.links("?kind=goal", nil, 200).Total != 0 {
		t.Fatal("金额目标泄漏")
	}
	searchExec(t, a, `INSERT INTO finance_goals(name,target,start,due,icon,note,status,request) VALUES('旅行',5000,'2025-01-01','2028-01-01','','','active','goal')`)
	searchExec(t, a, `INSERT INTO finance_savings(goal,account,day,kind,delta,note,request) SELECT g.id,a.id,'2024-02-01','initial',2000,'','saved' FROM finance_goals g,finance_accounts a LIMIT 1`)
	saving := c.links("?candidates=saving&finance=1", nil, 200).Items[0].Ref
	g = c.links("", &linkChange{Action: "link", RequestID: "saving", Finance: true, Ref: g, Target: saving}, 200).Ref
	if v := c.links(linkDetail(g)+"&finance=1", nil, 200); v.Progress.Current != 2000 || v.Progress.Total != 5000 {
		t.Fatal(v.Progress)
	}
	searchExec(t, a, "UPDATE finance_books SET settings=json_set(settings,'$.privacy',json('true'))")
	c.links(linkQuery(tx.Ref)+"&finance=1", nil, 403)
	c.links(linkDetail(g)+"&finance=1", nil, 403)
	c.linkWrite("delete", "delete", p, EntityRef{})
	linkRows(t, a, "SELECT count(*) FROM finance_transactions WHERE deleted=0", 1)
}

func TestLinksKnowledgeScope(t *testing.T) {
	a := testApp(t)
	a.assets = filepath.Join(t.TempDir(), "assets")
	if err := os.Mkdir(a.assets, 0700); err != nil {
		t.Fatal(err)
	}
	c, _ := calendarClients(t, a)
	p := c.linkCreate("project", "资料")
	book := kbCall(t, c.handler, "books/save", kbPayload{"name": "资料"})
	doc := kbCall(t, c.handler, "documents/create", kbPayload{"bookId": book.ID, "title": "私有文档", "body": "不可透传正文"})
	var kb string
	if err := a.db.QueryRow("SELECT instance_id FROM kb_scope WHERE id=1").Scan(&kb); err != nil {
		t.Fatal(err)
	}
	c.links("?candidates=document&knowledge=1", nil, 409)
	c.headers = []string{"X-KB-Instance", kb}
	v := c.links("?candidates=document&knowledge=1", nil, 200).Items[0]
	if v.Ref.ID != doc.ID || v.Ref.KnowledgeInstance != kb {
		t.Fatal(v)
	}
	cmd := linkChange{Action: "link", RequestID: "document", Ref: p, Target: v.Ref, Knowledge: true}
	p = c.links("", &cmd, 200).Ref
	if len(c.links(linkDetail(p), nil, 200).Links) != 0 || len(c.links(linkDetail(p)+"&knowledge=1", nil, 200).Links) != 1 {
		t.Fatal("知识库范围错误")
	}
	const base = "/api/knowledge/backups/"
	call := func(action string, body kbPayload, out any) {
		t.Helper()
		w := testutil.Request(t, c.handler, base+action, kbJSON(t, body), 200, c.headers...)
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	var backup struct{ ID string }
	var preview struct{ Token string }
	var restore struct{ Restored bool }
	call("create", kbPayload{"note": "项目关联恢复测试"}, &backup)
	call("preview", kbPayload{"id": backup.ID}, &preview)
	call("restore", kbPayload{"id": backup.ID, "token": preview.Token, "confirm": "恢复知识库"}, &restore)
	next := testutil.Request(t, c.handler, "/api/knowledge/backups", "", 200).Header().Get("X-KB-Instance")
	if !restore.Restored || next == "" || next == kb {
		t.Fatal("知识库未实际恢复或未轮换实例")
	}
	c.links(linkQuery(v.Ref)+"&knowledge=1", nil, 409)
	c.headers = []string{"X-KB-Instance", next}
	c.links(linkQuery(v.Ref)+"&knowledge=1", nil, 409)
	d := c.links(linkDetail(p)+"&knowledge=1", nil, 200)
	if len(d.Links) != 1 || !d.Links[0].Missing || d.Links[0].Title == v.Title {
		t.Fatal("恢复后旧编号不能重指到新文档", d)
	}
	cmd.Action = "unlink"
	cmd.RequestID = "unlink"
	cmd.Ref = p
	p = c.links("", &cmd, 200).Ref
	fresh := c.links("?candidates=document&knowledge=1", nil, 200).Items[0]
	if fresh.Ref.ID != v.Ref.ID || fresh.Ref.KnowledgeInstance != next {
		t.Fatal("恢复后的文档不可见")
	}
	p = c.links("", &linkChange{Action: "link", RequestID: "relink", Knowledge: true, Ref: p, Target: fresh.Ref}, 200).Ref
	if got := c.links(linkDetail(p)+"&knowledge=1", nil, 200); len(got.Links) != 1 || got.Links[0].Missing {
		t.Fatal(got)
	}
	c.linkWrite("delete", "delete", p, EntityRef{})
	linkRows(t, a, "SELECT count(*) FROM kb_documents", 1)
}

func TestLinksRemovedOccurrence(t *testing.T) {
	a := testApp(t)
	c, _ := calendarClients(t, a)
	p := c.linkCreate("project", "重复日程")
	id := c.create("events/create", calendarDay("event", "1"))
	r := EntityRef{Kind: "event", ID: id, Instance: c.instance, Version: 1, OccurrenceID: "single"}
	p = c.linkWrite("link", "attach", p, r)
	event := calendarDay("repeat", "1")
	event["id"], event["version"], event["rule"] = id, 1, calendarJSON{"frequency": "daily", "count": 3}
	c.request("events/update", event, 200)
	d := c.links(linkDetail(p), nil, 200)
	if len(d.Links) != 1 || !d.Links[0].Missing {
		t.Fatal("无效原键不得匹配相邻日程", d.Links)
	}
	r.OccurrenceID = "2028-02-29"
	r.Version = 2
	p = c.linkWrite("link", "attach2", p, r)
	c.request("events/delete", calendarJSON{"requestId": "cancel", "id": id, "version": 2, "occurrenceId": r.OccurrenceID, "scope": "one"}, 200)
	d = c.links(linkDetail(p), nil, 200)
	if len(d.Links) != 2 || !d.Links[0].Missing || !d.Links[1].Missing {
		t.Fatal(d.Links)
	}
}

func TestLinksInboxReplayAndRollback(t *testing.T) {
	a := testApp(t)
	c, _ := calendarClients(t, a)
	create := linkChange{Action: "create", RequestID: "inbox-1", Item: linkFields{Kind: "inbox", Title: "会议准备", Description: "复核会议资料", Category: "idea"}}
	ref := c.links("", &create, 200).Ref
	// 模拟已创建任务、归档源时回执持久化失败。重试两步必须保留原身份。
	request := "inbox-" + ref.ID + "-1-task"
	makeTask := func() string {
		t.Helper()
		result := c.task("", calendarJSON{"requestId": request, "title": create.Item.Title}, 200)
		return fmt.Sprint(result["id"])
	}
	id := makeTask()
	archive := linkChange{Action: "archive", RequestID: request + "-archive", Ref: ref}
	searchExec(t, a, `CREATE TRIGGER fail_receipt BEFORE INSERT ON link_receipts BEGIN SELECT RAISE(ABORT,'fixture'); END`)
	c.links("", &archive, 500)
	item := c.links(linkDetail(ref), nil, 200)
	if item.Item.Ref != ref || item.Item.Status != "active" || item.Item.Description != create.Item.Description || len(item.History) != 1 {
		t.Fatal("归档失败后应保留源条目及其版本", item)
	}
	linkRows(t, a, "SELECT count(*) FROM link_receipts", 1)
	searchExec(t, a, "DROP TRIGGER fail_receipt")
	if id != makeTask() {
		t.Fatal("重复创建了任务")
	}
	saved := c.links("", &archive, 200).Ref
	if saved.Version != ref.Version+1 || saved != c.links("", &archive, 200).Ref {
		t.Fatal("归档重放失败")
	}
	linkRows(t, a, "SELECT count(*) FROM records WHERE kind='task'", 1)
	linkRows(t, a, "SELECT count(*) FROM link_receipts", 2)
	linkRows(t, a, "SELECT count(*) FROM link_history", 2)
	restored := c.linkWrite("restore", "restore", saved, EntityRef{})
	p := c.linkCreate("project", "会议")
	p = c.linkWrite("link", "project-inbox", p, restored)
	tagged := c.links(linkDetail(restored), nil, 200)
	if len(tagged.Links) != 1 || tagged.Links[0].Ref != p || tagged.Item.Description != create.Item.Description {
		t.Fatal("项目引用不应清除源条目", tagged)
	}
	c.linkWrite("delete", "delete", p, EntityRef{})
	if after := c.links(linkDetail(restored), nil, 200); len(after.Links) != 0 || after.Item.Description != create.Item.Description {
		t.Fatal(after)
	}
}

func TestLinksConcurrentCreate(t *testing.T) {
	a := testApp(t)
	c, _ := calendarClients(t, a)
	cmd := linkChange{Instance: c.instance, Action: "create", RequestID: "concurrent", Item: linkFields{Kind: "project", Title: "并行重试"}}
	type result struct {
		out any
		err error
	}
	results := make(chan result, 5)
	start := make(chan struct{})
	for range cap(results) {
		go func() {
			<-start
			out, err := a.linksRequest(t.Context(), linkScope{Local: true, Instance: c.instance}, nil, cmd, true)
			results <- result{out, err}
		}()
	}
	close(start)
	var first EntityRef
	for range cap(results) {
		r := <-results
		if r.err != nil {
			t.Error(r.err)
			continue
		}
		ref := r.out.(map[string]any)["ref"].(EntityRef)
		if first.ID == "" {
			first = ref
		}
		if ref != first || ref.Version != 1 {
			t.Error("并发重试返回不同对象", ref)
		}
	}
	linkRows(t, a, "SELECT count(*) FROM link_items", 1)
	linkRows(t, a, "SELECT count(*) FROM link_receipts", 1)
	linkRows(t, a, "SELECT count(*) FROM link_history", 1)
}
