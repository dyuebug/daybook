package tasks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/webapi"
)

type taskView struct {
	Task
	DueUnix       *int64 `json:"dueUnix"`
	DueNow        bool   `json:"dueNow"`
	Overdue       bool   `json:"overdue"`
	CompletedDate string `json:"completedDate,omitempty"`
	UndoToken     string `json:"undoToken,omitempty"`
}

func view(t Task, now time.Time) taskView {
	out := taskView{Task: t}
	if t.CompletedAt != nil {
		out.CompletedDate = time.Unix(*t.CompletedAt, 0).In(now.Location()).Format(time.DateOnly)
	}
	if t.DueDate == "" {
		return out
	}
	active := t.Status != Done && t.DeletedAt == nil && t.ArchivedAt == nil
	if t.DueTime == "" {
		out.Overdue = active && t.DueDate < now.Format(time.DateOnly)
	} else if due, err := TimePoint(t.DueDate, t.DueTime, now.Location()); err == nil {
		// 分钟精度的任务在整分钟内展示为「到期」。切换时区导致的无效旧时间继续显示原文。
		stamp := due.Unix()
		out.DueUnix = &stamp
		out.DueNow = active && now.Unix() >= stamp && now.Unix() < stamp+60
		out.Overdue = active && now.Unix() >= stamp+60
	}
	return out
}

// ServeHTTP 位于应用统一的同源检查和配对 Guard 之后。
func ServeHTTP(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	value, err := handle(db, w, r)
	switch {
	case err == nil:
		webapi.Reply(w, value)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		webapi.Fail(w, http.StatusRequestTimeout, "读取已取消或超时")
	case errors.Is(err, ErrInvalid):
		webapi.Fail(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrConflict):
		webapi.Fail(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrNotFound):
		webapi.Fail(w, http.StatusNotFound, err.Error())
	default:
		webapi.Fail(w, http.StatusInternalServerError, "待办操作失败，请稍后重试")
	}
}

func route(path string) (string, int64, error) {
	if path == "/api/tasks/templates" {
		return "templates", 0, nil
	}
	if path == "/api/tasks" {
		return "collection", 0, nil
	}
	if path == "/api/tasks/lists" {
		return "lists", 0, nil
	}
	if path == "/api/tasks/batch" {
		return "batch", 0, nil
	}
	if path == "/api/tasks/catalog" {
		return "catalog", 0, nil
	}
	if path == "/api/tasks/alerts" {
		return "alerts", 0, nil
	}
	if path == "/api/tasks/calendar" {
		return "calendar", 0, nil
	}
	if path == "/api/tasks/unscheduled" {
		return "unscheduled", 0, nil
	}
	if path == "/api/tasks/layout" {
		return "layout", 0, nil
	}
	if path == "/api/tasks/focus" {
		return "focus", 0, nil
	}
	if path == "/api/tasks/habit-report" || path == "/api/tasks/habit-export" {
		return "habit-report", 0, nil
	}
	if path == "/api/tasks/awards" {
		return "awards", 0, nil
	}
	if path == "/api/tasks/habits" {
		return "habits", 0, nil
	}
	if path == "/api/tasks/links" {
		return "links", 0, nil
	}
	if path == "/api/tasks/insights" {
		return "insights", 0, nil
	}
	raw, op, hasOp := strings.Cut(strings.TrimPrefix(path, "/api/tasks/"), "/")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
		return "", 0, ErrNotFound
	}
	if !hasOp {
		return "item", id, nil
	}
	switch op {
	case "copy", "delete", "restore", "repeat", "alerts", "time-block", "children", "relations", "activity", "documents":
		return op, id, nil
	default:
		return "", 0, ErrNotFound
	}
}

