package backend

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

func linkRefTestTx(t *testing.T, a *App) *sql.Tx {
	t.Helper()
	tx, err := a.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	return tx
}

func TestLinkRefNativeDocuments(t *testing.T) {
	ctx := context.Background()
	a := testApp(t)
	c, _ := calendarClients(t, a)
	s := linkScope{Instance: c.instance, Local: true}
	if err := a.db.QueryRow("SELECT instance_id FROM kb_scope WHERE id=1").Scan(&s.KnowledgeInstance); err != nil {
		t.Fatal(err)
	}
	item := c.task("", calendarJSON{"requestId": "item", "title": "关联文档"}, 200)
	id := fmt.Sprint(item["id"])
	book := kbCall(t, c.handler, "books/save", kbPayload{"name": "资料"})
	doc := kbCall(t, c.handler, "documents/create", kbPayload{"bookId": book.ID, "title": "文档原件", "body": "禁止复制正文"})
	c.headers = []string{"X-KB-Instance", s.KnowledgeInstance}
	c.task("/"+id+"/documents", calendarJSON{"requestId": "link", "version": 1, "action": "link", "targetId": doc.ID, "targetInstance": s.KnowledgeInstance, "revision": doc.Revision}, 200)
	tx := linkRefTestTx(t, a)
	task := EntityRef{Kind: "task", Instance: s.Instance, ID: id}
	views, err := s.Native(ctx, tx, task)
	if err != nil || len(views) != 1 || views[0].Title != "文档原件" || views[0].Ref.ID != doc.ID || views[0].BookID != book.ID || views[0].Ref.KnowledgeInstance != s.KnowledgeInstance || strings.Contains(fmt.Sprint(views), "禁止复制正文") {
		t.Fatalf("文档关联 %+v %v", views, err)
	}
	ref := views[0].Ref
	reverse, err := s.Native(ctx, tx, ref)
	if err != nil || len(reverse) != 1 || reverse[0].Ref.ID != id || reverse[0].Ref.Version != 2 {
		t.Fatalf("反向关联 %+v %v", reverse, err)
	}
	docs, err := s.Candidates(ctx, tx, "document", "文档原件", "")
	if err != nil || len(docs) != 1 || docs[0].Ref != ref {
		t.Fatalf("文档候选 %+v %v", docs, err)
	}
	stale := task
	stale.Instance = "old"
	if _, err = s.Resolve(ctx, tx, stale); !errors.Is(err, calendar.ErrInstance) {
		t.Fatal(err)
	}
	stale = task
	stale.ID = "0" + task.ID
	if _, err = s.Resolve(ctx, tx, stale); !errors.Is(err, calendar.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err = tx.Exec("UPDATE kb_scope SET instance_id=? WHERE id=1", strings.Repeat("b", len(s.KnowledgeInstance))); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Resolve(ctx, tx, ref); !errors.Is(err, calendar.ErrInstance) {
		t.Fatal(err)
	}
	if views, err = s.Native(ctx, tx, task); err != nil || len(views) != 0 {
		t.Fatalf("恢复后误指向同编号文档 %+v %v", views, err)
	}
	if _, err = tx.Exec("UPDATE task_meta SET archived_at=unixepoch() WHERE record_id=?", id); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Resolve(ctx, tx, task); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestLinkRefOccurrenceAndFocus(t *testing.T) {
	ctx := context.Background()
	a := testApp(t)
	c, _ := calendarClients(t, a)
	s := linkScope{Instance: c.instance, Local: true}
	item := c.task("", calendarJSON{"requestId": "item", "title": "关联任务"}, 200)
	id := fmt.Sprint(item["id"])
	note := testutil.Save(t, a.db, Record{Kind: "note", Title: "周会纪要", Date: "2028-02-29"})
	event := calendarDay("ref-event", "1")
	event["rule"] = calendarJSON{"frequency": "daily", "count": 3}
	eid := c.create("events/create", event)
	const key = "2028-02-29"
	searchExec(t, a, "INSERT INTO calendar_event_relations VALUES(?,?,'note',?,?)", eid, key, c.instance, note.ID)
	searchExec(t, a, `INSERT INTO focus_sessions(task_id,title,mode,planned,elapsed,started_at,ended_at,state) VALUES
 (?1,'复盘','countup',0,120,100,220,'finished'),(?1,'休息','short',60,60,300,360,'finished'),(?1,'中止','countup',0,30,400,430,'discarded')`, id)
	searchExec(t, a, `INSERT INTO focus_event_links SELECT id,?,? FROM focus_sessions WHERE title='复盘'`, eid, key)
	tx := linkRefTestTx(t, a)
	eventRef := EntityRef{Kind: "event", Instance: s.Instance, ID: eid, OccurrenceID: key}
	v, err := s.Resolve(ctx, tx, eventRef)
	if err != nil || v.Ref.Version != 1 || v.Date != key || !strings.HasSuffix(v.Route, "/"+eid+"/"+key) {
		t.Fatal(v, err)
	}
	events, err := s.Candidates(ctx, tx, "event", "中文", key)
	if err != nil || len(events) != 2 || events[0].Ref.OccurrenceID == events[1].Ref.OccurrenceID {
		t.Fatal(events, err)
	}
	views, err := s.Native(ctx, tx, eventRef)
	if err != nil || len(views) != 2 || views[0].Title != "周会纪要" || views[1].Value != 120 {
		t.Fatal(views, err)
	}
	for _, view := range views {
		reverse, err := s.Native(ctx, tx, view.Ref)
		if err != nil || len(reverse) == 0 || reverse[len(reverse)-1].Ref != v.Ref {
			t.Fatal(reverse, err)
		}
	}
	task := EntityRef{Kind: "task", Instance: s.Instance, ID: id}
	seconds, err := s.FocusSeconds(ctx, tx, []EntityRef{task, eventRef, views[1].Ref})
	if err != nil || seconds != 120 {
		t.Fatal(seconds, err)
	}
	other := eventRef
	other.OccurrenceID = "2028-03-01"
	if views, err = s.Native(ctx, tx, other); err != nil || len(views) != 0 {
		t.Fatal(views, err)
	}
	other.OccurrenceID = "2028-03-02"
	if _, err = s.Resolve(ctx, tx, other); !errors.Is(err, calendar.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = tx.Exec("UPDATE focus_sessions SET deleted_at=unixepoch() WHERE title='复盘'"); err != nil {
		t.Fatal(err)
	}
	if seconds, err = s.FocusSeconds(ctx, tx, []EntityRef{task, eventRef}); err != nil || seconds != 0 {
		t.Fatal(seconds, err)
	}
	if _, err = tx.Exec("DELETE FROM records WHERE id=?", note.ID); err != nil {
		t.Fatal(err)
	}
	if views, err = s.Native(ctx, tx, eventRef); err != nil || len(views) != 0 {
		t.Fatal(views, err)
	}
}

func TestLinkRefFinance(t *testing.T) {
	ctx := context.Background()
	a := testApp(t)
	c, _ := calendarClients(t, a)
	s := linkScope{Instance: c.instance, Local: true, Finance: true}
	testutil.Save(t, a.db, Record{Kind: "expense", Title: "费用", Date: discoverDay, Amount: 19.87})
	searchExec(t, a, `INSERT INTO finance_budgets(amount,info) VALUES(3400,'{"name":"专项预算","from":"2026-02-01"}')`)
	searchExec(t, a, `INSERT INTO finance_goals(name,target,start,due,icon,note,status,request) VALUES('旅行',5000,'2025-01-01','2028-01-01','','','active','goal')`)
	searchExec(t, a, `INSERT INTO finance_savings(goal,account,day,kind,delta,note,request) SELECT g.id,a.id,'2024-02-01','initial',2000,'','saved' FROM finance_goals g,finance_accounts a LIMIT 1`)
	searchExec(t, a, `INSERT INTO finance_savings(goal,account,day,kind,delta,note,request) SELECT g.id,a.id,'9998-02-01','deposit',300,'','future' FROM finance_goals g,finance_accounts a LIMIT 1`)
	tx := linkRefTestTx(t, a)
	for kind, amount := range map[string]int64{"transaction": 1987, "budget": 3400, "saving": 2000} {
		views, err := s.Candidates(ctx, tx, kind, "", "")
		if err != nil || len(views) != 1 || views[0].Value != amount {
			t.Fatalf("%s %+v %v", kind, views, err)
		}
		ref := views[0].Ref
		if v, err := s.Resolve(ctx, tx, ref); err != nil || v != views[0] {
			t.Fatal(v, err)
		}
		for _, denied := range []linkScope{{Instance: s.Instance, Local: true}, {Instance: s.Instance, Finance: true}} {
			if _, err = denied.Resolve(ctx, tx, ref); !errors.Is(err, calendar.ErrForbidden) {
				t.Fatal(err)
			}
		}
	}
	if _, err := tx.Exec("UPDATE finance_books SET settings=json_set(settings,'$.privacy',json('true'))"); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"transaction", "budget", "saving"} {
		if _, err := s.Candidates(ctx, tx, kind, "", ""); !errors.Is(err, calendar.ErrForbidden) {
			t.Fatal(err)
		}
	}
}

func TestLinkRefHabitProgress(t *testing.T) {
	ctx := context.Background()
	a := testApp(t)
	c, _ := calendarClients(t, a)
	s := linkScope{Instance: c.instance, Local: true}
	loc, err := tasks.Location(a.db)
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().In(loc).AddDate(0, 0, -1).Format(time.DateOnly)
	item := c.task("/habits", calendarJSON{"requestId": "h", "action": "create", "habit": calendarJSON{"name": "阅读", "startDate": day, "goal": calendarJSON{"kind": "daily", "target": 1}}}, 200)
	c.task("/habits", calendarJSON{"action": "check", "id": item["id"], "date": day, "version": 1, "requestId": "h1", "amount": 1}, 200)
	tx := linkRefTestTx(t, a)
	views, err := s.Candidates(ctx, tx, "habit", "阅读", "")
	if err != nil || len(views) != 1 {
		t.Fatal(views, err)
	}
	refs := []EntityRef{views[0].Ref, views[0].Ref}
	if count, err := s.HabitProgress(ctx, tx, refs, day, day); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
