package backend

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"daybook/backend/internal/agent"
	"daybook/backend/internal/assistant"
	"daybook/backend/internal/finance"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

func (a *App) agentHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !a.local || a.assistant == nil {
		webapi.Fail(w, 403, "请在本机使用智能工作区")
		return
	}
	e := agent.Engine{DB: a.db, Domain: a, Model: a.assistant, Identity: agent.Identity{Channel: "web", Subject: "local", Instance: storage.Pref(a.db, "tasks.instance")}}
	var p agent.Plan
	var err error
	if r.Method == "POST" {
		var m agent.Message
		if webapi.Decode(w, r, &m) != nil {
			webapi.Fail(w, 400, "请检查请求内容")
			return
		}
		if m.Text != "" {
			found, readErr := a.assistant.ContainsModelSecret(m.Text)
			if found {
				webapi.Fail(w, 400, "请勿输入模型凭据")
				return
			}
			if readErr != nil && m.ModelID != "local" {
				webapi.Fail(w, 503, "无法核对模型设置，请使用本机规则")
				return
			}
		}
		if pair := storage.Pref(a.db, "pair"); pair != "" && strings.Contains(m.Text, pair) {
			webapi.Fail(w, 400, "请勿输入配对信息")
			return
		}
		p, err = e.Handle(r.Context(), m)
	} else if request := r.URL.Query().Get("requestId"); request != "" {
		p, err = e.Lookup(request)
	} else {
		var h agent.History
		h, err = e.History()
		if err == nil {
			if a.agentPrivate() {
				for i := range h.Plans {
					h.Plans[i].Protect(assistant.IsLedgerInput(h.Plans[i].Text))
				}
			}
			webapi.Reply(w, h)
			return
		}
	}
	switch {
	case err == nil:
		if a.agentPrivate() {
			p.Protect(assistant.IsLedgerInput(p.Text))
		}
		webapi.Reply(w, p)
	case errors.Is(err, agent.ErrInput):
		webapi.Fail(w, 400, agent.ErrInput.Error())
	case errors.Is(err, agent.ErrConflict):
		webapi.Fail(w, 409, agent.ErrConflict.Error())
	case errors.Is(err, agent.ErrForbidden):
		webapi.Fail(w, 403, agent.ErrForbidden.Error())
	case errors.Is(err, sql.ErrNoRows):
		webapi.Fail(w, 404, "尚未查到此请求，请稍后核对")
	default:
		webapi.Fail(w, 503, agent.ErrUnknown.Error())
	}
}
func (a *App) agentPrivate() bool {
	tx, err := a.db.Begin()
	if err != nil {
		return true
	}
	defer tx.Rollback()
	enabled, err := finance.AllowSearch(context.Background(), tx)
	return err != nil || !enabled
}
