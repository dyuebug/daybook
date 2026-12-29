// Package httpserver 提供本机和配对服务共用的 HTTP 边界。
package httpserver

import (
	"net"
	"net/http"
	"strings"
	"time"

	"daybook/internal/apierror"
)

func New(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr: addr, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// 同时覆盖本机代理和后端。数据包传输保留单独的超时边界。
			for _, prefix := range []string{"/api/knowledge/backups", "/api/knowledge/import", "/api/knowledge/portable"} {
				if strings.HasPrefix(r.URL.Path, prefix) {
					rc := http.NewResponseController(w)
					_ = rc.SetReadDeadline(time.Now().Add(10 * time.Minute))
					_ = rc.SetWriteDeadline(time.Now().Add(20 * time.Minute))
				}
			}
			switch r.Method + " " + r.URL.Path {
			case "POST /api/tasks/ai":
				_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(105 * time.Second))
			case "POST /api/knowledge/ai/test", "POST /api/knowledge/ai/generate", "GET /api/knowledge/integrity":
				// 同时覆盖本机代理和 API，允许完整性检查或模型在 300 秒业务期限后写回结果。
				_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(6 * time.Minute))
			case "POST /api/knowledge/attachments/upload":
				rc := http.NewResponseController(w)
				_ = rc.SetReadDeadline(time.Now().Add(3 * time.Minute))
				_ = rc.SetWriteDeadline(time.Now().Add(4 * time.Minute))
			case "GET /api/knowledge/attachments/file", "GET /api/knowledge/documents/export":
				_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
			}
			handler.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      45 * time.Second,
		IdleTimeout:       time.Minute,
	}
}

func Protect(local bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob:; style-src 'self' 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		if local {
			host, _, _ := net.SplitHostPort(r.Host)
			if host != "localhost" && host != "127.0.0.1" {
				if strings.HasPrefix(r.URL.Path, "/api/system/") {
					apierror.Reply(w, 403, apierror.Forbidden, "主机无效")
					return
				}
				http.Error(w, "invalid host", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// WithDiagnostics 让各入口对非 GET 诊断请求也执行权限和 JSON 错误处理。
// 其他 API 仍使用原有方法匹配，避免改变旧客户端的错误格式。
func WithDiagnostics(mux, api http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/system/") {
			api.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
