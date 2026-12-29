package assistant

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"daybook/backend/internal/credentials"
	"daybook/backend/internal/notify"
	"daybook/backend/internal/reminders"
	"daybook/backend/internal/testutil"
)

// 仅模拟网关的连接与退出，不发送真实消息。记录绑定结果时使用与正式渠道相同的编码。
type qqTestConnection struct {
	owner string
	ctx   context.Context
}

func simulatedQQ(t *testing.T, db *sql.DB) (*Service, func(string) qqTestConnection) {
	t.Helper()
	a := &Service{DB: db}
	connections := make(chan qqTestConnection, 2)
	a.qq.receive = func(ctx context.Context, c notify.Config, _ func(), _ func(notify.QQMessage) error) error {
		select {
		case connections <- qqTestConnection{c.OpenID, ctx}:
		case <-ctx.Done():
		}
		<-ctx.Done()
		return ctx.Err()
	}
	t.Cleanup(a.StopQQ)
	return a, func(want string) qqTestConnection {
		t.Helper()
		select {
		case conn := <-connections:
			if conn.owner != want || conn.ctx.Err() != nil || a.qqStatus().Status != "connected" {
				t.Fatal("模拟网关未指向预期绑定")
			}
			return conn
		case <-time.After(3 * time.Second):
			t.Fatal("模拟网关未连接")
			return qqTestConnection{}
		}
	}
}