func handle(db *sql.DB, w http.ResponseWriter, r *http.Request) (any, error) {
	op, id, err := route(r.URL.Path)
	if err != nil {
		return nil, err
	}
	if op == "activity" || op == "documents" {
		return executionHTTP(db, w, r, id, op)
	}
	if op == "relations" || op == "templates" {
		return structureHTTP(db, w, r, op, id)
	}
	if op == "awards" {
		return serveHabitAwards(db, w, r)
	}
	if op == "habit-report" {
		return serveHabitReport(db, r)
	}
	if op == "layout" {
		return layoutHTTP(db, w, r)
	}
	if op == "links" || op == "insights" {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return nil, ErrNotFound
		}
		if op == "insights" {
			return insightGet(db, r.URL.RawQuery, time.Time{})
		}
		return taskLinks(db)
	}
	if op == "calendar" || op == "unscheduled" {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return nil, ErrNotFound
		}
		if op == "unscheduled" {
			return unscheduled(r.Context(), db, r.URL.RawQuery)
		}
		return calendarContext(r.Context(), db, r.URL.RawQuery, time.Now())
	}
	if op == "collection" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		return collection(db, r, time.Now())
	}
	if op == "children" {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return nil, ErrNotFound
		}
		return children(r.Context(), db, id, r.URL.RawQuery)
	}
	loc, err := Location(db)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(loc)
	switch op {
	case "focus":
		return focusHTTP(db, w, r, now)
	case "habits":
		return habitHTTP(db, w, r, now)
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		switch op {
		case "alerts":
			return alertGet(db, id, id == 0 && r.URL.Query().Get("unread") == "1")
		case "repeat":
			return repeatInfo(db, id)
		case "catalog":
			data, err := catalogExtras(db)
			if err != nil {
				return nil, err
			}
			data["instance"], err = instanceID(db)
			return data, err
		case "item":
			if expected := r.URL.Query().Get("instance"); expected != "" {
				if err := checkInstance(db, expected); err != nil {
					return nil, err
				}
			}
			t, err := Get(db, id)
			if err != nil {
				return nil, err
			}
			return view(t, now), nil
		default:
			return nil, ErrNotFound
		}
	}
	if r.Method != http.MethodPost {
		return nil, ErrNotFound
	}
	if op == "alerts" {
		return alertPost(db, w, r, id)
	}
	if op == "repeat" {
		return repeatPost(db, w, r, id)
	}
	if op == "catalog" {
		return catalogPost(db, w, r)
	}
	if op == "batch" {
		var input batchRequest
		if err := webapi.Decode(w, r, &input); err != nil {
			return nil, fmt.Errorf("%w：%s", ErrInvalid, err)
		}
		return batch(db, input, loc)
	}
	var input mutation
	if op == "time-block" {
		var req struct {
			Instance  string `json:"instance"`
			RequestID string `json:"requestId"`
			Version   int64  `json:"version"`
			blockChange
		}
		if r.URL.RawQuery != "" || webapi.Decode(w, r, &req) != nil {
			return nil, ErrInvalid
		}
		input = mutation{Instance: req.Instance, RequestID: req.RequestID, Version: req.Version, Block: &req.blockChange}
	} else if err := webapi.Decode(w, r, &input); err != nil {
		return nil, fmt.Errorf("%w：%s", ErrInvalid, err)
	}
	result, err := mutate(db, op, id, input)
	if err != nil {
		return nil, err
	}
	if op == "lists" {
		return result.list, nil
	}
	out := view(result.task, time.Now().In(loc))
	out.UndoToken = result.undoToken
	return out, nil
}

