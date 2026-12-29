package assistant

import (
	"context"
	"errors"
	"testing"

	"daybook/backend/internal/credentials"
	"daybook/backend/internal/notify"
)

func TestRestoreQQKeepsExplicitDisconnect(t *testing.T) {
	a := testApp(t)
	cfg := struct {
		notify.Config
		Assistant bool
	}{Config: notify.Config{AppID: "123", Target: "c2c", OpenID: "owner"}, Assistant: true}
	channel, err := credentials.Encode(cfg)
	if err != nil {
		t.Fatal(err)
	}
	bot, err := credentials.Encode(struct {
		AppID  string `json:"appId"`
		Secret string `json:"secret"`
	}{"123", "test-secret"})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := credentials.Encode(qqSession{Config: cfg.Config, Disabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.DB.Exec("INSERT INTO channels(kind,config) VALUES('qq',?)", channel); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{"qqAssistant": bot, "assistant.qq": saved} {
		if _, err = a.DB.Exec("INSERT INTO prefs(key,value) VALUES(?,?)", key, value); err != nil {
			t.Fatal(err)
		}
	}

	a.RestoreQQ()
	if status := a.qqStatus(); status.Status != "disconnected" || status.Target != "c2c" || status.Error != "" {
		t.Fatalf("explicitly disconnected QQ assistant was restored: %+v", status)
	}
}

func TestQQMessageUsesSharedAssistantAndDeduplicates(t *testing.T) {
	a := testApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.qq.running = ctx
	seedQQSession(t, a)
	replies := 0
	a.qqReply = func(_ context.Context, c notify.Config, id, text string) error {
		replies++
		if c.OpenID != "owner" || id != "qq-message" || text == "" {
			t.Fatal("QQ reply did not use the bound message")
		}
		return nil
	}
	msg := notify.QQMessage{ID: "qq-message", Target: "c2c", OpenID: "owner", Text: "/task review notes"}
	if err := a.consumeQQ(ctx, msg); err != nil {
		t.Fatal(err)
	}
	if err := a.consumeQQ(ctx, msg); err != nil {
		t.Fatal(err)
	}
	tasks, err := a.tasks()
	if err != nil || len(tasks) != 1 || tasks[0].Title != "review notes" || replies != 1 {
		t.Fatalf("task=%v replies=%d err=%v", tasks, replies, err)
	}
	state, err := a.readState()
	if err != nil || len(state.Logs) != 2 || state.Logs[0].Source != "qq" || state.Logs[1].Source != "qq" {
		t.Fatalf("QQ message was not shared with assistant history: %+v, %v", state.Logs, err)
	}
}

func TestQQReplyFailureDoesNotLoseAssistantRecord(t *testing.T) {
	a := testApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.qq.running = ctx
	seedQQSession(t, a)
	a.qqReply = func(context.Context, notify.Config, string, string) error { return errors.New("network") }
	if err := a.consumeQQ(ctx, notify.QQMessage{ID: "qq-failure", Target: "c2c", OpenID: "owner", Text: "/task durable"}); err != nil {
		t.Fatal(err)
	}
	tasks, err := a.tasks()
	if err != nil || len(tasks) != 1 || a.qq.problem == "" {
		t.Fatalf("task=%v status=%q err=%v", tasks, a.qq.problem, err)
	}
}

func seedQQSession(t *testing.T, a *Service) {
	t.Helper()
	bot, err := credentials.Encode(notify.Config{AppID: "123", Secret: "test-only"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.DB.Exec("INSERT INTO prefs(key,value) VALUES('qqAssistant',?)", bot); err != nil {
		t.Fatal(err)
	}
	saveQQTestBinding(t, a.DB, "owner")
	a.qq.session, err = a.loadQQSession()
	if err != nil {
		t.Fatal(err)
	}
}
