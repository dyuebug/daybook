package assistant

import (
	"context"
	"errors"
	"net/http"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

var errSessionChanged = errors.New("实例或微信身份已变化，请刷新状态后再操作")

// 设置页只读取必要的连接摘要。工作台中的会话、任务和文档不随状态轮询返回。
func (a *Service) serveConnections(w http.ResponseWriter, r *http.Request, wechat bool) {
	w.Header().Set("Cache-Control", "no-store")
	instance := storage.Pref(a.DB, "tasks.instance")
	var action string
	if r.Method == http.MethodPost {
		var p struct {
			Instance, Action, Code, Revision string
			Enabled                          bool
			Policy                           wechatPolicy
		}
		if err := webapi.Decode(w, r, &p); err != nil {
			webapi.Fail(w, 400, "请检查连接操作参数")
			return
		}
		if !webapi.Match(p.Instance, instance) {
			webapi.Fail(w, 409, errSessionChanged.Error())
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(110 * time.Second))
		action = p.Action
		var err error
		if wechat {
			if p.Revision == "" {
				webapi.Fail(w, 409, errSessionChanged.Error())
				return
			}
			switch action {
			case "policy", "revoke", "end-session":
				err = a.updateWechatPolicy(p.Instance, p.Revision, action, p.Policy)
			case "login", "poll", "cancel", "disconnect", "notify":
				err = a.wechatAction(r.Context(), input{Action: action, Code: p.Code, Enabled: p.Enabled, connectionRevision: p.Revision})
			case "test":
				err = a.testWechat(r.Context(), p.Revision)
			default:
				webapi.Fail(w, 400, "未知微信操作")
				return
			}
		} else {
			switch action {
			case "qq-connect":
				err = a.connectQQ()
			case "qq-disconnect":
				err = a.disconnectQQ()
			default:
				webapi.Fail(w, 400, "未知 QQ 操作")
				return
			}
		}
		if err != nil {
			if errors.Is(err, errSessionChanged) {
				webapi.Fail(w, 409, err.Error())
			} else if action == "test" || errors.Is(err, errWechatPolicy) {
				webapi.Fail(w, 400, err.Error())
			} else if wechat {
				webapi.Fail(w, 400, "未能完成微信操作，请检查网络、扫码状态和配对码后刷新")
			} else {
				webapi.Fail(w, 400, "未能完成 QQ 操作，请检查小助手的私聊绑定后刷新")
			}
			return
		}
	}
	wx := a.wechatStatus()
	if !wechat {
		wx.QR = ""
	}
	qq := a.qqStatus()
	if qq.Error != "" {
		qq.Error = "QQ 连接异常，请核对绑定和网络后重试"
	}
	set, err := readModels(a.DB, "")
	model := ""
	if wechat && err == nil && !set.Disabled {
		err = set.validateRoutes(true)
	}
	if err == nil && !set.Disabled {
		model = set.Model
		if wechat {
			if profile := set.find(set.Routes["agent"].ModelID); profile != nil {
				model = profile.Model
			}
		}
	}
	webapi.Reply(w, map[string]any{"instance": instance, "wechat": wx, "qq": qq, "model": model, "modelError": err != nil, "action": action})
}

// 测试只投递固定文本到当前已授权的微信私聊，不需要开启定时提醒。
func (a *Service) testWechat(ctx context.Context, revision string) error {
	w := &a.wx
	w.Lock()
	if w.revision != revision {
		w.Unlock()
		return errSessionChanged
	}
	session, run := w.session, w.running
	if run == nil || session.Context == "" || session.Account.UserID == "" || session.Account.Token == "" {
		w.Unlock()
		return errors.New("请先绑定微信并向助手私聊一条消息")
	}
	if w.testing {
		w.Unlock()
		return errors.New("微信正在发送测试消息，请稍候")
	}
	w.testing = true
	client := w.transport()
	w.Unlock()
	defer func() {
		w.Lock()
		if w.running == run {
			w.testing = false
		}
		w.Unlock()
	}()

	send, cancel := context.WithTimeout(run, 15*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	const problem = "微信测试发送未获确认，请检查接收端"
	if err := client.Send(send, session.Account, session.Account.UserID, session.Context, notify.TestMessage); err != nil {
		a.wechatFailure(run, err, problem)
		return errors.New("微信未确认接收，请核对私聊结果后再试")
	}
	w.Lock()
	defer w.Unlock()
	if w.running != run {
		return errSessionChanged
	}
	if w.problem == problem {
		w.problem = ""
	}
	return nil
}