// 专注和习惯选择关联任务时，不读取正文、提醒、子任务统计和分类目录。
func taskLinks(db *sql.DB) (any, error) {
	instance, err := instanceID(db)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(`SELECT m.record_id,r.title,m.status FROM task_meta m
 CROSS JOIN records r ON r.id=m.record_id AND r.kind='task'
 WHERE m.archived_at IS NULL AND m.deleted_at IS NULL ORDER BY m.record_id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type link struct {
		ID     int64  `json:"id"`
		Title  string `json:"title"`
		Status string `json:"status"`
	}
	items := []link{}
	for rows.Next() {
		var item link
		if err := rows.Scan(&item.ID, &item.Title, &item.Status); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return map[string]any{"instance": instance, "items": items}, rows.Err()
}

// 单连接内 total_changes 覆盖本进程写入，data_version 覆盖其他连接提交。
// 临时表只存在于当前物理连接，替换连接或重启必定换代。回滚或其他模块写入最多引起重读。
func workspaceState(tx *sql.Tx) (instance, snapshot string, err error) {
	if _, err = tx.Exec("CREATE TEMP TABLE IF NOT EXISTS task_epoch AS SELECT hex(randomblob(16)) AS epoch"); err != nil {
		return "", "", err
	}
	err = tx.QueryRow("SELECT value, epoch || '-' || total_changes() || '-' || data_version "+
		"FROM prefs, temp.task_epoch, pragma_data_version WHERE key='tasks.instance'").Scan(&instance, &snapshot)
	return instance, snapshot, err
}

func collection(db *sql.DB, r *http.Request, now time.Time) (any, error) {
	f, compact, err := parseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, err
	}
	return transactionContext(r.Context(), db, func(tx *sql.Tx) (any, error) {
		loc, err := Location(tx)
		if err != nil {
			return nil, err
		}
		return collectionPage(r, tx, f, compact, now.In(loc))
	})
}

func collectionPage(r *http.Request, db *sql.Tx, f Filter, compact bool, now time.Time) (any, error) {
	instance, snapshot, err := workspaceState(db)
	if err != nil {
		return nil, err
	}
	if f.syncToken != "" && f.Offset == 0 && f.syncToken == snapshot && f.Scope == "active" {
		return map[string]any{"unchanged": true, "snapshot": snapshot, "instance": instance, "today": now.Format(time.DateOnly), "nowUnix": now.Unix()}, nil
	}
	f.now = now
	rows, err := list(r.Context(), db, f, true)
	if err != nil {
		return nil, err
	}
	items := make([]taskView, 0, min(len(rows), f.Limit))
	for _, t := range rows[:min(len(rows), f.Limit)] {
		items = append(items, view(t, now))
	}
	out := map[string]any{"items": items, "more": len(rows) > f.Limit, "instance": instance}
	if f.syncToken != "" {
		out["snapshot"] = snapshot
	}
	if compact && f.Offset > 0 {
		return out, nil
	}
	extras, err := catalogExtras(db)
	if err != nil {
		return nil, err
	}
	for k, v := range extras {
		out[k] = v
	}
	var archived, trash, layoutVersion int64
	err = db.QueryRow(`SELECT
		(SELECT count(*) FROM task_meta WHERE archived_at IS NOT NULL AND deleted_at IS NULL),
		(SELECT count(*) FROM task_meta WHERE deleted_at IS NOT NULL),
		coalesce((SELECT CASE WHEN json_valid(value) THEN cast(json_extract(value,'$.version') AS INTEGER) END
			FROM prefs WHERE key='tasks.layout'),0)`).Scan(&archived, &trash, &layoutVersion)
	if err != nil {
		return nil, err
	}
	day, err := Days(now, now.Location(), 0, 1)
	if err != nil {
		return nil, err
	}
	out["archivedCount"], out["trashCount"] = archived, trash
	out["layoutVersion"] = layoutVersion
	out["today"], out["now"] = now.Format(time.DateOnly), now.Format("15:04")
	out["nowUnix"], out["nextDayUnix"] = now.Unix(), day.End.Unix()
	out["timezone"] = now.Location().String()
	return out, nil
}

func instanceID(q reader) (string, error) {
	var id string
	err := q.QueryRow("SELECT value FROM prefs WHERE key='tasks.instance'").Scan(&id)
	return id, err
}

func checkInstance(q reader, expected string) error {
	instance, err := instanceID(q)
	if err != nil {
		return err
	}
	if instance != expected {
		return fmt.Errorf("%w：数据实例已切换，请保留草稿", ErrConflict)
	}
	return nil
}
