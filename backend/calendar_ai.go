package backend

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"daybook/backend/internal/assistant"
	"daybook/backend/internal/calendar"
	"daybook/backend/internal/modelapi"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/webapi"
)

// 仅在当前本机进程内保留短期授权和不可变的预览。原始输入、模型原文不入库。
type calendarAIState struct {
	mu      sync.Mutex
	entries map[string]*aiTicket
	clock   func() time.Time
}
type aiBinding struct {
	Instance string `json:"instance"`
	Model    string `json:"model"`
	Zone     string `json:"zone"`
	TaskZone string `json:"taskZone"`
	profile  assistant.CalendarModel
	prefs    calendar.Preferences
}
type aiTicket struct {
	mu               sync.Mutex
	binding          aiBinding
	created, expires time.Time
	preview          *aiPreview
	replaced         bool
	selected         []string
	ids              []string
}
type aiPreview struct {
	aiBinding
	Token     string                   `json:"token"`
	ExpiresAt time.Time                `json:"expiresAt"`
	Intent    assistant.CalendarIntent `json:"intent"`
	Notes     []string                 `json:"notes"`
	Lines     []string                 `json:"lines"`
	Rows      []aiRow                  `json:"rows"`
}
type aiRow struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Detail          string   `json:"detail"`
	Conflicts       []string `json:"conflicts"`
	event           *calendar.EventFields
	task            *tasks.CalendarTaskDraft
	taskID, version int64
	block           tasks.TimeBlock
}

var errStaleAI = errors.New("预览已失效或安排发生变化，请重新预览")
var errBusyAI = errors.New("选中项存在时间冲突，请调整后重新预览")

func (s *calendarAIState) issue(b aiBinding, p *aiPreview, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = make(map[string]*aiTicket)
	}
	var first string
	for key, v := range s.entries {
		if !now.Before(v.expires) {
			delete(s.entries, key)
			continue
		}
		if first == "" || v.created.Before(s.entries[first].created) {
			first = key
		}
	}
	if len(s.entries) >= 128 {
		delete(s.entries, first)
	}
	token := rand.Text()
	expires := now.Add(15 * time.Minute)
	if p != nil {
		p.Token = token
		p.ExpiresAt = expires
	}
	s.entries[token] = &aiTicket{binding: b, created: now, expires: expires, preview: p}
	return token
}
func (s *calendarAIState) lookup(key, instance string, draft bool) (*aiTicket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.entries[key]
	if t == nil || !s.clock().Before(t.expires) || t.binding.Instance != instance || (t.preview != nil) != draft {
		return nil, errStaleAI
	}
	return t, nil
}
func readAIBinding(tx *sql.Tx, instance, zone string) (aiBinding, error) {
	var b aiBinding
	if instance == "" {
		return b, calendar.ErrInvalid
	}
	if _, err := calendar.Instance(tx, instance); err != nil {
		return b, err
	}
	p, err := calendar.GetPreferences(tx)
	if err != nil {
		return b, err
	}
	loc, err := tasks.Location(tx)
	if err != nil {
		return b, err
	}
	if p.Timezone != "Local" || zone == "" {
		zone = p.Timezone
	}
	if _, err = calendar.Zone(zone); err != nil {
		return b, calendar.ErrInvalid
	}
	model, err := assistant.CurrentCalendarModel(tx)
	if err != nil {
		return b, err
	}
	return aiBinding{instance, model.Label, zone, loc.String(), model, p}, nil
}
func (t *aiTicket) verify(tx *sql.Tx, now time.Time) error {
	b, err := readAIBinding(tx, t.binding.Instance, t.binding.Zone)
	if err != nil {
		return err
	}
	if b != t.binding || !now.Before(t.expires) {
		return errStaleAI
	}
	return nil
}

type aiParseRequest struct {
	Instance   string                    `json:"instance"`
	ModelToken string                    `json:"modelToken"`
	Text       string                    `json:"text"`
	Token      string                    `json:"token"`
	Intent     *assistant.CalendarIntent `json:"intent"`
}
type aiConfirmRequest struct {
	Instance  string   `json:"instance"`
	Token     string   `json:"token"`
	Confirmed bool     `json:"confirmed"`
	Selected  []string `json:"selected"`
}

