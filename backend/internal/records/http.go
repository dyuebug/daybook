package records

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/webapi"
)

// ServeHTTP 保留直接调用入口，默认按配对端的权限处理。
func ServeHTTP(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	ServeWithAccess(db, false, w, r)
}

// ServeWithAccess 使用监听入口提供的本机权限，不接受客户端指定。
func ServeWithAccess(db *sql.DB, local bool, w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/countdowns" || strings.HasPrefix(r.URL.Path, "/api/countdowns/") {
		serveCountdowns(db, w, r)
		return
	}
	q := r.URL.Query()
	var result any
	var err error
	switch r.Method + " " + r.URL.Path {
	case "GET /api/health", "POST /api/health":
		result, err = healthHTTP(db, local, w, r)
	case "GET /api/list":
		if q.Get("view") == "home" {
			var tx *sql.Tx
			if tx, err = db.BeginTx(r.Context(), nil); err == nil {
				defer tx.Rollback()
				result, err = CalendarDay(tx, q.Get("day"), []string{"task", "habit", "health", "note"})
			}
			break
		}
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
	case "GET /api/notes/detail":
		serveNoteDetail(db, w, r)
		return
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
		if q.Get("view") == "home" {
			if !finance.Ready(db) {
				webapi.Reply(w, map[string]bool{"ready": false})
				return
			}
			privacy, precision := finance.DisplaySettings(db)
			out := map[string]any{"ready": true, "privacy": privacy, "precision": precision}
			if !privacy && q.Get("mask") != "1" {
				var totals LedgerSummary
				totals, err = Summary(db, q.Get("day"), q.Get("day"))
				out["expense"], out["income"] = totals.Expense, totals.Income
			}
			result = out
		} else {
			result, err = Summary(db, q.Get("from"), q.Get("to"))
		}
	case "POST /api/save":
		var p struct {
			Record
			Instance     string  `json:"instance"`
			HabitVersion *int64  `json:"habitVersion"`
			Tag          *string `json:"tag"`
			Version      *int64  `json:"version"`
			TaskVersion  *int64  `json:"taskVersion"`
		}
		if err = webapi.Decode(w, r, &p); err == nil {
			rec := p.Record
			if p.HabitVersion != nil {
				if rec.Kind != "habit" || rec.ID <= 0 || *p.HabitVersion <= 0 {
					webapi.Fail(w, 400, "习惯版本无效")
					return
				}
				rec.HabitVersion = *p.HabitVersion
			}
			if p.TaskVersion != nil {
				if rec.Kind != "task" || rec.ID <= 0 || *p.TaskVersion <= 0 {
					webapi.Fail(w, 400, "待办版本无效")
					return
				}
				rec.TaskVersion = *p.TaskVersion
			}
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
			if p.Instance != "" || rec.Kind == "task" && rec.RequestID != "" {
				err = saveQuickTask(db, &rec, p.Instance)
			} else {
				err = save(db, &rec, p.Tag == nil)
			}
			result = rec
		}
	case "POST /api/check":
		var p struct {
			ID           int64
			Date         string
			Done         bool
			TaskVersion  *int64
			HabitVersion *int64
		}
		if err = webapi.Decode(w, r, &p); err == nil {
			if p.HabitVersion != nil {
				if p.TaskVersion != nil || *p.HabitVersion <= 0 {
					err = tasks.ErrInvalid
				} else {
					err = withHabitVersion(db, p.ID, *p.HabitVersion, func(tx *sql.Tx) error {
						return tasks.MarkHabit(tx, p.ID, p.Date, p.Done)
					})
				}
			} else if p.TaskVersion == nil {
				err = Mark(db, p.ID, p.Date, p.Done)
			} else if *p.TaskVersion < 1 || (p.Date != "" && !ValidDate(p.Date)) {
				err = tasks.ErrInvalid
			} else {
				err = tasks.MarkVersion(db, p.ID, *p.TaskVersion, p.Done)
			}
		}
	case "POST /api/delete":
		var p struct {
			ID           int64
			Version      *int64
			TaskVersion  *int64
			HabitVersion *int64
		}
		if err = webapi.Decode(w, r, &p); err == nil {
			if p.HabitVersion != nil {
				if p.TaskVersion != nil || p.Version != nil || *p.HabitVersion <= 0 {
					err = tasks.ErrInvalid
				} else {
					err = tasks.SoftDeleteHabit(db, p.ID, *p.HabitVersion)
				}
			} else if p.TaskVersion != nil && p.Version != nil {
				err = tasks.ErrInvalid
			} else if p.TaskVersion != nil {
				_, err = tasks.SoftDelete(db, p.ID, *p.TaskVersion)
			} else if p.Version != nil {
				err = deleteNote(db, p.ID, *p.Version)
			} else {
				err = deleteLegacyRecord(db, p.ID)
			}
		}

	default:
		webapi.Fail(w, 404, "接口不存在")
		return
	}
	if r.URL.Path == "/api/health" {
		switch {
		case errors.Is(err, errLocalWaterGoal):
			webapi.Fail(w, http.StatusForbidden, err.Error())
			return
		case errors.Is(err, tasks.ErrNotFound):
			webapi.Fail(w, http.StatusNotFound, "健康记录不存在")
			return
		case errors.Is(err, tasks.ErrConflict):
			webapi.Fail(w, http.StatusConflict, "健康记录、关联习惯或请求已变更，请刷新后核对")
			return
		case err == tasks.ErrInvalid:
			webapi.Fail(w, http.StatusBadRequest, "健康记录或查询参数无效")
			return
		}
	}
	if errors.Is(err, errNoteConflict) || errors.Is(err, tasks.ErrConflict) {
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

func deleteLegacyRecord(db *sql.DB, id int64) error {
	if id > 0 && id <= finance.RecordOffset {
		var kind string
		if err := db.QueryRow("SELECT kind FROM records WHERE id=?", id).Scan(&kind); err != nil && err != sql.ErrNoRows {
			return err
		}
		if kind == "habit" {
			return tasks.SoftDeleteHabit(db, id, 0)
		}
		if kind == "health" {
			return tasks.ErrConflict // 扩展测量必须校验版本
		}
		if legacyHealthKind(kind) {
			return deleteLegacyHealth(db, id)
		}
		// 已软删除的待办也由任务模块处理，禁止再次删除时落入物理删除分支。
		if handled, err := tasks.DeleteLegacy(db, id); handled || err != nil {
			return err
		}
		if err := deleteCountdown(db, id, false); !errors.Is(err, errCountdownMissing) {
			return err
		}
	}
	return finance.DeleteRecord(db, id)
}
