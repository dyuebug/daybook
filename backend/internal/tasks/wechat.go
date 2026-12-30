package tasks

import (
	"context"
	"database/sql"
	"time"
)

// SaveTimed 只为新任务设置到期时刻和提醒，仍走原有请求回执。
func (d AgentTask) SaveTimed(tx *sql.Tx, instance, requestID, clock string) (Task, error) {
	if d.ID != 0 || d.DueDate == "" || clock == "" || instance == "" || requestID == "" {
		return Task{}, ErrInvalid
	}
	op, m, err := d.mutation(instance, requestID)
	if err != nil {
		return Task{}, err
	}
	remind, allDay := true, false
	m.DueTime, m.Remind, m.AllDay = &clock, &remind, &allDay
	if err = m.validate(op, 0); err != nil {
		return Task{}, err
	}
	out, err := mutateTx(tx, op, 0, m, nil)
	return out.task, err
}

func AgentCheckMinutes(tx *sql.Tx, instance, requestID string, id, version int64, date string, minutes int, now time.Time) (int64, error) {
	if err := checkInstance(tx, instance); err != nil {
		return 0, err
	}
	if minutes < 1 || minutes > 1440 {
		return 0, ErrInvalid
	}
	amount := float64(minutes)
	return (habitRequest{Instance: instance, RequestID: requestID, ID: id, Version: version, Action: "check", Date: date, Amount: &amount}).save(tx, now)
}

func AgentFocusVersion(tx *sql.Tx) (int64, error) {
	f, err := readFocus(tx)
	if err == nil && f.Active != nil {
		return 0, ErrConflict
	}
	return f.Version, err
}

func AgentStartFocus(ctx context.Context, tx *sql.Tx, instance, requestID string, version int64, minutes int, now time.Time) error {
	if err := checkInstance(tx, instance); err != nil {
		return err
	}
	if minutes < 1 || minutes > 1440 {
		return ErrInvalid
	}
	return (focusCommand{Instance: instance, RequestID: requestID, Version: &version, Action: "start", Mode: "pomodoro", Minutes: int64(minutes)}).save(ctx, tx, now.Unix())
}
