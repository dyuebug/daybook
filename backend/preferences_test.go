package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"daybook/backend/internal/agent"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

type personalResponse struct {
	Instance string
	Version  int64
	Items    map[string]personalValue
}

func personalClient(t *testing.T, a *App) func(personalChange, int) personalResponse {
	t.Helper()
	return func(c personalChange, status int) personalResponse {
		t.Helper()
		b, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		w := testutil.Request(t, a.routes(), "/api/preferences", string(b), status)
		var got personalResponse
		if err = json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
}

func TestPreferences09Lifecycle(t *testing.T) {
	a := testApp(t)
	call := personalClient(t, a)
	id := storage.Pref(a.db, "tasks.instance")
	testutil.Request(t, newApp(a.db, false).routes(), "/api/preferences", "", 403, "Authorization", "Bearer "+storage.Pref(a.db, "pair"))
	testutil.Request(t, a.routes(), "/api/preferences", "", 409, "X-Daybook-Instance", "other")
	testutil.Request(t, a.routes(), "/api/preferences", `{"body":"not a chat log"}`, 400)
	c := personalChange{Instance: id, Action: "save", Key: "drink", Value: "330", RequestID: "test-001"}
	call(c, 400)
	c.Confirm = true
	c.Instance = "other"
	call(c, 409)
	c.Instance = id
	for k, v := range map[string]string{"drink": "0", "meeting": "1441", "account": "-7", "work": "20:00-19:00", "habit:": "1", "project:x": "\n", "body": "hello"} {
		bad := c
		bad.Key, bad.Value = k, v
		call(bad, 400)
	}
	for range 3 {
		got := call(c, 200)
		if got.Instance != id || got.Version != 1 || got.Items["drink"] != (personalValue{"330", true}) {
			t.Fatal(got)
		}
	}
	c.Value = "200"
	call(c, 409)
	c.RequestID = "test-002"
	call(c, 409)
	c.Version = 1
	call(c, 200)
	c.Version, c.RequestID, c.Action, c.Value = 2, "test-003", "toggle", ""
	if got := call(c, 200).Items["drink"]; got.Enabled || got.Value != "200" {
		t.Fatal(got)
	}
	for i, kv := range [][2]string{{"meeting", "90"}, {"work", "08:30-18:00"}, {"project:周会", "产品周会"}} {
		c.Version, c.RequestID, c.Action, c.Key, c.Value = int64(3+i), fmt.Sprintf("test-00%d", i+4), "save", kv[0], kv[1]
		call(c, 200)
	}
	for scope, count := range map[string]int{"": 4, "water": 0, "task": 1, "event": 2, "ledger": 0} {
		w := testutil.Request(t, newApp(a.db, true).routes(), "/api/preferences?scope="+scope, "", 200)
		var got personalResponse
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Version != 6 || len(got.Items) != count {
			t.Fatalf("scope=%s %+v", scope, got)
		}
	}
	c.Version, c.RequestID, c.Action, c.Value = 6, "test-007", "delete", ""
	if len(call(c, 200).Items) != 3 {
		t.Fatal("delete")
	}
	c.Version, c.RequestID, c.Action, c.Key = 7, "test-008", "clear", ""
	if len(call(c, 200).Items) != 0 || storage.Pref(a.db, "tasks.instance") != id {
		t.Fatal("clear")
	}
}

func TestPreferences09HabitAlias(t *testing.T) {
	a := testApp(t)
	habit := testutil.Save(t, a.db, Record{Kind: "habit", Title: "英语听力", Date: "2024-01-01"})
	if _, err := a.db.Exec("UPDATE habit_goals SET unit='分钟',target=30000,record_type='duration'"); err != nil {
		t.Fatal(err)
	}
	c := personalChange{Instance: storage.Pref(a.db, "tasks.instance"), Confirm: true, Action: "save", Key: "habit:磨耳朵", Value: strconv.FormatInt(habit.ID, 10), RequestID: "test-001"}
	call := personalClient(t, a)
	call(c, 200)
	args := agent.Args{Title: "磨耳朵", Minutes: 30}
	s := wechatPrepared(t, a, "habit.check", args)
	if s.Args.Title != "英语听力" || s.Args.ID != habit.ID {
		t.Fatal(s)
	}
	wechatApply(t, a, s, "alias-check")
	agentCount(t, a, 1, "SELECT count(*) FROM habit_events WHERE amount=30000")
	c.Version, c.RequestID, c.Action, c.Value = 1, "test-002", "toggle", ""
	call(c, 200)
	_, err := a.prepareWechat(context.Background(), agent.PlanStep{Tool: "habit.check", Args: args}, time.Now())
	if !errors.Is(err, agent.ErrInput) {
		t.Fatal(err)
	}
	if _, err = a.db.Exec("UPDATE habit_meta SET archived_at=123"); err != nil {
		t.Fatal(err)
	}
	c.Version, c.RequestID = 2, "test-003"
	call(c, 400)
	c.Key, c.Action = "", "clear"
	call(c, 200)
	agentCount(t, a, 1, "SELECT count(*) FROM habit_events WHERE amount=30000")
}

func TestPreferences09AccountRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "personal.db")
	open := func() *App {
		db, err := storage.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		return newApp(db, true)
	}
	a := open()
	var row struct {
		Accounts []struct{ ID int64 }
	}
	w := testutil.Request(t, a.routes(), "/api/finance/choices", "", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &row); err != nil || len(row.Accounts) == 0 {
		t.Fatalf("account choices unavailable: %v", err)
	}
	c := personalChange{Instance: storage.Pref(a.db, "tasks.instance"), Confirm: true, Action: "save", Key: "account", Value: strconv.FormatInt(row.Accounts[0].ID, 10), RequestID: "test-001"}
	personalClient(t, a)(c, 200)
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	a = open()
	defer a.db.Close()
	got := personalClient(t, a)(c, 200)
	if got.Version != 1 || got.Items["account"] != (personalValue{c.Value, true}) {
		t.Fatal(got)
	}
	if _, err := a.db.Exec("UPDATE finance_accounts SET info=json_set(info,'$.archived',json('true')) WHERE id=?", row.Accounts[0].ID); err != nil {
		t.Fatal(err)
	}
	c.Action, c.Value, c.RequestID, c.Version = "toggle", "", "test-002", 1
	personalClient(t, a)(c, 200)
	c.RequestID, c.Version = "test-003", 2
	personalClient(t, a)(c, 400)
	agentCount(t, a, 0, "SELECT count(*) FROM finance_transactions")
}

