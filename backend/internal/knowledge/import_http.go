package knowledge

import (
	"database/sql"
	"errors"
	"net/http"
	"os"
	"sync"
	"sync/atomic"

	"daybook/backend/internal/webapi"
)

type importProgress struct {
	done  atomic.Int64
	total atomic.Int64
}

// 仅在请求有效期保留计数，不缓存文件、路径或文档内容。
var importJobs sync.Map

func importHTTP(db *sql.DB, dir string, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "GET" && r.URL.Path == "/api/knowledge/import/progress" {
		var count, total int64
		if item, ok := importJobs.Load(r.URL.Query().Get("id")); ok {
			job := item.(*importProgress)
			count, total = job.done.Load(), job.total.Load()
		}
		webapi.Reply(w, map[string]int64{"done": count, "total": total})
		return
	}
	commit := r.URL.Path == "/api/knowledge/import/apply"
	if r.Method != "POST" || !commit && r.URL.Path != "/api/knowledge/import/preview" {
		replyError(w, sql.ErrNoRows)
		return
	}
	result, err := runImport(db, dir, w, r, commit)
	if err != nil {
		var invalid importDataError
		switch {
		case errors.As(err, &invalid):
			webapi.Fail(w, 400, invalid.Error())
		case errors.Is(err, errRequestSize):
			webapi.Fail(w, 413, "超出导入上限，请拆分文件后重试")
		case errors.Is(err, errConflict):
			webapi.Fail(w, 409, "文件或目标内容已变化，请重新预览后确认")
		default:
			replyError(w, err)
		}
		return
	}
	webapi.Reply(w, result)
}

func runImport(db *sql.DB, dir string, w http.ResponseWriter, r *http.Request, commit bool) (any, error) {
	// 允许完整 256 MiB ZIP 另带少量 multipart 封装。
	const limit = importRequestLimit + (1 << 20)
	if r.ContentLength > limit {
		return nil, errRequestSize
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			return nil, errRequestSize
		}
		return nil, badImport("导入请求不完整或文件过多")
	}
	form := r.MultipartForm
	defer form.RemoveAll()
	if len(form.File) != 1 {
		return nil, errInput
	}
	var bytes int64
	for _, file := range form.File["file"] {
		bytes += file.Size
		if bytes > importRequestLimit {
			return nil, errRequestSize
		}
	}
	for _, values := range form.Value {
		if len(values) != 1 || len(values[0]) > 256 {
			return nil, errInput
		}
	}
	opt := importOptions{r.PostForm.Get("bookId"), r.PostForm.Get("parentId"), r.PostForm.Get("strategy")}
	if opt.Strategy == "" {
		opt.Strategy = "rename"
	}
	if !commit {
		tmp, err := os.MkdirTemp("", "daybook-import-")
		if err != nil {
			return nil, err
		}
		defer os.Remove(tmp)
		dir = tmp
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var s importSource
	ok := false
	defer func() { s.cleanup(root, ok) }()
	job := new(importProgress)
	if id := r.PostForm.Get("jobId"); id != "" && commit {
		if _, old := importJobs.LoadOrStore(id, job); old {
			return nil, errConflict
		}
		defer importJobs.Delete(id)
	}
	if err := s.parse(r.Context(), root, form.File["file"]); err != nil {
		return nil, err
	}
	result, err := execute(r.Context(), db, func(tx *sql.Tx) (any, error) {
		p, err := s.plan(tx, opt)
		if err != nil {
			return nil, err
		}
		if commit {
			if p.Token != r.PostForm.Get("token") {
				return nil, errConflict
			}
			confirm := "IMPORT"
			if p.Overwrite > 0 {
				confirm = "OVERWRITE"
			}
			if r.PostForm.Get("confirm") != confirm {
				return nil, badImport("请先确认导入及覆盖范围")
			}
		}
		if err := s.preview(r.Context(), &p); err != nil {
			return nil, err
		}
		if commit {
			job.total.Store(int64(p.Documents - p.Skipped))
			if err := s.apply(tx, &p, opt, job); err != nil {
				return nil, err
			}
		}
		return p, nil
	})
	ok = commit && err == nil
	return result, err
}
