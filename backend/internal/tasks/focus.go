package tasks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"daybook/backend/internal/calendar"
)

type focusConfig struct {
	Work   int64 `json:"work"`
	Short  int64 `json:"short"`
	Long   int64 `json:"long"`
	Rounds int64 `json:"rounds"`
	Notify bool  `json:"notify"`
}

type focusSession struct {
	ID           int64  `json:"id"`
	TaskID       int64  `json:"taskId"`
	EventID      string `json:"eventId,omitempty"`
	OccurrenceID string `json:"occurrenceId,omitempty"`
	Title        string `json:"title"`
	Mode         string `json:"mode"`
	State        string `json:"state"`
	Planned      int64  `json:"planned"`
	Elapsed      int64  `json:"elapsed"`
	StartedAt    int64  `json:"startedAt"`
	ResumedAt    int64  `json:"resumedAt"`
	TargetAt     int64  `json:"targetAt"`
	PausedAt     int64  `json:"pausedAt"`
	EndedAt      int64  `json:"endedAt"`
	Note         string `json:"note"`
	Day          string `json:"day,omitempty"`
	Clock        string `json:"clock,omitempty"`
}

type focusState struct {
	Version  int64         `json:"version"`
	Settings focusConfig   `json:"settings"`
	Cycle    int64         `json:"cycle"`
	Active   *focusSession `json:"active"`
}

const focusSelect = `SELECT id,coalesce(task_id,0),title,mode,state,planned,elapsed,started_at,
 coalesce(resumed_at,0),coalesce(target_at,0),coalesce(paused_at,0),coalesce(ended_at,0),note,
 coalesce(l.event_id,''),coalesce(l.original_key,'')
 FROM focus_sessions s LEFT JOIN focus_event_links l ON l.session_id=s.id WHERE `

func (s *focusSession) scan(row interface{ Scan(...any) error }) error {
	return row.Scan(&s.ID, &s.TaskID, &s.Title, &s.Mode, &s.State, &s.Planned, &s.Elapsed, &s.StartedAt,
		&s.ResumedAt, &s.TargetAt, &s.PausedAt, &s.EndedAt, &s.Note, &s.EventID, &s.OccurrenceID)
}

func readFocus(tx *sql.Tx) (focusState, error) {
	var state focusState
	c := &state.Settings
	if err := tx.QueryRow("SELECT version,work,short,long,rounds,notify,cycle FROM focus_settings WHERE id=1").
		Scan(&state.Version, &c.Work, &c.Short, &c.Long, &c.Rounds, &c.Notify, &state.Cycle); err != nil {
		return state, err
	}
	var s focusSession
	err := s.scan(tx.QueryRow(focusSelect + "state IN ('running','paused')"))
	if err == sql.ErrNoRows {
		return state, nil
	}
	state.Active = &s
	return state, err
}

func (f focusState) save(tx *sql.Tx) error {
	c := f.Settings
	return checkChange(tx.Exec(`UPDATE focus_settings SET version=version+1,work=?,short=?,long=?,rounds=?,notify=?,cycle=?
 WHERE id=1 AND version=?`, c.Work, c.Short, c.Long, c.Rounds, c.Notify, f.Cycle, f.Version))
}

func focusBreak(mode string) bool { return mode == "short" || mode == "long" }

func (c focusConfig) minutes(mode string) int64 {
	switch mode {
	case "pomodoro":
		return c.Work
	case "countup":
		return 0
	case "short":
		return c.Short
	case "long":
		return c.Long
	}
	return -1
}

type focusEvent struct {
	ID           string `json:"id"`
	OccurrenceID string `json:"occurrenceId"`
	Version      int64  `json:"version"`
}

// 使用日程原实例键。改期例外读取实际标题，取消、归档或删除的实例不能发起新专注。
func (ref focusEvent) title(ctx context.Context, tx *sql.Tx) (string, error) {
	event, err := calendar.Detail(tx, ref.ID)
	if err == nil {
		if ref.Version != 0 && ref.Version != event.Version {
			return "", fmt.Errorf("%w：日程已变化，请刷新后再开始", ErrConflict)
		}
		var fields calendar.EventFields
		fields, _, err = calendar.Selected(ctx, tx, event, ref.OccurrenceID)
		if err == nil {
			return fields.Title, nil
		}
	}
	switch {
	case errors.Is(err, calendar.ErrInvalid), errors.Is(err, calendar.ErrLimit):
		return "", fmt.Errorf("%w：请核对日程实例", ErrInvalid)
	case errors.Is(err, calendar.ErrNotFound):
		return "", fmt.Errorf("%w：日程实例不可用", ErrNotFound)
	default:
		return "", err
	}
}

