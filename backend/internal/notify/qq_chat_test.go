package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestPrivateQQMessage(t *testing.T) {
	e := qqEvent{Type: "C2C_MESSAGE_CREATE", Data: json.RawMessage(`{"id":"a/b","content":" /today ","author":{"user_openid":"owner"}}`)}
	if m, ok := e.privateMessage("owner"); !ok || m.ID != "a/b" || m.Target != "c2c" || m.OpenID != "owner" || m.UserOpenID != "owner" || m.Text != " /today " {
		t.Fatal(m, ok)
	}
	if _, ok := e.privateMessage("other"); ok {
		t.Fatal("foreign sender")
	}
	e.Type = "GROUP_AT_MESSAGE_CREATE"
	if _, ok := e.privateMessage("owner"); ok {
		t.Fatal("group sender")
	}
	e.Type = "C2C_MESSAGE_CREATE"
	for _, raw := range []string{
		`{"id":"a","content":"cmd","author":{"user_openid":"owner","bot":true}}`,
		`{"content":"cmd","author":{"user_openid":"owner"}}`,
		`{"id":"a","content":"cmd","author":{"user_openid":"owner"},"attachments":[{}]}`,
		`{"id":"a","content":"cmd","author":{"user_openid":"owner"},"message_type":3}`,
		`{"id":"a","content":" \n\t ","author":{"user_openid":"owner"}}`,
	} {
		e.Data = json.RawMessage(raw)
		if _, ok := e.privateMessage("owner"); ok {
			t.Fatal(raw)
		}
	}
}

func TestPrivateQQMessagePreservesNoteWhitespace(t *testing.T) {
	text := "记一下：\n  保留原文。  \n"
	raw, err := json.Marshal(map[string]any{"id": "note", "content": text, "author": map[string]string{"user_openid": "owner"}})
	if err != nil {
		t.Fatal(err)
	}
	e := qqEvent{Type: "C2C_MESSAGE_CREATE", Data: raw}
	if msg, ok := e.privateMessage("owner"); !ok || msg.Text != text {
		t.Fatalf("QQ 文本应保留笔记空白，msg=%+v ok=%t", msg, ok)
	}
}

func TestQQChatHeartbeatDuringHandler(t *testing.T) {
	beat := make(chan struct{})
	q := fakeQQGateway(t, "api.bot.qq.com", func(ctx context.Context, ws *websocket.Conn) {
		write := func(raw string) {
			if err := ws.Write(ctx, websocket.MessageText, []byte(raw)); err != nil {
				t.Error(err)
			}
		}
		write(`{"op":10,"d":{"heartbeat_interval":500}}`)
		var identity qqEvent
		if wsjson.Read(ctx, ws, &identity) != nil || identity.Op != 2 {
			t.Error("identify")
			return
		}
		write(`{"op":0,"t":"READY","s":1,"d":{}}`)
		write(`{"op":0,"t":"C2C_MESSAGE_CREATE","s":2,"d":{"id":"a","content":"/help","author":{"user_openid":"owner"}}}`)
		var heartbeat qqEvent
		if wsjson.Read(ctx, ws, &heartbeat) != nil || heartbeat.Op != 1 {
			t.Error("heartbeat")
			return
		}
		write(`{"op":11}`)
		close(beat)
		_, _, _ = ws.Read(ctx)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	ready := false
	err := q.receive(ctx, Config{Target: "c2c", AppID: "123", Secret: "test", OpenID: "owner"}, func() { ready = true }, func(m QQMessage) error {
		if !ready || m.Text != "/help" {
			t.Fatal("wrong message")
		}
		select {
		case <-beat:
			cancel()
		case <-ctx.Done():
			t.Error("handler blocked heartbeat")
		}
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestQQPassiveReplyPayload(t *testing.T) {
	q := &qqClient{client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/app/getAppAccessToken" {
			return qqResponse(200, `{"access_token":"a"}`)
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || r.URL.Path != "/v2/users/owner/messages" || body["msg_id"] != "received-id" || body["msg_seq"] != float64(1) || body["content"] != "reply" {
			t.Fatal("bad passive reply")
		}
		return qqResponse(200, `{"id":"response"}`)
	})}}
	if err := q.sendMessage(context.Background(), Config{AppID: "123", Target: "c2c", OpenID: "owner"}, "reply", "received-id"); err != nil {
		t.Fatal(err)
	}
}
