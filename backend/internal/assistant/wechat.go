package assistant

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"sync"
	"time"

	"daybook/backend/internal/credentials"
	"daybook/backend/internal/notify"
	"daybook/backend/internal/webapi"
	"daybook/backend/internal/weixin"
	"github.com/skip2/go-qrcode"
)

type wechatClient interface {
	Start(context.Context) (weixin.Login, error)
	Poll(context.Context, weixin.Login) (weixin.Login, error)
	Updates(context.Context, weixin.Account, string) ([]weixin.Message, string, error)
	Send(context.Context, weixin.Account, string, string, string) error
}

// 网页只接收显示状态。密钥、游标和对话令牌随本机账号加密保存。
type wechatView struct {
	Status       string `json:"status"`
	Bound        bool   `json:"bound"`
	Online       bool   `json:"online"`
	Revision     string `json:"revision"`
	MessageAt    int64  `json:"messageAt,omitempty"`
	MessageState string `json:"messageState,omitempty"`
	QR           string `json:"qr,omitempty"`
	Error        string `json:"error,omitempty"`
	Notify       bool   `json:"notify"`
	CanNotify    bool   `json:"canNotify"`
}

type wechatSession struct {
	Account                     weixin.Account
	Cursor, Context, ReminderID string
	Seen                        []string
}

type wechatRuntime struct {
	sync.Mutex
	receivers              sync.WaitGroup
	stopping               int
	messageFailed          bool
	cursorRetry            bool
	online, testing        bool
	messageAt              int64
	messageState, revision string
	client                 wechatClient
	session                wechatSession
	pending                weixin.Login
	until                  time.Time
	qr, problem            string
	expired                bool
	generation             uint64
	cancel                 context.CancelFunc
	running                context.Context
}

func (w *wechatRuntime) transport() wechatClient {
	if w.client == nil {
		return weixin.Client{}
	}
	return w.client
}

func (w *wechatRuntime) reset(expired bool) {
	if w.cancel != nil {
		w.cancel()
	}
	w.cancel = nil
	w.running = nil
	w.generation++
	w.session = wechatSession{}
	w.pending = weixin.Login{}
	w.qr, w.problem = "", ""
	w.messageFailed = false
	w.cursorRetry = false
	w.online, w.testing = false, false
	w.messageAt, w.messageState = 0, ""
	w.revision = rand.Text()
	w.expired = expired
}

func (a *Service) wechatStatus() wechatView {
	w := &a.wx
	w.Lock()
	defer w.Unlock()
	if w.pending.Code != "" && !time.Now().Before(w.until) {
		w.reset(true)
	}
	if w.revision == "" {
		w.revision = rand.Text()
	}
	view := wechatView{Status: "disconnected", Error: w.problem, Revision: w.revision}
	switch {
	case w.running != nil:
		view.Status = "connected"
		view.Bound = w.session.Account.UserID != "" && w.session.Account.Token != ""
		view.Online = w.online
		view.MessageAt, view.MessageState = w.messageAt, w.messageState
		view.Notify = w.session.ReminderID != ""
		view.CanNotify = w.session.Context != ""
	case w.pending.Code != "":
		view.Status, view.QR = w.pending.Status, w.qr
	case w.expired:
		view.Status = "expired"
	}
	return view
}

func (a *Service) wechatAction(ctx context.Context, in input) error {
	w := &a.wx
	w.Lock()
	defer w.Unlock()
	if in.connectionRevision != "" && in.connectionRevision != w.revision {
		return errSessionChanged
	}
	switch in.Action {
	case "disconnect":
		if err := a.saveWechat(wechatSession{}, true); err != nil {
			return err
		}
		w.reset(false)
		a.Connection.Stop()
		a.Messages.Stop()
		return nil
	case "cancel":
		if w.running == nil {
			w.reset(false)
		}
		return nil
	case "notify":
		s := w.session
		if w.running == nil || (in.Enabled && s.Context == "") {
			return errors.New("请先连接微信，并向助手发送一条消息")
		}
		if in.Enabled == (s.ReminderID != "") {
			return nil
		}
		s.ReminderID = ""
		if in.Enabled {
			s.ReminderID = rand.Text()
		}
		return a.saveWechat(s, true)
	}
	return a.loginWechat(ctx, in)
}

