package notify

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// QQMessage 是已通过目标和机器人过滤的文本事件。
// Target 为 c2c 或 group，OpenID 为当前接收目标。
type QQMessage struct {
	ID          string
	Target      string
	OpenID      string
	GroupOpenID string
	UserOpenID  string
	Text        string
	At          time.Time
}

func validQQMessageID(id string) bool {
	return len(id) > 0 && len(id) <= 512 && strings.IndexFunc(id, func(r rune) bool { return r <= 32 || r == 127 }) < 0
}

func (e qqEvent) message(target, owner string) (QQMessage, bool) {
	var d struct {
		ID, Content, Timestamp string
		Group                  string `json:"group_openid"`
		MessageType            int    `json:"message_type"`
		Attachments            []json.RawMessage
		Author                 struct {
			User string `json:"user_openid"`
			Bot  bool
		}
	}
	typ := ""
	switch e.Type {
	case "C2C_MESSAGE_CREATE":
		typ = "c2c"
	case "GROUP_AT_MESSAGE_CREATE":
		typ = "group"
	}
	if owner == "" || target != typ || e.Op != 0 || json.Unmarshal(e.Data, &d) != nil || d.Author.Bot || d.MessageType != 0 || len(d.Attachments) > 0 || !validQQMessageID(d.ID) {
		return QQMessage{}, false
	}
	if typ == "c2c" && d.Author.User != owner || typ == "group" && d.Group != owner {
		return QQMessage{}, false
	}
	text := d.Content
	at, _ := time.Parse(time.RFC3339Nano, d.Timestamp)
	return QQMessage{ID: d.ID, Target: typ, OpenID: owner, GroupOpenID: d.Group, UserOpenID: d.Author.User, Text: text, At: at}, strings.TrimSpace(text) != "" && len(text) <= 60000
}

func (e qqEvent) privateMessage(owner string) (QQMessage, bool) {
	return e.message("c2c", owner)
}

func privateConfig(c Config) error {
	if c.Target != "c2c" && c.Target != "group" {
		return errors.New("请选择 QQ 私聊或群聊")
	}
	return validateQQ(c)
}

// QQReceive 运行一次网关会话。调用方负责重连和保存消息编号。
func QQReceive(ctx context.Context, c Config, ready func(), handle func(QQMessage) error) error {
	if err := privateConfig(c); err != nil {
		return err
	}
	return qqBot.receive(ctx, c, ready, handle)
}

func (q *qqClient) receive(ctx context.Context, c Config, ready func(), handle func(QQMessage) error) error {
	conn, interval, seq, err := q.openGateway(ctx, c)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	run, stop := context.WithCancel(ctx)
	queue := make(chan QQMessage, 32)
	done := make(chan struct{})
	var cause error
	go func() {
		defer close(done)
		_, cause = pumpQQ(run, conn, interval, seq, func(e qqEvent) (string, error) {
			if msg, ok := e.message(c.Target, c.OpenID); ok {
				select {
				case queue <- msg:
				default:
					return "", errors.New("QQ 消息处理队列已满")
				}
			}
			return "", nil
		})
	}()
	defer func() { stop(); <-done }()
	if ready != nil {
		ready()
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return cause
		case msg := <-queue:
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := handle(msg); err != nil {
				return err
			}
		}
	}
}

func QQReply(ctx context.Context, c Config, id, text string) error {
	if err := privateConfig(c); err != nil {
		return err
	}
	if !validQQMessageID(id) || strings.TrimSpace(text) == "" {
		return errors.New("QQ 回复缺少消息编号或正文")
	}
	send, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return qqBot.sendMessage(send, c, text, id)
}
