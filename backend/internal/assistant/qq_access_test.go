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
				// Phase 01 的现状记录。渠道修改与停止助手目前是两个独立动作。
				if old.ctx.Err() != nil || a.qqStatus().Status != "connected" {
					t.Fatal("通知变更引起的连接生命周期发生变化，请同步复核产品约定")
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
