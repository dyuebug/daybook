package notify

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

var (
	errQQGateway      = errors.New("无法连接 QQ 事件网关，请检查网络和机器人事件订阅权限，或手动填写 OpenID")
	errQQDisconnected = errors.New("QQ 事件连接中断，请重新绑定或手动填写 OpenID")
	errQQExpired      = errors.New("绑定码已过期，请重新开始绑定")
)

type qqEvent struct {
	Op   int             `json:"op"`
	Type string          `json:"t"`
	Seq  *int64          `json:"s"`
	Data json.RawMessage `json:"d"`
}

func (e qqEvent) match(target, code string) string {
	group := target == "group" && e.Type == "GROUP_AT_MESSAGE_CREATE"
	private := target == "c2c" && e.Type == "C2C_MESSAGE_CREATE"
	if e.Op != 0 || code == "" || !(group || private) {
		return ""
	}
	var msg struct {
		MessageType int    `json:"message_type"`
		Content     string `json:"content"`
		Group       string `json:"group_openid"`
		Author      struct {
			Bot  bool   `json:"bot"`
			User string `json:"user_openid"`
		} `json:"author"`
	}
	if json.Unmarshal(e.Data, &msg) != nil || msg.Author.Bot || msg.MessageType != 0 || strings.TrimSpace(msg.Content) != code {
		return ""
	}
	id := msg.Group
	if private {
		id = msg.Author.User
	}
	if len(id) > 256 || !hookID.MatchString(id) {
		return ""
	}
	return id
}

// QQBinding 仅在本次绑定期间订阅消息，不记录聊天内容或会话。
func QQBinding(ctx context.Context, c Config, ready func(string) error) (string, error) {
	if err := ValidateQQBinding(c); err != nil {
		return "", err
	}
	return qqBot.bind(ctx, c, ready)
}

func (q *qqClient) bind(ctx context.Context, c Config, ready func(string) error) (string, error) {
	setup, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	token, err := q.accessToken(setup, c)
	if err != nil {
		return "", errors.New("QQ 鉴权失败，请检查网络、AppID 和 AppSecret")
	}
	gw, err := q.request(setup, http.MethodGet, "/gateway/bot", token, nil)
	if err != nil {
		return "", errQQGateway
	}
	u, err := url.Parse(gw.URL)
	if err != nil || u.Scheme != "wss" || u.User != nil || u.Host != "api.bot.qq.com" || u.Fragment != "" {
		return "", errQQGateway
	}
	conn, _, err := websocket.Dial(setup, gw.URL, &websocket.DialOptions{HTTPClient: q.client})
	if err != nil {
		return "", errQQGateway
	}
	defer conn.CloseNow()
	conn.SetReadLimit(128 << 10)
	interval, seq, err := identifyQQ(setup, conn, token)
	if err != nil {
		return "", err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		return "", errors.New("无法生成绑定码，请重试")
	}
	code := fmt.Sprintf("%08d", n.Int64())
	wait, stop := context.WithTimeout(ctx, 2*time.Minute)
	defer stop()
	if ready(code) != nil {
		return "", errQQDisconnected
	}
	return waitQQ(wait, conn, interval, seq, c.Target, code)
}

func identifyQQ(ctx context.Context, conn *websocket.Conn, token string) (time.Duration, *int64, error) {
	var hello struct {
		Op   int `json:"op"`
		Data struct {
			Interval int `json:"heartbeat_interval"`
		} `json:"d"`
	}
	if wsjson.Read(ctx, conn, &hello) != nil || hello.Op != 10 || hello.Data.Interval <= 0 || hello.Data.Interval > 120000 {
		return 0, nil, errQQGateway
	}
	// 群 @ 和私聊共用 GROUP_AND_C2C_EVENT。
	identity := map[string]any{"token": "QQBot " + token, "intents": 1 << 25, "shard": []int{0, 1}}
	var event qqEvent
	if wsjson.Write(ctx, conn, map[string]any{"op": 2, "d": identity}) != nil ||
		wsjson.Read(ctx, conn, &event) != nil || event.Op != 0 || event.Type != "READY" {
		return 0, nil, errQQGateway
	}
	return time.Duration(hello.Data.Interval) * time.Millisecond, event.Seq, nil
}

func waitQQ(ctx context.Context, conn *websocket.Conn, interval time.Duration, seq *int64, target, code string) (string, error) {
	events := make(chan qqEvent)
	go func() {
		defer close(events)
		for {
			var event qqEvent
			if wsjson.Read(ctx, conn, &event) != nil {
				return
			}
			select {
			case events <- event:
			case <-ctx.Done():
				return
			}
		}
	}()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	awaitingAck := false
	for {
		select {
		case <-ctx.Done():
			return "", errQQExpired
		case event, ok := <-events:
			if ctx.Err() != nil {
				return "", errQQExpired
			}
			if !ok {
				return "", errQQDisconnected
			}
			if event.Seq != nil {
				seq = event.Seq
			}
			switch event.Op {
			case 7, 9:
				return "", errQQDisconnected
			case 11:
				awaitingAck = false
				continue
			case 1: // 网关要求立即回复心跳。
			default:
				if id := event.match(target, code); id != "" {
					return id, nil
				}
				continue
			}
		case <-ticker.C:
			if awaitingAck {
				return "", errQQDisconnected
			}
		}
		if wsjson.Write(ctx, conn, map[string]any{"op": 1, "d": seq}) != nil {
			return "", errQQDisconnected
		}
		awaitingAck = true
	}
}
