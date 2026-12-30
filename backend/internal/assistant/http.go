// Package assistant 为本机工作台与微信私聊提供同一套对话和记录服务。
package assistant

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"daybook/backend/internal/jobs"
	"daybook/backend/internal/notify"
	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

// Service 由本机服务创建并长期持有。网页和微信共用一份会话写锁。
type Service struct {
	WechatHandle         func(context.Context, WechatInput) (WechatResult, error)
	Connection, Messages *jobs.Job
	DB                   *sql.DB
	mu                   sync.Mutex
	wx                   wechatRuntime
	qq                   qqRuntime
	modelTransport       http.RoundTripper
	lastModelIssue       atomic.Pointer[modelIssue]
	qqReply              func(context.Context, notify.Config, string, string) error
}

type configSnapshot struct {
	Instance, Agent, Welcome string
}

var errConfigChanged = errors.New("助手设置或数据实例已变化，请保留输入后刷新核对")

type input struct {
	Expected                                                                 *configSnapshot
	RequestID                                                                string
	scope                                                                    string
	connectionRevision                                                       string
	Action, Agent, Model, Welcome, Code, Text, Name, Data, Title, Date, Time string
	Provider, BaseURL, APIKey                                                string
	ClearAPIKey                                                              bool
	ID                                                                       json.RawMessage
	Enabled                                                                  bool
}

type workspace struct {
	state
	Wechat       wechatView       `json:"wechat"`
	QQ           qqView           `json:"qq"`
	ModelService modelServiceView `json:"modelService"`
	Models       []string         `json:"models,omitempty"`
	Agents       []profile        `json:"agents"`
	Docs         []records.Record `json:"docs"`
	Tasks        []records.Record `json:"tasks"`
	Commands     []commandInfo    `json:"commands"`
	Messages     []chatLine       `json:"messages,omitempty"`
	Document     *records.Record  `json:"document,omitempty"`
}

// ServeHTTP 只在路由层完成本机权限校验后调用。操作成功时返回最新工作台。
func (a *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/assistant/models" {
		a.serveModels(w, r)
		return
	}
	if view := r.URL.Query().Get("view"); view == "connections" || view == "wechat" {
		a.serveConnections(w, r, view == "wechat")
		return
	}
	out := workspace{Agents: profiles, Commands: commands}
	var err error
	if r.Method == "POST" {
		var in input
		if err = webapi.Decode(w, r, &in); err != nil {
			webapi.Fail(w, 400, err.Error())
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(110 * time.Second))
		if err = a.applyAction(r.Context(), in, &out); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, errConfigChanged) {
				status = http.StatusConflict
			}
			webapi.Fail(w, status, err.Error())
			return
		}
	}
	if out.state, err = a.readState(); err != nil {
		webapi.Fail(w, 500, err.Error())
		return
	}
	if out.Docs, err = a.searchDocuments("", 50, 200); err != nil {
		webapi.Fail(w, 500, "无法读取助手文档")
		return
	}
	if out.Tasks, err = a.tasks(); err != nil {
		webapi.Fail(w, 500, "无法读取待办")
		return
	}
	out.Ledgers = nil
	out.Wechat = a.wechatStatus()
	out.QQ = a.qqStatus()
	if out.ModelService, err = a.modelService(out.Model); err != nil {
		webapi.Fail(w, 500, err.Error())
		return
	}
	webapi.Reply(w, out)
}

func (a *Service) applyAction(ctx context.Context, in input, out *workspace) error {
	id, _ := strconv.ParseInt(strings.Trim(string(in.ID), "\""), 10, 64)
	switch in.Action {
	case "login", "poll", "cancel", "disconnect", "notify":
		return a.wechatAction(ctx, in)
	case "qq-disconnect":
		return a.disconnectQQ()
	case "qq-connect":
		return a.connectQQ()
	case "model-service":
		c := modelServiceConfig{Provider: in.Provider, BaseURL: in.BaseURL, Model: in.Model, APIKey: in.APIKey}
		if c.APIKey == "" && !in.ClearAPIKey {
			c.APIKey = "__KEEP__"
		}
		return a.saveModelService(c)
	case "model-test":
		s, err := a.readState()
		if err != nil {
			return err
		}
		_, err = a.askModel(ctx, s.Model, []modelLine{{Role: "user", Content: "请只回复：连接成功"}})
		return err
	case "model-list":
		c := modelServiceConfig{Provider: in.Provider, BaseURL: in.BaseURL, Model: in.Model, APIKey: in.APIKey}
		if c.APIKey == "" && !in.ClearAPIKey {
			previous, err := a.readModelService(c.Model)
			if err == nil && previous.Provider == c.Provider && previous.BaseURL == strings.TrimRight(strings.TrimSpace(c.BaseURL), "/") {
				c.APIKey = previous.APIKey
			}
		}
		models, err := a.fetchModels(ctx, c)
		if err != nil {
			return err
		}
		out.Models = models
		return nil
	case "model-service-clear":
		_, err := a.changeModels(ctx, func(set *modelSet) error {
			if set.ID == "" {
				return nil
			}
			return set.apply(modelAction{Action: "delete", ID: set.ID})
		})
		return err
	case "task":
		if in.Time != "" {
			now, err := a.taskTime(time.Now())
			if err != nil {
				return err
			}
			if err := checkTaskReminder(in.Date, in.Time, now); err != nil {
				return err
			}
		}
		return records.Save(a.DB, &records.Record{Kind: "task", Title: in.Title, Date: in.Date, Time: in.Time, Remind: in.Time != ""})
	case "done":
		_, err := a.setTaskDone(id, in.Enabled)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("待办不存在")
		}
		return err
	case "import":
		_, err := a.importDocument(in.Name, in.Text)
		return err
	case "image":
		s, err := a.readState()
		if err != nil {
			return err
		}
		return a.importImage(ctx, s.Model, in.Name, in.Data)
	case "document":
		d, err := a.document(id)
		out.Document = &d
		return err
	case "session":
		var key string
		if json.Unmarshal(in.ID, &key) != nil || key == "" || json.Unmarshal([]byte(storage.Pref(a.DB, "assistant.session."+key)), &out.Messages) != nil {
			return errors.New("未找到该存档")
		}
		return nil
	case "configure", "chat":
		if !a.mu.TryLock() {
			return errors.New("助手正在处理上一条消息，请稍后重试")
		}
		defer a.mu.Unlock()
		_, err := a.run(ctx, in, "web", false)
		return err
	}
	return errors.New("未知助手操作")
}
