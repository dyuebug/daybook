// Package reminders 管理通知渠道和持久化投递队列。网络适配器位于 notify。
package reminders

import (
	"database/sql"
	"net/http"
	"sync"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/webapi"
)

// Service 在本机管理接口和调度器之间共享，同一渠道的测试与绑定不能交错。
type Service struct {
	DB               *sql.DB
	QQBindingChanged func()
	testSender       sender
	bindQQ           qqBinder
	pendingTests     sync.Map
	qqPending        qqConfirmation // 仅持有 pendingTests 的 qq 槽位时读写
}

func New(db *sql.DB) *Service {
	return &Service{DB: db, testSender: notify.Send, bindQQ: notify.QQBinding}
}

// ServeHTTP 由本机路由调用。绑定会立即刷新验证码，不能套用普通 JSON 写响应。
func (a *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method + " " + r.URL.Path {
	case "POST /api/qq/bind":
		a.qqBinding(w, r)
	case "POST /api/qq/assistant":
		a.configureQQAssistant(w, r)
	case "GET /api/settings":
		w.Header().Set("Cache-Control", "no-store")
		result, err := a.settings()
		switch r.URL.Query().Get("view") {
		case "summary", "channels":
			delete(result, "pair")
			delete(result, "feed")
			if versions, ok := result["revisions"].(map[string]string); ok {
				delete(versions, "pair")
				delete(versions, "feed")
			}
			if r.URL.Query().Get("view") == "summary" {
				delete(result, "qqAssistant")
				delete(result, "signed")
				delete(result, "revisions")
				delete(result, "deliveries")
			}
		}
		webapi.Result(w, result, err)
	case "POST /api/settings":
		a.updateSettings(w, r)
	default:
		webapi.Fail(w, 404, "接口不存在")
	}
}
