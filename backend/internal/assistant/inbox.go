package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"daybook/backend/internal/storage"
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
		if account.UserID == "" || account.Token == "" || m.From != account.UserID || strings.TrimSpace(m.ID) == "" || len(m.ID) > 256 {
			continue
		}
		// 先持久化消息编号，再处理有副作用的指令，避免重投时重复创建待办。
		w.Lock()
		if ctx != w.running || account != w.session.Account {
			w.Unlock()
			return context.Canceled
		}
		s := w.session
		if slices.Contains(s.Seen, m.ID) || strings.HasPrefix(m.ID, "client:") && slices.Contains(s.Seen, strings.TrimPrefix(m.ID, "client:")) {
			w.Unlock()
			continue
		}
		first := !s.Received && len(s.Seen) == 0
		// 保留旧版已处理列表，新的消息不再依赖滚动窗口。
		request := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%q/%q/%q", account.BotID, m.From, m.ID))))
		s.Received = true
		if m.ContextToken != "" {
			s.Context = m.ContextToken
		}
		business := w.business
		if business == nil {
			business = ctx
		}
		w.cursorRetry = false
		start := time.Now()
		// 处理与投递不持有数据库事务。占位同时留下核对提示，中断重启也能追溯。
		pending := wechatLog{At: start.Unix(), State: "unknown", Error: "微信处理或回复中断，请核对业务记录"}
		s.History = append([]wechatLog{pending}, s.History...)
		s.prune(start)
		err := a.persistWechat(s, false, request)
		if errors.Is(err, errWechatDuplicate) {
			w.Unlock()
			continue
		}
		w.messageAt, w.messageState = start.Unix(), "running"
		a.Messages.Start(start)
		if err != nil {
			w.messageState = "failed"
			w.messageFailed = true
			a.Messages.Finish(time.Now(), err)
		}
		w.Unlock()
		if err != nil {
			return err
		}
		result, processErr := a.wechatReply(business, s, m, request)
		if processErr == nil && (result.State == "failed" || result.State == "unknown" || result.State == "partial") {
			processErr = errors.New("微信业务未全部完成")
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if business.Err() != nil {
			continue
		}
		reply := result.Reply
		if reply == "" {
			reply = "处理未完成，请在日序中检查记录后重试。"
			if processErr == nil {
				processErr = errors.New("未返回处理结果")
			}
		}
		if first && s.Policy.Enabled && !s.Policy.Mask && processErr == nil {
			if state, e := a.readState(); e == nil && state.Welcome != "" {
				reply = state.Welcome + "\n" + reply
			}
		}
		err = client.Send(business, account, m.From, m.ContextToken, fmt.Sprintf("%.2000s", reply))
		var logErr error
		w.Lock()
		if w.running == ctx && business.Err() == nil {
			logErr = a.logWechat(start, result, processErr, err)
			w.messageFailed = processErr != nil || err != nil || logErr != nil
			w.messageState = "ok"
			if w.messageFailed {
				w.messageState = "failed"
			}
			a.Messages.Finish(time.Now(), errors.Join(processErr, err, logErr))
			if logErr != nil {
				w.problem = "未能保存微信处理状态，请核对业务记录"
			} else if processErr != nil {
				w.problem = "微信消息处理未完成，请检查记录"
			} else if err == nil {
				w.problem = ""
			}
		}
		w.Unlock()
		if err != nil && business.Err() == nil {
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

func (a *Service) wechatReply(ctx context.Context, s wechatSession, m weixin.Message, request string) (WechatResult, error) {
	p := s.Policy
	if !p.Enabled || !p.valid() || s.Subject == "" || s.Instance == "" || storage.Pref(a.DB, "tasks.instance") != s.Instance {
		return WechatResult{Reply: "微信业务助手未启用或授权已失效，请先在本机设置中授权。", State: "forbidden"}, nil
	}
	if ctx.Err() != nil {
		return WechatResult{}, ctx.Err()
	}
	if m.Name == "" {
		switch strings.TrimSpace(m.Text) {
		case "/status":
			return WechatResult{Reply: "微信已连接，业务授权以本机设置为准。", State: "succeeded"}, nil
		case "/help", "菜单", "帮助", "功能":
			return WechatResult{Reply: "按本机授权使用，例如「喝水300毫升」「今天有哪些待办」「明天有什么安排」「午饭35元」。回复确认、取消或查询上一条结果。", State: "succeeded"}, nil
		}
		if a.WechatHandle == nil {
			return WechatResult{}, errors.New("微信业务处理器未配置")
		}
		return a.WechatHandle(ctx, WechatInput{Subject: s.Subject, Instance: s.Instance, RequestID: request, Text: m.Text,
			Mode: p.Mode, Grants: maps.Clone(p.Grants), Mask: p.Mask, SessionMinutes: p.SessionMinutes, RetentionDays: p.RetentionDays,
			Valid: func() bool { return ctx.Err() == nil && storage.Pref(a.DB, "tasks.instance") == s.Instance }})
	}
	if !p.Grants["attachment"] || p.Mode != "convenient" {
		return WechatResult{Reply: "当前策略不允许自动导入附件。", State: "forbidden"}, nil
	}
	in := input{Action: "attachment", Name: m.Name}
	switch m.MIME {
	case "text/plain":
		ext := strings.ToLower(path.Ext(m.Name))
		if ext == ".txt" || ext == ".md" {
			in.Data = string(m.Data)
		}
	case "image/png", "image/jpeg":
		if !p.Grants["model"] {
			return WechatResult{Reply: "未授权图片识别调用模型。", State: "forbidden"}, nil
		}
		in.Action = "photo"
		in.Data = base64.StdEncoding.EncodeToString(m.Data)
	}
	if in.Data == "" {
		return WechatResult{Reply: "附件读取失败，请发送 UTF-8 的 TXT、MD 文件或 PNG、JPEG 图片。", State: "failed"}, errors.New("附件不可用")
	}
	state, err := a.readState()
	if err != nil {
		return WechatResult{}, err
	}
	if ctx.Err() != nil {
		return WechatResult{}, ctx.Err()
	}
	answer, err := a.importAttachment(ctx, state.Model, in)
	if err != nil {
		return WechatResult{}, err
	}
	if p.Mask {
		answer = "已导入助手文档。"
	}
	return WechatResult{Reply: answer, State: "succeeded"}, nil
}

// 调用方持有连接锁。业务回执和微信投递分别记录，不存正文或原始错误。
func (a *Service) logWechat(at time.Time, result WechatResult, processErr, sendErr error) error {
	entry := wechatLog{At: at.Unix(), PlanID: result.PlanID, State: result.State, ExpiresAt: result.ExpiresAt}
	if entry.State == "" {
		entry.State = "unknown"
	}
	if processErr != nil {
		entry.Error = "消息处理未完成，请核对业务记录"
	}
	if sendErr != nil {
		entry.Error = "微信回复投递失败，请核对业务记录"
	}
	s := a.wx.session
	// 同一连接串行消费，当前消息在首位。替换占位，避免生成两条历史。
	if len(s.History) > 0 && s.History[0].At == entry.At && s.History[0].State == "unknown" {
		s.History = s.History[1:]
	}
	s.History = append([]wechatLog{entry}, s.History...)
	s.prune(time.Now())
	return a.saveWechat(s, false)
}
