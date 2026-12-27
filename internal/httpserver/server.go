// Package httpserver 提供本机和配对服务共用的 HTTP 边界。
package httpserver

import (
	"net"
	"net/http"
	"strings"
	"time"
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
			case "POST /api/knowledge/ai/test", "POST /api/knowledge/ai/generate":
				// 本机代理和 API 都需覆盖模型最长 300 秒及请求传输时间。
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
				http.Error(w, "invalid host", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
