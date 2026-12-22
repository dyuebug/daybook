// Package httpserver 提供本机和配对服务共用的 HTTP 边界。
package httpserver

import (
	"net"
	"net/http"
	"time"
)

func New(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr: addr, Handler: handler,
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
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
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
