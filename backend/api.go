package backend

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/ical"
	"daybook/backend/internal/notify"
	"daybook/internal/httpserver"
)

func match(value, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(value), []byte(want)) == 1
}

func reply(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(value)
}

func fail(w http.ResponseWriter, code int, message string) {
	w.WriteHeader(code)
	reply(w, map[string]string{"error": message})
}

func decode(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(&struct{}{}) != io.EOF {
		return errors.New("提交格式或内容长度有误")
	}
	return nil
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /calendar/{token}", a.calendar)
	mux.HandleFunc("GET /api/", a.api)
	mux.HandleFunc("POST /api/", a.api)
	return httpserver.Protect(a.local, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || u.Host != r.Host {
					fail(w, 403, "来源无效")
					return
				}
			}
			if r.Header.Get("X-Daybook") != "1" {
				fail(w, 403, "请求无效")
				return
			}
			if !a.local {
				pair := a.pref("pair")
				if pair == "" || !match(r.Header.Get("Authorization"), "Bearer "+pair) {
					fail(w, 401, "请输入电脑端的配对码")
					return
				}
			}
		}
		mux.ServeHTTP(w, r)
	}))
}

func (a *App) api(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var result any = map[string]bool{"ok": true}
	var err error
	switch r.Method + " " + r.URL.Path {
	case "GET /api/info":
		goal, _ := strconv.Atoi(a.pref("goal"))
		result = map[string]any{"today": time.Now().Format(time.DateOnly), "clock": time.Now().Format("15:04"), "local": a.local, "goal": goal}
	case "GET /api/list":
		offset, _ := strconv.Atoi(q.Get("offset"))
		result, err = a.list(Filter{q.Get("day"), q.Get("kind"), q.Get("q"), offset})
	case "GET /api/metrics":
		result, err = a.metrics(q.Get("from"), q.Get("to"))
	case "POST /api/save":
		var rec Record
		if err = decode(w, r, &rec); err == nil {
			if rec.Kind == "water" && rec.ID == 0 && rec.Time == "" {
				rec.Time = time.Now().Format("15:04")
			}
			err = a.save(&rec)
			result = rec
		}
	case "POST /api/check":
		var p struct {
			ID   int64
			Date string
			Done bool
		}
		if err = decode(w, r, &p); err == nil {
			err = a.mark(p.ID, p.Date, p.Done)
		}
	case "POST /api/delete":
		var p struct{ ID int64 }
		if err = decode(w, r, &p); err == nil {
			_, err = a.db.Exec("DELETE FROM records WHERE id=?", p.ID)
		}
	case "POST /api/qq/bind":
		a.qqBinding(w, r)
		return
	case "GET /api/settings":
		if !a.local {
			fail(w, 403, "请在电脑端管理设置")
			return
		}
		result, err = a.settings()
	case "POST /api/settings":
		if !a.local {
			fail(w, 403, "请在电脑端管理设置")
			return
		}
		var p struct {
			Action, Kind string
			Config       notify.Config
			Goal         int
		}
		if err = decode(w, r, &p); err != nil {
			break
		}
		switch p.Action {
		case "test":
			if p.Config != (notify.Config{}) {
				fail(w, http.StatusBadRequest, "请先保存配置，再测试该渠道")
				return
			}
			if code, message := a.testChannel(r.Context(), p.Kind); code != http.StatusOK {
				fail(w, code, message)
				return
			}
		case "connect":
			if err = notify.Validate(p.Kind, p.Config); err == nil {
				data, _ := json.Marshal(p.Config)
				var protected string
				protected, err = protectConfig(data)
				if err == nil {
					_, err = a.db.Exec("INSERT OR REPLACE INTO channels VALUES(?,?)", p.Kind, protected)
				}
			}
		case "disconnect":
			_, err = a.db.Exec("DELETE FROM channels WHERE kind=?", p.Kind)
		case "feed", "pair":
			_, err = a.db.Exec("UPDATE prefs SET value=? WHERE key=?", rand.Text()+rand.Text(), p.Action)
		case "goal":
			if p.Goal < 1 || p.Goal > 50000 {
				err = errors.New("饮水目标须为 1 至 50000 mL")
			} else {
				_, err = a.db.Exec("UPDATE prefs SET value=? WHERE key='goal'", p.Goal)
			}
		default:
			err = errors.New("操作无效")
		}
	default:
		fail(w, 404, "接口不存在")
		return
	}
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	reply(w, result)
}

func (a *App) calendar(w http.ResponseWriter, r *http.Request) {
	if !match(strings.TrimSuffix(r.PathValue("token"), ".ics"), a.pref("feed")) {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	var last int64
	if err := a.db.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM records").Scan(&last); err != nil {
		http.Error(w, "calendar unavailable", 500)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	err := ical.Stream(w, time.Local, func(emit func(ical.Event) error) error {
		var cursor int64
		for cursor < last {
			batch, next, err := a.calendarBatch(ctx, cursor, last)
			if err != nil || len(batch) == 0 {
				return err
			}
			for _, event := range batch {
				if err := emit(event); err != nil {
					return err
				}
			}
			cursor = next
		}
		return nil
	})
	if err != nil {
		// 可能已经写入部分响应，中止传输以免客户端接收残缺的日历。
		panic(http.ErrAbortHandler)
	}
}

// 先关闭游标再写网络，避免慢客户端长期占用唯一的数据库连接。
func (a *App) calendarBatch(ctx context.Context, after, last int64) ([]ical.Event, int64, error) {
	const size = 128
	rows, err := a.db.QueryContext(ctx, "SELECT id,kind,title,date,time,updated,done FROM records WHERE id>? AND id<=? ORDER BY id LIMIT ?", after, last, size)
	if err != nil {
		return nil, after, err
	}
	defer rows.Close()
	events := make([]ical.Event, 0, size)
	for rows.Next() {
		var e ical.Event
		var kind string
		var stamp int64
		var done bool
		if err = rows.Scan(&after, &kind, &e.Title, &e.Date, &e.Time, &stamp, &done); err != nil {
			return nil, after, err
		}
		e.ID = kind + "-" + strconv.FormatInt(after, 10)
		e.Updated = time.Unix(stamp, 0)
		e.Daily = kind == "habit"
		switch kind {
		case "task", "habit", "count":
			e.Title = kinds[kind] + " · " + e.Title
		default:
			e.Title = kinds[kind] + "记录"
		}
		if done {
			e.Title = "✓ " + e.Title
		}
		events = append(events, e)
	}
	return events, after, rows.Err()
}