func (a *App) serveCalendarAI(w http.ResponseWriter, r *http.Request, path string) {
	if !a.local || a.assistant == nil || a.calendarAI == nil {
		calendarReply(w, nil, calendar.ErrForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
	defer cancel()
	var result any
	var err error
	switch {
	case path == "ai/model" && r.Method == http.MethodGet:
		result, err = a.aiModel(ctx, r.URL.RawQuery)
	case path == "ai/preview" && r.Method == http.MethodPost && r.URL.RawQuery == "":
		var in aiParseRequest
		if webapi.Decode(w, r, &in) != nil {
			err = calendar.ErrInvalid
		} else {
			result, err = a.aiParse(ctx, in)
		}
	case path == "ai/confirm" && r.Method == http.MethodPost && r.URL.RawQuery == "":
		var in aiConfirmRequest
		if webapi.Decode(w, r, &in) != nil {
			err = calendar.ErrInvalid
		} else {
			result, err = a.aiConfirm(ctx, in)
		}
	default:
		err = calendar.ErrNotFound
	}
	var upstream *modelapi.Error
	switch {
	case errors.Is(err, errStaleAI), errors.Is(err, errBusyAI), errors.Is(err, assistant.ErrCalendarModelChanged), errors.Is(err, tasks.ErrConflict):
		if errors.Is(err, errBusyAI) {
			webapi.Fail(w, 409, errBusyAI.Error())
		} else {
			webapi.Fail(w, 409, errStaleAI.Error())
		}
	case errors.Is(err, assistant.ErrCalendarIntent):
		webapi.Fail(w, 422, assistant.ErrCalendarIntent.Error())
	case errors.Is(err, assistant.ErrCalendarModel):
		webapi.Fail(w, 400, "请在设置中配置并启用默认助手模型")
	case errors.Is(err, tasks.ErrInvalid):
		webapi.Fail(w, 400, "任务信息不完整或日期时间无效，请修改后重试")
	case errors.As(err, &upstream):
		webapi.Fail(w, upstream.Status, upstream.Message)
	default:
		calendarReply(w, result, err)
	}
}
func (a *App) aiModel(ctx context.Context, raw string) (any, error) {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return nil, calendar.ErrInvalid
	}
	for key, values := range q {
		if key != "instance" && key != "zone" || len(values) != 1 {
			return nil, calendar.ErrInvalid
		}
	}
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	b, err := readAIBinding(tx, q.Get("instance"), q.Get("zone"))
	if err != nil {
		return nil, err
	}
	return struct {
		aiBinding
		ModelToken string `json:"modelToken"`
	}{b, a.calendarAI.issue(b, nil, a.calendarAI.clock())}, nil
}
func (a *App) aiParse(ctx context.Context, in aiParseRequest) (any, error) {
	s := a.calendarAI
	editing := in.Token != ""
	key := in.ModelToken
	if editing {
		key = in.Token
	}
	t, err := s.lookup(key, in.Instance, editing)
	if err != nil {
		return nil, err
	}
	now := s.clock()
	var intent assistant.CalendarIntent
	if editing {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.replaced || t.ids != nil {
			return nil, errStaleAI
		}
		if in.Text != "" || in.ModelToken != "" || in.Intent == nil || in.Intent.Kind != t.preview.Intent.Kind {
			return nil, calendar.ErrInvalid
		}
		intent = *in.Intent
	} else {
		if in.Intent != nil || strings.TrimSpace(in.Text) == "" {
			return nil, calendar.ErrInvalid
		}
		tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return nil, err
		}
		err = t.verify(tx, now)
		tx.Rollback()
		if err != nil {
			return nil, err
		}
		loc, _ := calendar.Zone(t.binding.Zone)
		today := now.In(loc).Format(time.DateOnly)
		intent, _, err = assistant.ParseCalendarIntent(ctx, a.db, in.Text, today, t.binding.Zone, 1, t.binding.profile)
		if err != nil {
			return nil, err
		}
		now = s.clock()
		if now.In(loc).Format(time.DateOnly) != today {
			return nil, errStaleAI
		}
	}
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = t.verify(tx, now); err != nil {
		return nil, err
	}
	p, err := buildAIPlan(ctx, tx, t.binding, intent, now)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	s.issue(t.binding, p, now)
	if editing {
		t.replaced = true
	}
	return p, nil
}

