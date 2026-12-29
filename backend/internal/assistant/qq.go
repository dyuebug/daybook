package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"daybook/backend/internal/credentials"
	"daybook/backend/internal/notify"
	"daybook/backend/internal/storage"
)

type qqView struct {
	Status string `json:"status"`
	Online bool   `json:"online"`
	Target string `json:"target,omitempty"`
	Error  string `json:"error,omitempty"`
}

type qqSession struct {
	Config   notify.Config
	Seen     []string
	Disabled bool
}

type qqRuntime struct {
	sync.Mutex
	receive func(context.Context, notify.Config, func(), func(notify.QQMessage) error) error
	session qqSession
	running context.Context
	cancel  context.CancelFunc
	problem string
	online  bool
}

func (a *Service) loadQQSession() (qqSession, error) {
	var channel struct {
		notify.Config
		Assistant bool
	}
	var raw string
	err := a.DB.QueryRow("SELECT config FROM channels WHERE kind='qq'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return qqSession{}, nil
	}
	if err != nil {
		return qqSession{}, err
	}
	if credentials.Decode(raw, &channel) != nil || !channel.Assistant {
		return qqSession{}, nil
	}
	var saved qqSession
	if credentials.Decode(storage.Pref(a.DB, "assistant.qq"), &saved) != nil || !sameQQTarget(saved.Config, channel.Config) {
		saved = qqSession{}
	}
	var bot struct {
		AppID  string `json:"appId"`
		Secret string `json:"secret"`
	}
	if credentials.Decode(storage.Pref(a.DB, "qqAssistant"), &bot) != nil || bot.AppID == "" || bot.Secret == "" || bot.AppID != channel.AppID {
		return qqSession{}, errors.New("QQ 小助手配置已更改，请重新绑定")
	}
	channel.Secret = bot.Secret
	saved.Config = channel.Config
	return saved, nil
}

func sameQQTarget(a, b notify.Config) bool {
	return a.AppID == b.AppID && a.OpenID == b.OpenID && a.Target == b.Target
}

// 绑定落库后立即失效旧连接。同一用户重新保存原绑定时保留会话。
func (a *Service) RefreshQQBinding() {
	q := &a.qq
	q.Lock()
	defer q.Unlock()
	if q.session.Config.AppID != "" {
		a.checkQQBindingLocked()
	}
}

func (a *Service) checkQQBindingLocked() bool {
	q := &a.qq
	current, err := a.loadQQSession()
	if err == nil && sameQQTarget(current.Config, q.session.Config) && current.Config.Secret == q.session.Config.Secret && !current.Disabled {
		return true
	}
	if q.cancel != nil {
		q.cancel()
	}
	q.running, q.cancel, q.session, q.problem = nil, nil, qqSession{}, ""
	if err != nil {
		q.problem = "无法核验 QQ 绑定，请检查后重新连接"
	}
	return false
}

func (a *Service) qqStatus() qqView {
	q := &a.qq
	q.Lock()
	defer q.Unlock()
	view := qqView{Status: "disconnected", Error: q.problem}
	if q.session.Config.Target != "" {
		view.Target = q.session.Config.Target
	}
	if q.running != nil {
		view.Status = "connected"
		view.Online = q.online
	} else if q.problem != "" {
		view.Status = "error"
	}
	return view
}

func (a *Service) connectQQ() error {
	q := &a.qq
	q.Lock()
	defer q.Unlock()
	return a.connectQQLocked()
}

func (a *Service) connectQQLocked() error {
	q := &a.qq
	s, err := a.loadQQSession()
	if err != nil {
		q.problem = err.Error()
		return err
	}
	if s.Config.AppID == "" {
		return errors.New("请先在设置中配置并绑定 QQ 助手")
	}
	if s.Config.Target != "c2c" {
		return errors.New("QQ 助手当前仅支持绑定私聊，避免群成员访问个人日程")
	}
	if s.Disabled {
		s.Disabled = false
		if err := a.saveQQ(s); err != nil {
			return err
		}
	}
	s.Disabled = false
	if q.running != nil && sameQQTarget(q.session.Config, s.Config) && q.session.Config.Secret == s.Config.Secret {
		return nil
	}
	if q.cancel != nil {
		q.cancel()
	}
	q.session, q.problem = s, ""
	a.startQQLocked()
	return nil
}

func (a *Service) RestoreQQ() {
	q := &a.qq
	q.Lock()
	defer q.Unlock()
	s, err := a.loadQQSession()
	if err != nil {
		q.problem = err.Error()
		return
	}
	if s.Disabled {
		q.session, q.problem = s, ""
		return
	}
	_ = a.connectQQLocked()
}

