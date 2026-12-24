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
	errQQSession      = errors.New("QQ 网关会话无效（op=9），请检查机器人事件订阅配置后重试，或手动填写 OpenID")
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

func validQQGateway(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "wss" || u.User != nil || u.Fragment != "" {
		return false
	}
	// 只接受 QQ 返回的新旧网关域名，避免将登录凭证发往其他主机。
	switch strings.ToLower(u.Host) {
	case "api.bot.qq.com", "api.sgroup.qq.com", "api.bot.qq.com:443", "api.sgroup.qq.com:443":
		return true
	}
	return false
}

func (q *qqClient) gateway(ctx context.Context, c Config) (string, string, error) {
	path := "/gateway"
	refreshed := false
	for {
		token, err := q.accessToken(ctx, c)
		if err != nil {
			return "", "", fmt.Errorf("QQ 鉴权失败（%w），请检查网络、AppID 和 AppSecret", err)
		}
		gw, err := q.request(ctx, http.MethodGet, path, token, nil)
		if path == "/gateway" && (gw.Status == http.StatusNotFound || gw.Status == http.StatusMethodNotAllowed) {
			path = "/gateway/bot"
			continue
		}
		if gw.Status == http.StatusUnauthorized {
			q.invalidateToken(token)
			if !refreshed {
				refreshed = true
				continue
			}
		}
		if err != nil {
			return "", "", fmt.Errorf("获取 QQ 事件网关地址失败（%w），请稍后重试或手动填写 OpenID", err)
		}
		if !validQQGateway(gw.URL) {
			return "", "", errors.New("QQ 返回的事件网关地址无效，已停止连接，请手动填写 OpenID")
		}
		return gw.URL, token, nil
	}
}

func (q *qqClient) bind(ctx context.Context, c Config, ready func(string) error) (string, error) {
	conn, interval, seq, err := q.openGateway(ctx, c)
	if err != nil {
		return "", err
	}
	defer conn.CloseNow()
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

func (q *qqClient) openGateway(ctx context.Context, c Config) (*websocket.Conn, time.Duration, *int64, error) {
	setup, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	gateway, token, err := q.gateway(setup, c)
	if err != nil {
		return nil, 0, nil, err
	}
	conn, resp, err := websocket.Dial(setup, gateway, &websocket.DialOptions{HTTPClient: q.client})
	if err != nil {
		if resp != nil {
			return nil, 0, nil, fmt.Errorf("QQ 网关 WebSocket 握手失败（HTTP %d），请检查代理或手动填写 OpenID", resp.StatusCode)
		}
		return nil, 0, nil, errors.New("无法建立 QQ 网关 WebSocket 连接，请检查网络和代理，或手动填写 OpenID")
	}

	conn.SetReadLimit(128 << 10)
	interval, seq, err := identifyQQ(setup, conn, token)
	if err != nil {
		conn.CloseNow()
		return nil, 0, nil, err
	}
	return conn, interval, seq, nil
}

func qqHandshakeError(stage string, err error) error {
	code := websocket.CloseStatus(err)
	switch code {
	case 4014:
		return errors.New("QQ 事件订阅权限不足（4014），请检查群聊和私聊事件权限，或手动填写 OpenID")
	case 4013:
		return errors.New("QQ 网关不接受当前事件类型（4013），请手动填写 OpenID")
	case -1:
		return fmt.Errorf("QQ 网关%s失败，请检查网络后重试或手动填写 OpenID", stage)
	default:
		return fmt.Errorf("QQ 网关%s时断开（关闭码 %d），请稍后重试或手动填写 OpenID", stage, code)
	}
}

func identifyQQ(ctx context.Context, conn *websocket.Conn, token string) (time.Duration, *int64, error) {
	var hello struct {
		Op   int `json:"op"`
		Data struct {
			Interval int `json:"heartbeat_interval"`
		} `json:"d"`
	}
	if err := wsjson.Read(ctx, conn, &hello); err != nil {
		return 0, nil, qqHandshakeError("接收 Hello", err)
	}
	if hello.Op != 10 || hello.Data.Interval <= 0 || hello.Data.Interval > 120000 {
		return 0, nil, errors.New("QQ 网关 Hello 响应无效，请稍后重试")
	}
	// 群 @ 和私聊共用 GROUP_AND_C2C_EVENT。单连接覆盖全部事件。
	identity := map[string]any{"token": "QQBot " + token, "intents": 1 << 25, "shard": []int{0, 1}}
	var event qqEvent
	if err := wsjson.Write(ctx, conn, map[string]any{"op": 2, "d": identity}); err != nil {
		return 0, nil, qqHandshakeError("发送登录请求", err)
	}
	if err := wsjson.Read(ctx, conn, &event); err != nil {
		return 0, nil, qqHandshakeError("等待登录确认", err)
	}
	if event.Op == 9 {
		return 0, nil, errQQSession
	}
	if event.Op != 0 || event.Type != "READY" {
		return 0, nil, errors.New("QQ 网关未确认登录，请稍后重试或手动填写 OpenID")
	}
	return time.Duration(hello.Data.Interval) * time.Millisecond, event.Seq, nil
}

func waitQQ(ctx context.Context, conn *websocket.Conn, interval time.Duration, seq *int64, target, code string) (string, error) {
	return pumpQQ(ctx, conn, interval, seq, func(e qqEvent) (string, error) { return e.match(target, code), nil })
}

func pumpQQ(ctx context.Context, conn *websocket.Conn, interval time.Duration, seq *int64, dispatch func(qqEvent) (string, error)) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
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
			case 9:
				return "", errQQSession
			case 7:
				return "", errQQDisconnected
			case 11:
				awaitingAck = false
				continue
			case 1: // 网关要求立即回复心跳。
			default:
				if id, err := dispatch(event); id != "" || err != nil {
					return id, err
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