func saveQQTestBinding(t *testing.T, db *sql.DB, owner string) {
	t.Helper()
	channel, err := credentials.Encode(struct {
		notify.Config
		Assistant bool `json:"assistant"`
	}{notify.Config{AppID: "123", Target: "c2c", OpenID: owner}, true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT OR REPLACE INTO channels(kind,config) VALUES('qq',?)", channel); err != nil {
		t.Fatal(err)
	}
}

func TestQQBindingLifecycle(t *testing.T) {
	for _, action := range []string{"unbind", "stop", "rebind", "reconnect"} {
		t.Run(action, func(t *testing.T) {
			db := testutil.Open(t)
			bot, err := credentials.Encode(notify.Config{AppID: "123", Secret: "test-only"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec("INSERT INTO prefs(key,value) VALUES('qqAssistant',?)", bot); err != nil {
				t.Fatal(err)
			}
			saveQQTestBinding(t, db, "first")
			a, connected := simulatedQQ(t, db)
			a.RestoreQQ()
			old := connected("first")
			settings := reminders.New(db)
			settings.QQBindingChanged = a.RefreshQQBinding
			if action == "stop" {
				assistantRequest(t, a, `{"action":"qq-disconnect"}`)
				if old.ctx.Err() == nil || a.qqStatus().Status != "disconnected" {
					t.Fatal("显式停用未取消连接")
				}
				s, err := a.loadQQSession()
				if err != nil || !s.Disabled || s.Config.OpenID != "first" {
					t.Fatal("显式停用应保留通知渠道并持久化停用状态")
				}
			} else {
				testutil.Request(t, settings, "/api/settings", `{"action":"disconnect","kind":"qq"}`, 200)
				if s, err := a.loadQQSession(); err != nil || s.Config.AppID != "" {
					t.Fatal("通知解绑未清除渠道")
				}
				if action != "unbind" {
					saveQQTestBinding(t, db, "second")
				}
				if old.ctx.Err() == nil || a.qqStatus().Status != "disconnected" {
					t.Fatal("解绑成功后仍有旧会话")
				}
				if action == "reconnect" {
					assistantRequest(t, a, `{"action":"qq-connect"}`)
					connected("second")
					if old.ctx.Err() == nil {
						t.Fatal("主动重连未取消原会话")
					}
				}
			}
			a.StopQQ()
			if old.ctx.Err() == nil {
				t.Fatal("服务停止未取消原连接")
			}
			restarted, next := simulatedQQ(t, db)
			restarted.RestoreQQ()
			if action == "rebind" || action == "reconnect" {
				next("second")
			} else if restarted.qqStatus().Status != "disconnected" {
				t.Fatal("服务重建后不应恢复已解绑或停用的助手")
			}
		})
	}
}

func TestQQRevokedSessionCannotRunCommands(t *testing.T) {
	for _, replacement := range []string{"", "second"} {
		t.Run("owner-"+replacement, func(t *testing.T) {
			db := testutil.Open(t)
			bot, err := credentials.Encode(notify.Config{AppID: "123", Secret: "test-only"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec("INSERT INTO prefs(key,value) VALUES('qqAssistant',?)", bot); err != nil {
				t.Fatal(err)
			}
			saveQQTestBinding(t, db, "first")
			a, connected := simulatedQQ(t, db)
			replies := 0
			a.qqReply = func(context.Context, notify.Config, string, string) error { replies++; return nil }
			a.RestoreQQ()
			old := connected("first")
			testutil.Request(t, reminders.New(db), "/api/settings", `{"action":"disconnect","kind":"qq"}`, 200)
			if replacement != "" {
				saveQQTestBinding(t, db, replacement)
			}
			err = a.consumeQQ(old.ctx, notify.QQMessage{ID: "revoked", Target: "c2c", OpenID: "first", Text: "/task sample"})
			tasks, readErr := a.tasks()
			if err != context.Canceled || old.ctx.Err() == nil || len(tasks) != 0 || readErr != nil || replies != 0 || a.qqStatus().Status != "disconnected" {
				t.Fatalf("取消=%t 任务=%d 回复=%d 读取异常=%t", old.ctx.Err() != nil, len(tasks), replies, readErr != nil)
			}
		})
	}
}

func TestQQBindingScopesReceipts(t *testing.T) {
	a := testApp(t)
	seedQQSession(t, a)
	s := a.qq.session
	s.Seen = []string{"first-id"}
	if err := a.saveQQ(s); err != nil {
		t.Fatal(err)
	}
	a.RefreshQQBinding()
	if len(a.qq.session.Seen) != 1 {
		t.Fatal("同一绑定丢失去重状态")
	}
	saveQQTestBinding(t, a.DB, "second")
	other, err := a.loadQQSession()
	if err != nil || len(other.Seen) != 0 || other.Config.OpenID != "second" {
		t.Fatal("换绑后继承了上个身份的去重状态")
	}
}

func TestQQSessionSecretRetention(t *testing.T) {
	a := testApp(t)
	seedQQSession(t, a)
	s := a.qq.session
	s.Disabled = true
	s.Seen = []string{"saved"}
	if err := a.saveQQ(s); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		var raw string
		var saved qqSession
		if a.DB.QueryRow("SELECT value FROM prefs WHERE key='assistant.qq'").Scan(&raw) != nil || credentials.Decode(raw, &saved) != nil || !saved.Disabled || len(saved.Seen) != 1 || saved.Seen[0] != "saved" || saved.Config.OpenID != "owner" {
			t.Fatal("停用或去重信息丢失")
		}
		if saved.Config.Secret != "" {
			t.Error("保留了多余的凭据副本")
		}
	}
	check()
	if a.qq.session.Config.Secret == "" {
		t.Fatal("运行会话凭据丢失")
	}
	legacy, err := credentials.Encode(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.DB.Exec("UPDATE prefs SET value=? WHERE key='assistant.qq'", legacy); err != nil {
		t.Fatal(err)
	}
	settings := reminders.New(a.DB)
	testutil.Request(t, settings, "/api/settings", `{"action":"disconnect","kind":"qq"}`, 200)
	if _, err = a.DB.Exec(`CREATE TEMP TRIGGER fail_clear BEFORE UPDATE ON prefs WHEN OLD.key='assistant.qq' BEGIN SELECT RAISE(ABORT,'test'); END`); err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, settings, "/api/qq/assistant", `{"clear":true}`, 500)
	if _, err = a.loadQQSession(); err != nil {
		t.Fatal(err)
	}
	var kept int
	if a.DB.QueryRow("SELECT count(*) FROM prefs WHERE key='qqAssistant'").Scan(&kept) != nil || kept != 1 {
		t.Fatal("清除失败未回滚")
	}
	if _, err = a.DB.Exec("DROP TRIGGER fail_clear"); err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, settings, "/api/qq/assistant", `{"clear":true}`, 200)
	check()
	var n int
	if a.DB.QueryRow("SELECT count(*) FROM prefs WHERE key='qqAssistant'").Scan(&n) != nil || n != 0 {
		t.Fatal("主配置仍存在")
	}
}
