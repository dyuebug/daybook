// Package site 将独立的界面文件和同源 API 组合到一个浏览器入口。
package site

import (
	"io/fs"
	"net/http"

	"daybook/internal/httpserver"
)

func Handler(files fs.FS, api http.Handler, local bool) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /api/", api)
	mux.Handle("POST /api/", api)
	mux.Handle("GET /calendar/", api)
	mux.Handle("GET /", httpserver.Protect(local, http.FileServerFS(files)))
	return httpserver.WithDiagnostics(mux, api)
}
