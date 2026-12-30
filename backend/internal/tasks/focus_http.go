package tasks

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/webapi"
)

type focusCommand struct {
	Instance  string       `json:"instance"`
	RequestID string       `json:"requestId"`
	Version   *int64       `json:"version"`
	Action    string       `json:"action"`
	ID        int64        `json:"id"`
	Mode      string       `json:"mode"`
	TaskID    int64        `json:"taskId"`
	Minutes   int64        `json:"minutes"`
	Note      string       `json:"note"`
	Settings  *focusConfig `json:"settings"`
	Event     *focusEvent  `json:"event,omitempty"`
}

func (r focusCommand) apply(ctx context.Context, tx *sql.Tx, f *focusState, now int64) error {
	s := f.Active
	if r.Event != nil && (r.Action != "start" || r.TaskID != 0 || (r.Mode != "pomodoro" && r.Mode != "countup") ||
		r.Event.Version <= 0 || r.Event.OccurrenceID == "") {
		return ErrInvalid
	}
	if (r.Action == "settings") != (r.Settings != nil) || (r.Action != "start" && (r.Minutes != 0 || r.Mode != "")) ||
		(r.Action != "start" && r.Action != "switch" && r.TaskID != 0) ||
		(r.Action != "note" && r.Action != "finish" && r.Note != "") || (r.Note != "" && !validText(r.Note, 240)) {
		return ErrInvalid
	}
	switch r.Action {
	case "settings":
		c := r.Settings
		if r.ID != 0 || c.Work < 1 || c.Work > 1440 || c.Short < 1 || c.Short > 1440 || c.Long < 1 || c.Long > 1440 || c.Rounds < 1 || c.Rounds > 100 {
			return ErrInvalid
		}
		f.Settings = *c
		f.Cycle %= c.Rounds
		return nil
	case "start":
		if s != nil {
			return fmt.Errorf("%w：已有专注或休息进行中", ErrConflict)
		}
		minutes := f.Settings.minutes(r.Mode)
		if r.ID != 0 || minutes < 0 || r.TaskID < 0 || (focusBreak(r.Mode) && r.TaskID != 0) ||
			r.Minutes < 0 || r.Minutes > 1440 || (r.Mode == "countup" && r.Minutes != 0) {
			return ErrInvalid
		}
		if r.Minutes > 0 {
			minutes = r.Minutes
		}
		return startFocus(ctx, tx, now, r.Mode, minutes*60, r.TaskID, r.Event)
	case "delete", "note":
		if r.Action == "delete" {
			return checkChange(tx.Exec(`UPDATE focus_sessions SET deleted_at=? WHERE id=? AND state='finished'
 AND mode IN ('pomodoro','countup') AND deleted_at IS NULL`, now, r.ID))
		}
		return checkChange(tx.Exec(`UPDATE focus_sessions SET note=? WHERE id=? AND state='finished'
 AND mode IN ('pomodoro','countup') AND deleted_at IS NULL`, strings.TrimSpace(r.Note), r.ID))
	}
	if s == nil || s.ID != r.ID || s.TargetAt != 0 && now >= s.TargetAt {
		return ErrConflict
	}
	switch r.Action {
	case "switch":
		if focusBreak(s.Mode) || r.TaskID <= 0 || r.TaskID == s.TaskID {
			return ErrInvalid
		}
		// 在同一版本和事务内结束原计时并开启新一轮。目标不可用时原计时一并回滚。
		if err := s.stop(tx, now, "finished", "", false); err != nil {
			return err
		}
		return startFocus(ctx, tx, now, s.Mode, s.Planned, r.TaskID, nil)
	case "pause":
		if s.State != "running" {
			return ErrConflict
		}
		return s.stop(tx, now, "paused", "", false)
	case "resume":
		return s.resume(tx, now)
	case "restart":
		if err := s.stop(tx, now, "discarded", "", false); err != nil {
			return err
		}
		// 重启只继承原会话已绑定的键，仍按当前日程验证该实例是否存在。
		var event *focusEvent
		if s.EventID != "" {
			event = &focusEvent{ID: s.EventID, OccurrenceID: s.OccurrenceID}
		}
		return startFocus(ctx, tx, now, s.Mode, s.Planned, s.TaskID, event)
	case "discard":
		return s.stop(tx, now, "discarded", "", false)
	case "finish":
		if focusBreak(s.Mode) {
			return ErrInvalid
		}
		return s.stop(tx, now, "finished", strings.TrimSpace(r.Note), false)
	case "skip":
		if !focusBreak(s.Mode) {
			return ErrInvalid
		}
		return s.stop(tx, now, "skipped", "", false)
	default:
		return ErrInvalid
	}
}