func (a *Service) startQQLocked() {
	q := &a.qq
	q.online = false
	q.running, q.cancel = context.WithCancel(context.Background())
	run, session := q.running, q.session
	go a.receiveQQ(run, session)
}

func (a *Service) disconnectQQ() error {
	q := &a.qq
	q.Lock()
	defer q.Unlock()
	if q.cancel != nil {
		q.cancel()
	}
	q.cancel, q.running = nil, nil
	s := q.session
	if s.Config.AppID != "" {
		s.Disabled = true
		if err := a.saveQQ(s); err != nil {
			q.problem = "无法保存 QQ 停止状态"
			return err
		}
	}
	q.problem = ""
	return nil
}

func (a *Service) StopQQ() {
	q := &a.qq
	q.Lock()
	defer q.Unlock()
	if q.cancel != nil {
		q.cancel()
	}
	q.cancel, q.running = nil, nil
}

func (a *Service) saveQQ(s qqSession) error {
	// 凭据仅由 qqAssistant 管理，持久会话只保存绑定身份、去重和停用信息。
	stored := s
	stored.Config.Secret = ""
	raw, err := credentials.Encode(stored)
	if err != nil {
		return err
	}
	if _, err = a.DB.Exec("INSERT OR REPLACE INTO prefs VALUES('assistant.qq',?)", raw); err == nil {
		a.qq.session = s
	}
	return err
}

func (a *Service) receiveQQ(ctx context.Context, session qqSession) {
	receive := a.qq.receive
	if receive == nil {
		receive = notify.QQReceive
	}
	delay := time.Duration(0)
	for ctx.Err() == nil {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
		err := receive(ctx, session.Config, func() {
			a.qq.Lock()
			defer a.qq.Unlock()
			if a.qq.running == ctx {
				a.qq.online, a.qq.problem = true, ""
			}
		}, func(msg notify.QQMessage) error { return a.consumeQQ(ctx, msg) })
		if ctx.Err() != nil {
			return
		}
		q := &a.qq
		q.Lock()
		if q.running != ctx {
			q.Unlock()
			return
		}
		q.online = false
		q.problem = "QQ 接收暂时中断，正在重试"
		if err != nil {
			q.problem = fmt.Sprintf("QQ 接收异常，正在重试（%s）", safeQQError(err))
		}
		q.Unlock()
		delay = min(60*time.Second, max(2*time.Second, 2*delay))
	}
}

func safeQQError(err error) string {
	if reason := notify.QQFailureReason(err); reason != "" {
		return reason
	}
	if err == nil {
		return "连接已关闭"
	}
	return "连接中断"
}

func (a *Service) consumeQQ(ctx context.Context, msg notify.QQMessage) error {
	q := &a.qq
	q.Lock()
	if ctx.Err() != nil || q.running != ctx || !a.checkQQBindingLocked() {
		q.Unlock()
		return context.Canceled
	}
	if msg.Target != "c2c" || msg.OpenID != q.session.Config.OpenID {
		q.Unlock()
		return context.Canceled
	}
	s := q.session
	for _, id := range s.Seen {
		if id == msg.ID {
			q.Unlock()
			return nil
		}
	}
	first := len(s.Seen) == 0
	s.Seen = append(s.Seen, msg.ID)
	s.Seen = s.Seen[max(0, len(s.Seen)-256):]
	if err := a.saveQQ(s); err != nil {
		q.Unlock()
		return err
	}
	q.Unlock()
	a.mu.Lock()
	if ctx.Err() != nil {
		a.mu.Unlock()
		return ctx.Err()
	}
	answer, err := a.run(ctx, input{Action: "chat", Text: msg.Text, RequestID: msg.ID, scope: s.Config.AppID + "/" + s.Config.OpenID}, "qq", first)
	a.mu.Unlock()
	if err != nil {
		answer = "处理未完成，请在日序中检查记录后重试。"
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	reply := a.qqReply
	if reply == nil {
		reply = notify.QQReply
	}
	if err = reply(ctx, s.Config, msg.ID, fmt.Sprintf("%.2000s", answer)); err != nil {
		q.Lock()
		if q.running == ctx {
			q.problem = "QQ 回复发送失败，请检查连接状态"
		}
		q.Unlock()
	} else {
		q.Lock()
		if q.running == ctx {
			q.problem = ""
		}
		q.Unlock()
	}
	return nil
}

func (a *Service) SendQQReminder(ctx context.Context, c notify.Config, text string) error {
	q := &a.qq
	q.Lock()
	session, run := q.session, q.running
	q.Unlock()
	if run == nil || !sameQQTarget(session.Config, c) || session.Config.Secret != c.Secret {
		return notify.Send(ctx, "qq", c, strings.TrimSpace(text))
	}
	return notify.Send(ctx, "qq", session.Config, strings.TrimSpace(text))
}
