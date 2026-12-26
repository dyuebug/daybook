package records

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/webapi"
)

// ServeHTTP 处理本机和配对设备共用的记录接口。
func ServeHTTP(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/countdowns" || strings.HasPrefix(r.URL.Path, "/api/countdowns/") {
		serveCountdowns(db, w, r)
		return
	}
	q := r.URL.Query()
	var result any
	var err error
	switch r.Method + " " + r.URL.Path {
	case "GET /api/list":
		f := Filter{Day: q.Get("day"), Kind: q.Get("kind"), Search: q.Get("q")}
		if q.Has("offset") {
			if f.Offset, err = strconv.Atoi(q.Get("offset")); err != nil {
				webapi.Fail(w, 400, "分页参数无效")
				return
			}
		}
		if q.Has("folderId") {
			folder, e := strconv.ParseInt(q.Get("folderId"), 10, 64)
			if e != nil || len(q["folderId"]) != 1 {
				webapi.Fail(w, 400, "文件夹编号无效")
				return
			}
			f.FolderID = &folder
		}
		result, err = list(db, f, q.Get("direction"), q.Get("tag"))
	case "GET /api/note-folders":
		result, err = folders(db)
	case "POST /api/note-folders/save":
		var folder noteFolder
		if err = webapi.Decode(w, r, &folder); err == nil {
			err = saveFolder(db, &folder)
			result = folder
		}
	case "POST /api/note-folders/delete":
		var p struct{ ID int64 }
		if err = webapi.Decode(w, r, &p); err == nil {
			err = deleteFolder(db, p.ID)
		}
	case "GET /api/metrics":
		result, err = Metrics(db, q.Get("from"), q.Get("to"))
	case "GET /api/ledger":
		result, err = Summary(db, q.Get("from"), q.Get("to"))
	case "POST /api/save":
		var p struct {
			Record
			Tag     *string `json:"tag"`
			Version *int64  `json:"version"`
		}
		if err = webapi.Decode(w, r, &p); err == nil {
			rec := p.Record
			if p.Tag != nil {
				rec.Tag = *p.Tag
			}
			if p.Version != nil {
				if rec.ID != 0 && *p.Version <= 0 {
					webapi.Fail(w, 400, "记录版本无效")
					return
				}
				rec.Version = *p.Version
			}
			if rec.Kind == "water" && rec.ID == 0 && rec.Time == "" {
				rec.Time = time.Now().Format("15:04")
			}
			err = save(db, &rec, p.Tag == nil)
			result = rec
		}
	case "POST /api/check":
		var p struct {
			ID   int64
			Date string
			Done bool
		}
		if err = webapi.Decode(w, r, &p); err == nil {
			err = Mark(db, p.ID, p.Date, p.Done)
		}
	case "POST /api/delete":
		var p struct {
			ID      int64
			Version *int64
		}
		if err = webapi.Decode(w, r, &p); err == nil {
			if p.Version != nil {
				err = deleteNote(db, p.ID, *p.Version)
			} else if p.ID > 0 && p.ID <= finance.RecordOffset {
				// 倒数日需与其偏好一并删除，其他记录沿用旧接口。
				err = deleteCountdown(db, p.ID, false)
				if errors.Is(err, errCountdownMissing) {
					err = finance.DeleteRecord(db, p.ID)
				}
			} else {
				err = finance.DeleteRecord(db, p.ID)
			}
		}

	default:
		webapi.Fail(w, 404, "接口不存在")
		return
	}
	if errors.Is(err, errNoteConflict) {
		webapi.Fail(w, http.StatusConflict, err.Error())
		return
	}
	var dbErr interface{ Code() int }
	if errors.As(err, &dbErr) {
		webapi.Fail(w, http.StatusInternalServerError, "数据库操作失败，请稍后重试")
		return
	}
	webapi.Result(w, result, err)
}
