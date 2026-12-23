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
	"time"

	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

// Service 由本机服务创建并长期持有。网页和微信共用一份会话写锁。
type Service struct {
	DB             *sql.DB
	mu             sync.Mutex
	wx             wechatRuntime
	modelTransport http.RoundTripper
}

type input struct {
	Action, Agent, Model, Welcome, Code, Text, Name, Data, Title, Date, Time string
	ID                                                                       json.RawMessage
	Enabled                                                                  bool
}

type workspace struct {
	state
	Wechat   wechatView       `json:"wechat"`
	Agents   []profile        `json:"agents"`
	Docs     []records.Record `json:"docs"`
	Tasks    []records.Record `json:"tasks"`
	Commands []commandInfo    `json:"commands"`
	Messages []chatLine       `json:"messages,omitempty"`
	Document *records.Record  `json:"document,omitempty"`
}

// ServeHTTP 只在路由层完成本机权限校验后调用。操作成功时返回最新工作台。
func (a *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
			webapi.Fail(w, 400, err.Error())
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
	out.Wechat = a.wechatStatus()
	webapi.Reply(w, out)
}

func (a *Service) applyAction(ctx context.Context, in input, out *workspace) error {
	id, _ := strconv.ParseInt(strings.Trim(string(in.ID), "\""), 10, 64)
	switch in.Action {
	case "login", "poll", "cancel", "disconnect", "notify":
		return a.wechatAction(ctx, in)
	case "task":
		if in.Time != "" && in.Date+" "+in.Time <= time.Now().Format("2006-01-02 15:04") {
			return errors.New("提醒时间已过")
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