// 调用方持有微信锁。长轮询期间临时释放锁，返回时只接受当前代次的结果。
func (a *Service) loginWechat(ctx context.Context, in input) error {
	w := &a.wx
	if w.stopping > 0 {
		return context.Canceled
	}
	if w.running != nil {
		return errors.New("微信已连接，请先断开")
	}
	if in.Action == "login" {
		w.reset(false)
	} else if w.pending.Code == "" || !time.Now().Before(w.until) {
		w.reset(true)
		return nil
	}
	if w.cancel != nil {
		w.cancel()
	}
	w.generation++
	version := w.generation
	op, cancel := context.WithCancel(ctx)
	w.cancel = cancel
	defer cancel()
	client, login := w.transport(), w.pending
	w.Unlock()
	var err error
	var png []byte
	if in.Action == "login" {
		login, err = client.Start(op)
		if err == nil {
			png, err = qrcode.Encode(login.QR, qrcode.Medium, 256)
		}
	} else {
		login.VerifyCode = in.Code
		login, err = client.Poll(op, login)
	}
	w.Lock()
	if version != w.generation {
		return nil
	}
	w.cancel = nil
	if err != nil {
		return err
	}
	if op.Err() != nil {
		return op.Err()
	}
	if in.Action == "login" {
		w.until = time.Now().Add(5 * time.Minute)
		w.qr = base64.StdEncoding.EncodeToString(png)
	}
	if login.Status == "expired" || !time.Now().Before(w.until) {
		w.reset(true)
		return nil
	}
	if login.Status != "confirmed" {
		login.VerifyCode = ""
		w.pending = login
		return nil
	}
	if err = a.saveWechat(wechatSession{Account: login.Account}, true); err != nil {
		return err
	}
	a.startWechat()
	return nil
}

// 调用方持有微信锁。提醒目标随连接一起切换，防止旧队列转给新账号。
func (a *Service) saveWechat(s wechatSession, changeChannel bool) error {
	tx, err := a.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.Account.Token == "" {
		_, err = tx.Exec("DELETE FROM prefs WHERE key='assistant.wechat'")
	} else {
		var raw string
		raw, err = credentials.Encode(s)
		if err == nil {
			_, err = tx.Exec("INSERT OR REPLACE INTO prefs VALUES('assistant.wechat',?)", raw)
		}
	}
	if err != nil {
		return err
	}
	if changeChannel {
		if _, err = tx.Exec("UPDATE deliveries SET state='expired' WHERE channel='wechat' AND state='queued'"); err != nil {
			return err
		}
		if s.ReminderID == "" {
			_, err = tx.Exec("DELETE FROM channels WHERE kind='wechat'")
		} else {
			raw, e := credentials.Encode(notify.Config{Target: s.ReminderID})
			if e != nil {
				return e
			}
			_, err = tx.Exec("INSERT OR REPLACE INTO channels VALUES('wechat',?)", raw)
		}
		if err != nil {
			return err
		}
	}
	if err = tx.Commit(); err == nil {
		a.wx.session = s
	}
	return err
}

// RestoreWechat 在本机服务启动时恢复会话和长轮询。
func (a *Service) RestoreWechat() {
	w := &a.wx
	w.Lock()
	defer w.Unlock()
	if w.running != nil || w.stopping > 0 {
		return
	}
	var raw string
	err := a.DB.QueryRow("SELECT value FROM prefs WHERE key='assistant.wechat'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return
	}
	var s wechatSession
	if err != nil || credentials.Decode(raw, &s) != nil || s.Account.UserID == "" || s.Account.Token == "" {
		a.Connection.Start(time.Now())
		a.Connection.Finish(time.Now(), errors.Join(err, errors.New("restore")))
		w.problem = "无法恢复微信连接，请在原系统账户下启动或重新扫码"
		return
	}
	w.session = s
	a.startWechat()
}

func (a *Service) startWechat() {
	w := &a.wx
	w.pending = weixin.Login{}
	w.qr, w.problem = "", ""
	w.expired = false
	w.revision = rand.Text()
	w.running, w.cancel = context.WithCancel(context.Background())
	a.Messages.Resume()
	w.receivers.Add(1)
	go func(ctx context.Context, client wechatClient, account weixin.Account, cursor string) {
		defer w.receivers.Done()
		a.receiveWechat(ctx, client, account, cursor)
	}(w.running, w.transport(), w.session.Account, w.session.Cursor)
}

// StopWechat 停止接收消息，保留会话供下次启动恢复。
func (a *Service) StopWechat() {
	w := &a.wx
	w.Lock()
	w.stopping++
	w.reset(false)
	w.Unlock()
	// 接收循环会回到会话锁核对代次，必须在锁外等待它释放数据库等资源。
	w.receivers.Wait()
	w.Lock()
	a.Connection.Stop()
	a.Messages.Stop()
	w.stopping--
	w.Unlock()
}

// SendReminder 由调度器调用。微信提醒只能发给当前已授权的会话。
func (a *Service) SendReminder(ctx context.Context, kind string, c notify.Config, text string) error {
	if kind == "qq" {
		return a.SendQQReminder(ctx, c, text)
	}
	if kind != "wechat" {
		return notify.Send(ctx, kind, c, text)
	}
	w := &a.wx
	w.Lock()
	s, run, client := w.session, w.running, w.transport()
	w.Unlock()
	if run == nil || s.Context == "" || !webapi.Match(c.Target, s.ReminderID) {
		return errors.New("微信提醒连接已变更")
	}
	send, cancel := context.WithCancel(run)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	err := client.Send(send, s.Account, s.Account.UserID, s.Context, text)
	if err != nil {
		a.wechatFailure(run, err, "微信提醒投递失败，请先向助手发一条消息")
	}
	return err
}