func startFocus(ctx context.Context, tx *sql.Tx, now int64, mode string, planned, taskID int64, event *focusEvent) error {
	var title string
	if taskID != 0 {
		err := tx.QueryRow(`SELECT r.title FROM records r JOIN task_meta m ON r.id=m.record_id
 WHERE r.kind='task' AND r.id=? AND m.archived_at IS NULL AND m.deleted_at IS NULL`, taskID).Scan(&title)
		if err == sql.ErrNoRows {
			return fmt.Errorf("%w：关联任务不可用", ErrInvalid)
		}
		if err != nil {
			return err
		}
	}
	if event != nil {
		var err error
		title, err = event.title(ctx, tx)
		if err != nil {
			return err
		}
	}
	result, err := tx.Exec(`INSERT INTO focus_sessions(task_id,title,mode,planned,started_at,resumed_at,target_at,state)
 VALUES(nullif(?,0),?,?,?,?,?,CASE WHEN ?>0 THEN ? END,'running')`, taskID, title, mode, planned, now, now, planned, now+planned)
	if err != nil || event == nil {
		return err
	}
	sessionID, err := result.LastInsertId()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO focus_event_links(session_id,event_id,original_key) VALUES(?,?,?)`, sessionID, event.ID, event.OccurrenceID)
	return err
}

// 暂停和结束共用同一封口路径。只有运行中的专注才新增有效片段，暂停后结束不会重复累计。
func (s *focusSession) stop(tx *sql.Tx, now int64, state, note string, notify bool) error {
	if now < max(s.ResumedAt, s.PausedAt) {
		return fmt.Errorf("%w：系统时间已回退，请校正后重试", ErrConflict)
	}
	if s.State == "running" && now > s.ResumedAt {
		s.Elapsed += now - s.ResumedAt
		if !focusBreak(s.Mode) {
			if _, err := tx.Exec("INSERT INTO focus_segments(session_id,started_at,ended_at) VALUES(?,?,?)", s.ID, s.ResumedAt, now); err != nil {
				return err
			}
		}
	}
	var paused, ended any
	if state == "paused" {
		paused = now
	} else {
		ended = now
	}
	return checkChange(tx.Exec(`UPDATE focus_sessions SET state=?,elapsed=?,paused_at=?,ended_at=?,resumed_at=NULL,
 target_at=NULL,note=?,notify=? WHERE id=? AND state=?`, state, s.Elapsed, paused, ended, note, notify, s.ID, s.State))
}

func (s *focusSession) resume(tx *sql.Tx, now int64) error {
	if s.State != "paused" || now < s.PausedAt {
		return ErrConflict
	}
	var target any
	if s.Planned > 0 {
		target = now + s.Planned - s.Elapsed
	}
	return checkChange(tx.Exec(`UPDATE focus_sessions SET state='running',paused_at=NULL,resumed_at=?,target_at=?
 WHERE id=? AND state='paused'`, now, target, s.ID))
}

// 最多补算一次专注和紧随其后的一次休息。休息结束后由用户明确开启下一轮。
func DispatchFocus(db *sql.DB, now time.Time) error {
	var due bool
	err := db.QueryRow(`SELECT EXISTS(SELECT 1 FROM focus_sessions
 WHERE state IN ('running','paused') AND target_at<=?)`, now.Unix()).Scan(&due)
	if err != nil || !due {
		return err
	}
	_, err = transaction(db, func(tx *sql.Tx) (int, error) {
		f, err := readFocus(tx)
		if err != nil {
			return 0, err
		}
		s := f.Active
		if s == nil || s.State != "running" || s.TargetAt == 0 || s.TargetAt > now.Unix() {
			return 0, nil
		}
		if err = s.stop(tx, s.TargetAt, "finished", "", f.Settings.Notify); err != nil {
			return 0, err
		}
		if s.Mode == "pomodoro" {
			f.Cycle = (f.Cycle + 1) % f.Settings.Rounds
			mode := "short"
			if f.Cycle == 0 {
				mode = "long"
			}
			length := 60 * f.Settings.minutes(mode)
			if err = startFocus(context.Background(), tx, s.TargetAt, mode, length, 0, nil); err != nil {
				return 0, err
			}
			if now.Unix() >= s.TargetAt+length {
				if err = checkChange(tx.Exec(`UPDATE focus_sessions SET elapsed=planned,ended_at=target_at,
 resumed_at=NULL,target_at=NULL,state='finished',notify=? WHERE state='running' AND mode=?`, f.Settings.Notify, mode)); err != nil {
					return 0, err
				}
			}
		}
		return 0, f.save(tx)
	})
	return err
}

type FocusArrival struct {
	ID      int64  `json:"id"`
	Mode    string `json:"mode"`
	EndedAt int64  `json:"endedAt"`
}

// 仅返回最近自动到期的提示。无需在提醒中暴露任务标题、专注备注。
func FocusNotice(db *sql.DB) (*FocusArrival, error) {
	var a FocusArrival
	err := db.QueryRow(`SELECT id,mode,ended_at FROM focus_sessions WHERE state='finished' AND deleted_at IS NULL
 AND ended_at BETWEEN unixepoch()-300 AND unixepoch() AND notify=1
 AND EXISTS(SELECT 1 FROM focus_settings WHERE notify=1) ORDER BY ended_at DESC,id DESC LIMIT 1`).Scan(&a.ID, &a.Mode, &a.EndedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &a, err
}
