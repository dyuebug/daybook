package assistant

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"daybook/backend/internal/weixin"
)

func (a *Service) wechatFailure(run context.Context, err error, problem string) {
	w := &a.wx
	w.Lock()
	defer w.Unlock()
	if run != w.running {
		return
	}
	if errors.Is(err, weixin.ErrExpired) {
		w.reset(true)
		a.Connection.Stop()
		a.Messages.Stop()
		w.problem = weixin.ErrExpired.Error()
		if a.saveWechat(wechatSession{}, true) != nil {
			w.problem += "，无法清理本机连接"
		}
		return
	}
	w.problem = problem
}

func (a *Service) receiveWechat(ctx context.Context, client wechatClient, account weixin.Account, cursor string) {
	delay := time.Duration(0)
	for ctx.Err() == nil {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
		}
		a.wx.Lock()
		if a.wx.running != ctx {
			a.wx.Unlock()
			return
		}
		a.Connection.Start(time.Now())
		a.wx.Unlock()
		batch, next, err := client.Updates(ctx, account, cursor)
		a.wx.Lock()
		if a.wx.running == ctx && ctx.Err() == nil {
			a.wx.online = err == nil
			a.Connection.Finish(time.Now(), err)
		}
		a.wx.Unlock()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			a.wechatFailure(ctx, err, "微信接收暂时中断，正在重试")
			delay = min(60*time.Second, max(2*time.Second, 2*delay))
			continue
		}
		delay = 500 * time.Millisecond
		if err = a.consumeWechat(ctx, client, account, batch, cursor, next); err != nil {
			a.wechatFailure(ctx, err, "无法保存微信消息进度，正在重试")
			delay = 5 * time.Second
			continue
		}
		cursor = next
	}
}

func (a *Service) consumeWechat(ctx context.Context, client wechatClient, account weixin.Account, batch []weixin.Message, cursor, next string) error {
	w := &a.wx
	for _, m := range batch {
		if m.From != account.UserID || m.ID == "" {
			continue
		}
		// 先持久化消息编号，再处理有副作用的指令，避免重投时重复创建待办。
		w.Lock()
		if ctx != w.running {
			w.Unlock()
			return context.Canceled
		}
		s := w.session
		if slices.Contains(s.Seen, m.ID) {
			w.Unlock()
			continue
		}
		first := len(s.Seen) == 0
		s.Seen = append(s.Seen, m.ID)
		s.Seen = s.Seen[max(0, len(s.Seen)-256):]
		if m.ContextToken != "" {
			s.Context = m.ContextToken
		}
		w.cursorRetry = false
		w.messageAt, w.messageState = time.Now().Unix(), "running"
		a.Messages.Start(time.Now())
		err := a.saveWechat(s, false)
		if err != nil {
			w.messageState = "failed"
			w.messageFailed = true
			a.Messages.Finish(time.Now(), err)
		}
		w.Unlock()
		if err != nil {
			return err
		}
		reply, processErr := a.wechatReply(ctx, m, first)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err = client.Send(ctx, account, m.From, m.ContextToken, fmt.Sprintf("%.2000s", reply))
		w.Lock()
		if w.running == ctx {
			w.messageFailed = processErr != nil || err != nil
			w.messageState = "ok"
			if w.messageFailed {
				w.messageState = "failed"
			}
			a.Messages.Finish(time.Now(), errors.Join(processErr, err))
			if processErr != nil {
				w.problem = "微信消息处理未完成，请检查记录"
			} else if err == nil {
				w.problem = ""
			}
		}
		w.Unlock()
		if err != nil {
			a.wechatFailure(ctx, err, "微信回复发送失败，可在消息记录中查看结果")
		}
	}
	w.Lock()
	defer w.Unlock()
	if w.running != ctx {
		return context.Canceled
	}
	if w.problem == "微信接收暂时中断，正在重试" || w.problem == "无法保存微信消息进度，正在重试" {
		w.problem = ""
	}
	if cursor == next {
		return nil
	}
	s := w.session
	s.Cursor = next
	start := time.Now()
	err := a.saveWechat(s, false)
	// 仅游标重试成功可清除游标失败。普通空轮询不能掩盖消息或发送失败。
	if err != nil || w.cursorRetry {
		a.Messages.Start(start)
		a.Messages.Finish(time.Now(), err)
	}
	w.cursorRetry = err != nil && !w.messageFailed
	return err
}

func (a *Service) wechatReply(ctx context.Context, m weixin.Message, first bool) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	in := input{Action: "chat", Text: m.Text, RequestID: m.ID, scope: m.From}
	if m.Name != "" {
		in.Action = "attachment"
		in.Text = "收到附件 · " + m.Name
		in.Name = m.Name
		switch m.MIME {
		case "text/plain":
			ext := strings.ToLower(path.Ext(m.Name))
			if ext == ".txt" || ext == ".md" {
				in.Data = string(m.Data)
			}
		case "image/png", "image/jpeg":
			in.Action = "photo"
			in.Data = base64.StdEncoding.EncodeToString(m.Data)
		}
	}
	answer, err := a.run(ctx, in, "wechat", first)
	if err != nil {
		return "处理未完成，请在日序中检查记录后重试。", err
	}
	return answer, nil
}
