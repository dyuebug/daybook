package webapi

import (
	"database/sql"
	"net/http"
	"net/url"
	"strings"

	"daybook/internal/apierror"

	"daybook/backend/internal/storage"
)

// Guard 仅用于 /api/。订阅使用独立令牌，不能要求日历客户端携带配对头。
func Guard(db *sql.DB, local bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		deny := func(status int, message string) {
			if strings.HasPrefix(r.URL.Path, "/api/system/") {
				apierror.Reply(w, status, apierror.Forbidden, message)
				return
			}
			Fail(w, status, message)
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != r.Host {
				deny(403, "来源无效")
				return
			}
		}
		if r.Header.Get("X-Daybook") != "1" {
			deny(403, "请求无效")
			return
		}
		if !local {
			pair := storage.Pref(db, "pair")
			if pair == "" || !Match(r.Header.Get("Authorization"), "Bearer "+pair) {
				deny(401, "请输入电脑端的配对码")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