func (r focusCommand) save(ctx context.Context, tx *sql.Tx, now int64) error {
	if !requestKey.MatchString(r.RequestID) || r.Version == nil || *r.Version < 0 {
		return ErrInvalid
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(append([]byte("focus:"), raw...))
	var previous []byte
	err = tx.QueryRow("SELECT fingerprint FROM task_requests WHERE request_id=?", r.RequestID).Scan(&previous)
	if err == nil {
		if !bytes.Equal(previous, digest[:]) {
			return ErrConflict
		}
		return nil // 重放时返回最新状态，避免恢复已结束的旧会话。
	}
	if err != sql.ErrNoRows {
		return err
	}
	f, err := readFocus(tx)
	if err != nil {
		return err
	}
	if f.Version != *r.Version {
		return fmt.Errorf("%w：专注状态已更新，请核对后再操作", ErrConflict)
	}
	if err = r.apply(ctx, tx, &f, now); err != nil {
		return err
	}
	if err = f.save(tx); err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES(?,?,0,?)", r.RequestID, digest[:], f.Version+1)
	return err
}

type focusResult struct {
	focusState
	Instance      string                       `json:"instance"`
	Now           int64                        `json:"now"`
	DayStart      int64                        `json:"dayStart"`
	DayEnd        int64                        `json:"dayEnd"`
	TodaySeconds  int64                        `json:"todaySeconds"`
	Records       []focusSession               `json:"records"`
	Recent        []int64                      `json:"recent"`
	More          bool                         `json:"more"`
	Distribution  focusDay                     `json:"distribution"`
	Interruptions map[int64]focusInterruptions `json:"interruptions"`
	TaskTotals    map[int64]focusTaskTotal     `json:"taskTotals"`
}

const focusSaved = "state='finished' AND deleted_at IS NULL AND mode IN ('pomodoro','countup')"

func focusHistory(tx *sql.Tx, now time.Time, instance string, history bool, offset int, day string) (focusResult, error) {
	out := focusResult{Instance: instance, Now: now.Unix(), Records: []focusSession{}, Recent: []int64{}}
	period, err := Days(now, now.Location(), 0, 1)
	if err != nil {
		return out, err
	}
	out.DayStart, out.DayEnd = period.Start.Unix(), period.End.Unix()
	if day != "" {
		window, err := insightPeriod(now, "custom", day, day)
		if err != nil {
			return out, err
		}
		period = DateRange{Start: window.Start, End: window.End}
	}
	out.focusState, err = readFocus(tx)
	if err != nil {
		return out, err
	}
	if err = out.distribute(tx, now, period); err != nil {
		return out, err
	}
	rows, err := tx.Query(`SELECT task_id FROM focus_sessions WHERE ` + focusSaved + ` AND task_id IS NOT NULL
 GROUP BY task_id ORDER BY max(ended_at) DESC,task_id LIMIT 5`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return out, err
		}
		out.Recent = append(out.Recent, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	query := focusSelect + focusSaved
	var args []any
	if !history {
		query += " AND ended_at>=? AND ended_at<?"
		args = []any{period.Start.Unix(), period.End.Unix()}
	}
	rows, err = tx.Query(query+" ORDER BY ended_at DESC,id DESC LIMIT 41 OFFSET ?", append(args, offset)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(out.Records) == 40 {
			out.More = true
			break
		}
		var row focusSession
		if err = row.scan(rows); err != nil {
			return out, err
		}
		end := time.Unix(row.EndedAt, 0).In(now.Location())
		row.Day, row.Clock = end.Format(time.DateOnly), end.Format("15:04")
		out.Records = append(out.Records, row)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	err = out.details(tx, now)
	return out, err
}

type focusSnapshot struct {
	focusState
	Instance string `json:"instance"`
	Now      int64  `json:"now"`
}

// 首页只读快照不结算到期会话，也不查询专注历史和备注列表。
func peekFocus(db *sql.DB, expected string, now time.Time) (focusSnapshot, error) {
	return transaction(db, func(tx *sql.Tx) (focusSnapshot, error) {
		instance, err := instanceID(tx)
		if err != nil {
			return focusSnapshot{}, err
		}
		if expected != instance {
			return focusSnapshot{}, ErrConflict
		}
		state, err := readFocus(tx)
		return focusSnapshot{focusState: state, Instance: instance, Now: now.Unix()}, err
	})
}

func focusHTTP(db *sql.DB, w http.ResponseWriter, r *http.Request, now time.Time) (any, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, ErrInvalid
	}
	if q.Has("peek") {
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || len(q) != 2 ||
			len(q["peek"]) != 1 || q.Get("peek") != "1" || len(q["instance"]) != 1 || q.Get("instance") == "" {
			return nil, ErrInvalid
		}
		return peekFocus(db, q.Get("instance"), now)
	}
	for key, values := range q {
		if len(values) != 1 || (key != "instance" && key != "taskId" && key != "history" && key != "offset" && key != "day" && key != "sessions") {
			return nil, ErrInvalid
		}
	}
	if q.Has("sessions") && (!q.Has("taskId") || q.Get("sessions") != "1") {
		return nil, ErrInvalid
	}
	if q.Has("day") {
		if q.Has("taskId") || q.Get("history") == "1" {
			return nil, ErrInvalid
		}
		if _, err := insightPeriod(now, "custom", q.Get("day"), q.Get("day")); err != nil {
			return nil, err
		}
	}
	var command focusCommand
	expected := q.Get("instance")
	switch r.Method {
	case http.MethodGet, http.MethodHead:
	case http.MethodPost:
		if err = webapi.Decode(w, r, &command); err != nil {
			return nil, fmt.Errorf("%w：%s", ErrInvalid, err)
		}
		if command.Instance == "" || q.Has("taskId") || q.Has("instance") {
			return nil, ErrInvalid
		}
		expected = command.Instance
	default:
		return nil, ErrNotFound
	}
	if expected != "" {
		if err = checkInstance(db, expected); err != nil {
			return nil, err
		}
	}
	if err = DispatchFocus(db, now); err != nil {
		return nil, err
	}
	if q.Has("taskId") {
		id, err := strconv.ParseInt(q.Get("taskId"), 10, 64)
		if err != nil || id < 1 || q.Has("history") || q.Has("offset") {
			return nil, ErrInvalid
		}
		return transaction(db, func(tx *sql.Tx) (map[string]any, error) {
			return taskFocusSummary(tx, id, expected, q.Has("sessions"))
		})
	}
	offset := 0
	if q.Has("offset") {
		offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil || offset < 0 {
			return nil, ErrInvalid
		}
	}
	if q.Has("history") && q.Get("history") != "1" && q.Get("history") != "0" {
		return nil, ErrInvalid
	}
	return transaction(db, func(tx *sql.Tx) (focusResult, error) {
		instance, err := instanceID(tx)
		if err != nil {
			return focusResult{}, err
		}
		if expected != "" && expected != instance {
			return focusResult{}, ErrConflict
		}
		if r.Method == http.MethodPost {
			if err = command.save(r.Context(), tx, now.Unix()); err != nil {
				return focusResult{}, err
			}
		}
		return focusHistory(tx, now, instance, q.Get("history") == "1", offset, q.Get("day"))
	})
}