// 同一票据的修改和确认串行化。确认不接受客户端回传的命令或目标编号。
func (a *App) aiConfirm(ctx context.Context, in aiConfirmRequest) (any, error) {
	if !in.Confirmed || len(in.Selected) == 0 || len(in.Selected) > 20 {
		return nil, calendar.ErrInvalid
	}
	s := a.calendarAI
	t, err := s.lookup(in.Token, in.Instance, true)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.replaced {
		return nil, errStaleAI
	}
	slices.Sort(in.Selected)
	if len(slices.Compact(slices.Clone(in.Selected))) != len(in.Selected) {
		return nil, calendar.ErrInvalid
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = calendar.Instance(tx, in.Instance); err != nil {
		return nil, err
	}
	receipt := func(replayed bool) any {
		return map[string]any{"instance": in.Instance, "ids": t.ids, "replayed": replayed}
	}
	if t.ids != nil {
		if !slices.Equal(t.selected, in.Selected) {
			return nil, calendar.ErrRequest
		}
		return receipt(true), nil
	}
	now := s.clock()
	if err = t.verify(tx, now); err != nil {
		return nil, err
	}
	// 用原预览的参考时刻重算候选，避免确认耗时本身导致自动挪动。
	fresh, err := buildAIPlan(ctx, tx, t.binding, t.preview.Intent, t.created)
	if err != nil {
		return nil, err
	}
	var chosen []aiRow
	for _, id := range in.Selected {
		n, e := strconv.Atoi(id)
		if e != nil || n <= 0 || n > len(t.preview.Rows) || strconv.Itoa(n) != id {
			return nil, calendar.ErrInvalid
		}
		row := t.preview.Rows[n-1]
		if len(row.Conflicts) > 0 {
			return nil, errBusyAI
		}
		if n > len(fresh.Rows) || !reflect.DeepEqual(row, fresh.Rows[n-1]) || row.past(now, t.binding.Zone) {
			return nil, errStaleAI
		}
		chosen = append(chosen, row)
	}
	ids := make([]string, 0, len(chosen))
	for _, row := range chosen {
		id, err := row.save(ctx, tx, in.Instance, "calendar-ai-"+in.Token+"-"+row.ID)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	t.selected, t.ids = in.Selected, ids
	return receipt(false), nil
}
func (r aiRow) past(now time.Time, zone string) bool {
	if r.event != nil {
		if r.event.AllDay {
			loc, _ := calendar.Zone(zone)
			return r.event.StartDate < now.In(loc).Format(time.DateOnly)
		}
		return *r.event.StartAt < now.Unix()
	}
	return r.taskID != 0 && r.block.StartAt < now.Unix()
}
func (r aiRow) save(ctx context.Context, tx *sql.Tx, instance, key string) (string, error) {
	if r.event != nil {
		payload, err := json.Marshal(struct {
			calendar.EventFields
			Instance  string `json:"instance"`
			RequestID string `json:"requestId"`
		}{*r.event, instance, key})
		if err != nil {
			return "", err
		}
		saved, err := calendar.WriteTx(ctx, tx, true, "events/create", payload)
		return saved.ID, err
	}
	var task tasks.Task
	var err error
	if r.task != nil {
		task, err = tasks.CreateCalendarTask(tx, instance, key, *r.task)
	} else {
		task, err = tasks.ScheduleCalendarTask(tx, instance, key, r.taskID, r.version, r.block)
	}
	return fmt.Sprint(task.ID), err
}
