package tasks

import (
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
	DueUnix   *int64 `json:"dueUnix"`
	DueNow    bool   `json:"dueNow"`
	Overdue   bool   `json:"overdue"`
	UndoToken string `json:"undoToken,omitempty"`
}

func view(t Task, now time.Time) taskView {
	out := taskView{Task: t}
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
	if path == "/api/tasks" {
		return "collection", 0, nil
	}
	if path == "/api/tasks/lists" {
		return "lists", 0, nil
	}
	if path == "/api/tasks/batch" {
		return "batch", 0, nil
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
	case "copy", "delete", "restore":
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
	loc, err := Location(db)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(loc)
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		switch op {
		case "collection":
			return collection(db, r, now)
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
	if op == "batch" {
		var input batchRequest
		if err := webapi.Decode(w, r, &input); err != nil {
			return nil, fmt.Errorf("%w：%s", ErrInvalid, err)
		}
		return batch(db, input, loc)
	}
	var input mutation
	if err := webapi.Decode(w, r, &input); err != nil {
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

func collection(db *sql.DB, r *http.Request, now time.Time) (any, error) {
	q := r.URL.Query()
	f := Filter{Limit: 50, Scope: q.Get("scope")}
	for name, vals := range q {
		if len(vals) != 1 {
			return nil, ErrInvalid
		}
		switch name {
		case "scope":
			if f.Scope != "active" && f.Scope != "trash" && f.Scope != "archived" {
				return nil, ErrInvalid
			}
		case "limit", "offset":
			n, err := strconv.Atoi(vals[0])
			if err != nil || n < 0 || name == "limit" && n == 0 {
				return nil, ErrInvalid
			}
			if name == "limit" {
				f.Limit = n
			} else {
				f.Offset = n
			}
		default:
			return nil, ErrInvalid
		}
	}
	rows, err := list(db, f, true)
	if err != nil {
		return nil, err
	}
	items := make([]taskView, 0, min(len(rows), f.Limit))
	for _, t := range rows[:min(len(rows), f.Limit)] {
		items = append(items, view(t, now))
	}
	lists, err := Lists(db)
	if err != nil {
		return nil, err
	}
	tags, err := Tags(db)
	if err != nil {
		return nil, err
	}
	instance, err := instanceID(db)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"items": items, "more": len(rows) > f.Limit, "lists": lists, "tags": tags,
		"today": now.Format(time.DateOnly), "now": now.Format("15:04"), "nowUnix": now.Unix(),
		"timezone": now.Location().String(), "instance": instance,
	}, nil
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