func TestPreferences09WechatHabitReplay(t *testing.T) {
	a := testApp(t)
	habit := testutil.Save(t, a.db, Record{Kind: "habit", Title: "晨间阅读", Date: "2024-01-01"})
	if _, err := a.db.Exec("UPDATE habit_goals SET unit='分钟',target=30000,record_type='duration'"); err != nil {
		t.Fatal(err)
	}
	in := wxTestInput(a)
	personalClient(t, a)(personalChange{
		Instance: in.Instance, Confirm: true, Action: "save", Key: "habit:读书",
		Value: strconv.FormatInt(habit.ID, 10), RequestID: "habit-alias",
	}, 200)
	for range 3 {
		wxSend(t, a, in, "same-habit-message", "今天读书30分钟", "succeeded")
	}
	agentCount(t, a, 1, "SELECT count(*) FROM habit_events")
	agentCount(t, a, 1, fmt.Sprintf("SELECT count(*) FROM habit_events WHERE amount=30000 AND record_id=%d", habit.ID))
}

func TestPreferences09Rename(t *testing.T) {
	a := testApp(t)
	call := personalClient(t, a)
	c := personalChange{Instance: storage.Pref(a.db, "tasks.instance"), Confirm: true, Action: "save", Key: "project:前台", Value: "工作台", RequestID: "test-001"}
	call(c, 200)
	c.Version, c.Key, c.Value, c.RequestID = 1, "project:后端", "服务端", "test-002"
	call(c, 200)
	c.Version, c.PreviousKey, c.RequestID = 2, "project:前台", "test-003"
	call(c, 400)
	c.Key = "habit:前台"
	call(c, 400)
	c.Key, c.Value = "project:移动端", "手机端"
	for range 2 {
		got := call(c, 200)
		if got.Version != 3 || len(got.Items) != 2 || got.Items["project:后端"].Value != "服务端" || got.Items[c.Key].Value != "手机端" {
			t.Fatal(got)
		}
	}
}
