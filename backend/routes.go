// Package backend 组合独立 API 与单程序共用的业务服务和访问边界。
package backend

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/assistant"
	"daybook/backend/internal/finance"
	"daybook/backend/internal/ical"
	"daybook/backend/internal/jobs"
	"daybook/backend/internal/knowledge"
	"daybook/backend/internal/records"
	"daybook/backend/internal/reminders"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/webapi"
	"daybook/internal/httpserver"
)

// 保留原有 Go 类型名和 JSON 字段，具体实现由记录模块维护。
type Record = records.Record
type Filter = records.Filter
type Metric = records.Metric

// App 为每个监听入口固定权限。只有本机实例启动后台任务。
type App struct {
	automationGate automationControl
	devResources   string
	sharing        shareStatus
	jobs           *jobs.Registry
	assets         string
	db             *sql.DB
	local          bool
	assistant      *assistant.Service
	calendarAI     *calendarAIState
	knowledgeAI    knowledge.AIService
	reminders      *reminders.Service
}

func newApp(db *sql.DB, local bool) *App {
	a := &App{db: db, local: local}
	if local {
		a.jobs = jobs.NewRegistry()
		a.assistant = &assistant.Service{DB: db, Connection: a.jobs.Wechat, Messages: a.jobs.Messages}
		a.assistant.WechatHandle = a.handleWechat
		a.calendarAI = &calendarAIState{clock: time.Now}
		a.reminders = reminders.New(db)
		a.reminders.QQBindingChanged = a.assistant.RefreshQQBinding
	}
	return a
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /calendar/{token}", func(w http.ResponseWriter, r *http.Request) {
		ical.ServeFeed(a.db, w, r)
	})
	api := webapi.Guard(a.db, a.local, http.HandlerFunc(a.api))
	mux.Handle("GET /api/", api)
	mux.Handle("POST /api/", api)
	return httpserver.Protect(a.local, httpserver.WithDiagnostics(mux, api))
}

func (a *App) api(w http.ResponseWriter, r *http.Request) {
	// 旧客户端可省略。首页的跨模块请求必须仍指向挂载时的数据实例。
	if id := r.Header.Get("X-Daybook-Instance"); id != "" && id != storage.Pref(a.db, "tasks.instance") {
		webapi.Fail(w, http.StatusConflict, "数据实例已变化，请刷新后核对")
		return
	}
	switch r.URL.Path {
	case "/api/links":
		a.linksHTTP(w, r)
		return
	case "/api/notifications", "/api/automation", "/api/preferences":
		if !a.local {
			webapi.Fail(w, http.StatusForbidden, "通知管理与个人偏好仅限本机使用")
			return
		}
		switch r.URL.Path {
		case "/api/notifications":
			a.notificationsHTTP(w, r)
		case "/api/automation":
			a.automationHTTP(w, r)
		case "/api/preferences":
			a.preferencesHTTP(w, r)
		}
		return
	}
	if r.URL.Path == "/api/agent" {
		a.agentHTTP(w, r)
		return
	}
	if r.URL.Path == "/api/discover" {
		a.discover(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/system/") {
		a.system(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/calendar/") {
		a.calendarHTTP(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/tasks/") && strings.HasSuffix(r.URL.Path, "/documents") {
		knowledge.WithInstance(a.db, w, r, "", func() { tasks.ServeHTTP(a.db, w, r) })
		return
	}
	if r.URL.Path == "/api/tasks/ai" {
		var provider tasks.AIProvider
		if a.local && a.assistant != nil {
			provider = a.assistant
		}
		tasks.ServeAI(a.db, provider, w, r)
		return
	}
	if r.URL.Path == "/api/tasks" || strings.HasPrefix(r.URL.Path, "/api/tasks/") {
		tasks.ServeHTTP(a.db, w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/knowledge/ai/") {
		if !a.local {
			webapi.Fail(w, 403, "请在本机使用知识库 AI")
			return
		}
		a.knowledgeAI.Serve(a.db, w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/knowledge/") {
		knowledge.ServeKnowledge(a.db, a.assets, a.local, w, r)
		return
	}
	if r.Method == "POST" && (r.URL.Path == "/api/finance/parse" || r.URL.Path == "/api/finance/confirm" || r.URL.Path == "/api/finance/advisor") {
		service := a.assistant
		if !a.local {
			service = &assistant.Service{DB: a.db}
		}
		if r.URL.Path == "/api/finance/advisor" {
			service.ServeAdvisor(w, r, a.local)
			return
		}
		service.ServeLedgerDraft(w, r, a.local)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/finance/") {
		finance.ServeHTTP(a.db, a.local, w, r)
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /api/info":
		goal, _ := strconv.Atoi(storage.Pref(a.db, "goal"))
		now := time.Now()
		privacy, precision := finance.DisplaySettings(a.db)
		loc, err := tasks.Location(a.db)
		if err != nil {
			webapi.Fail(w, 500, "读取个人时区失败")
			return
		}
		webapi.Reply(w, map[string]any{
			"today": now.Format(time.DateOnly), "clock": now.Format("15:04"), "local": a.local, "goal": goal,
			"habitHealthVersion": 1, "habitToday": now.In(loc).Format(time.DateOnly), "habitTimezone": loc.String(), "instance": storage.Pref(a.db, "tasks.instance"),
			"ledgerPrivacy": privacy, "ledgerPrecision": precision,
		})
	case "GET /api/assistant", "POST /api/assistant", "GET /api/assistant/models", "POST /api/assistant/models":
		if !a.local {
			webapi.Fail(w, 403, "请在电脑端管理助手")
			return
		}
		a.assistant.ServeHTTP(w, r)
	case "GET /api/settings", "POST /api/settings", "POST /api/qq/bind", "POST /api/qq/assistant":
		if !a.local {
			webapi.Fail(w, 403, "请在电脑端管理设置")
			return
		}
		a.reminders.ServeHTTP(w, r)
	default:
		records.ServeWithAccess(a.db, a.local, w, r)
	}
}
