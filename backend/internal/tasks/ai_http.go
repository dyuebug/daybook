package tasks

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"daybook/backend/internal/modelapi"
	"daybook/backend/internal/webapi"
)

// 模型只接收经确认的文本，无任务读写工具，也不持有数据库事务。
type AIProvider interface {
	TaskAIModel() (string, error)
	TaskAIGenerate(context.Context, string, string, string) (string, error)
}
type aiItem struct {
	Schedule
	SimilarID       int64   `json:"similarId,omitempty"`
	NeedsSplit      bool    `json:"needsSplit,omitempty"`
	ID              int64   `json:"id"`
	Version         int64   `json:"version"`
	Title           string  `json:"title"`
	Body            string  `json:"body"`
	ListID          int64   `json:"listId"`
	TagIDs          []int64 `json:"tagIds"`
	Priority        int     `json:"priority"`
	EstimateMinutes int     `json:"estimateMinutes"`
	Reminder        *int    `json:"reminder"`
	Repeat          string  `json:"repeat"`
	Reason          string  `json:"reason"`
	Warning         string  `json:"warning"`
	Original        *Task   `json:"-"`
}
type aiSettings struct {
	Enabled  bool        `json:"enabled"`
	Revision int64       `json:"revision"`
	Plan     aiPlanPrefs `json:"plan"`
}
type aiRequest struct {
	Action      string      `json:"action"`
	Instance    string      `json:"instance"`
	RequestID   string      `json:"requestId"`
	Op          string      `json:"op"`
	Mode        string      `json:"mode"`
	Text        string      `json:"text"`
	IDs         []int64     `json:"ids"`
	Description bool        `json:"description"`
	Settings    *aiSettings `json:"settings"`
	Stamp       int64       `json:"stamp"`
	Consent     string      `json:"consent"`
	Snapshot    string      `json:"snapshot"`
	Items       []aiItem    `json:"items"`
	Confirm     bool        `json:"confirm"`
}

func ServeAI(db *sql.DB, provider AIProvider, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var q aiRequest
	if r.Method != "POST" || webapi.Decode(w, r, &q) != nil {
		webapi.Fail(w, 400, "请检查提交格式及内容长度")
		return
	}
	out, err := q.run(r.Context(), db, provider)
	switch {
	case err == nil:
		webapi.Reply(w, out)
	case errors.Is(err, ErrConflict):
		if err == ErrConflict {
			webapi.Fail(w, 409, "任务、设置或数据已变化，请重新生成预览")
		} else {
			webapi.Fail(w, 409, err.Error())
		}
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrNotFound):
		webapi.Fail(w, 400, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		webapi.Fail(w, 504, "模型请求超时，请重试")
	case errors.Is(err, context.Canceled):
		webapi.Fail(w, 408, "分析已取消")
	default:
		webapi.Fail(w, 500, "处理建议失败，请稍后重试")
	}
}

func readAISettings(tx *sql.Tx) (aiSettings, error) {
	var raw string
	var p aiSettings
	err := tx.QueryRow("SELECT value FROM prefs WHERE key='tasks.ai'").Scan(&raw)
	if err == sql.ErrNoRows {
		p.Plan = defaultAIPlan()
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if json.Unmarshal([]byte(raw), &p) != nil || p.Plan.validate() != nil {
		return p, ErrInvalid
	}
	return p, nil
}
func (q aiRequest) settings(db *sql.DB, provider AIProvider) (any, error) {
	p, err := transaction(db, func(tx *sql.Tx) (aiSettings, error) {
		if err := checkInstance(tx, q.Instance); err != nil {
			return aiSettings{}, err
		}
		current, err := readAISettings(tx)
		if err != nil || q.Action == "info" {
			return current, err
		}
		if q.Settings == nil || provider == nil && q.Settings.Enabled != current.Enabled {
			return current, ErrInvalid
		}
		if q.Settings.Revision != current.Revision {
			return current, ErrConflict
		}
		if err = q.Settings.Plan.validate(); err != nil {
			return current, err
		}
		current = *q.Settings
		current.Revision++
		raw, err := json.Marshal(current)
		if err == nil {
			_, err = tx.Exec("INSERT OR REPLACE INTO prefs(key,value) VALUES('tasks.ai',?)", string(raw))
		}
		return current, err
	})
	if err != nil {
		return nil, err
	}
	name, notice := "", "模型仅可在本机使用，可使用本地识别和排期"
	if provider != nil {
		name, err = provider.TaskAIModel()
		notice = ""
		if err != nil {
			notice = err.Error()
		}
	}
	return map[string]any{"settings": p, "model": name, "notice": notice, "local": provider != nil}, nil
}

func aiDigest(v ...any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func (q aiRequest) run(ctx context.Context, db *sql.DB, provider AIProvider) (any, error) {
	if q.Action == "info" || q.Action == "settings" {
		return q.settings(db, provider)
	}
	if q.Action == "apply" {
		return q.apply(ctx, db)
	}
	if q.Action != "local" && q.Action != "prepare" && q.Action != "generate" {
		return nil, ErrInvalid
	}
	if q.Action != "local" && provider == nil {
		return nil, fmt.Errorf("%w：仅本机可调用模型", ErrInvalid)
	}
	if q.Action != "generate" {
		q.Stamp = time.Now().Unix()
	}
	if q.Action == "local" {
		return q.preview(db, nil, nil)
	}
	s, err := transaction(db, func(tx *sql.Tx) (*aiSource, error) { return q.source(tx) })
	if err != nil {
		return nil, err
	}
	if !s.Settings.Enabled {
		return nil, fmt.Errorf("%w：请先启用待办 AI", ErrInvalid)
	}
	name, err := provider.TaskAIModel()
	if err != nil {
		return nil, fmt.Errorf("%w：%s", ErrInvalid, err)
	}
	consent := aiDigest(name, s.Snapshot, q.Stamp)
	if q.Action == "prepare" {
		return map[string]any{"model": name, "data": s.Data, "consent": consent, "stamp": q.Stamp}, nil
	}
	if !q.Confirm || consent != q.Consent {
		return nil, ErrConflict
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	answer, err := provider.TaskAIGenerate(ctx, name, aiPrompt(q.Op), s.Data)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var modelErr *modelapi.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &modelErr) && modelErr.Code == "MODEL_TIMEOUT" {
		return nil, context.DeadlineExceeded
	}
	if errors.Is(err, context.Canceled) {
		return nil, context.Canceled
	}
	if err != nil {
		return nil, fmt.Errorf("%w：%s", ErrInvalid, err)
	}
	suggestions, err := s.decode(q.Op, answer)
	if err != nil {
		return nil, err
	}
	return q.preview(db, s, suggestions)
}
