package records

import (
	"database/sql"
	"time"

	"daybook/backend/internal/tasks"
)

func ValidateAgentNote(r Record) error {
	if r.Kind != "note" || r.ID != 0 {
		return tasks.ErrInvalid
	}
	return r.validateAt(r.Date, time.Local)
}

// AgentDrink 与健康快捷记录共享回执、测量和关联习惯投影。调用方同一事务内校验实例。
func AgentDrink(tx *sql.Tx, instance, requestID, date string, ml int, now time.Time) (int64, error) {
	if instance == "" || !healthRequestID.MatchString(requestID) || ml <= 0 {
		return 0, tasks.ErrInvalid
	}
	amount := float64(ml)
	r, err := (healthRequest{Action: "drink", Instance: instance, RequestID: requestID, Date: date, Amount: &amount}).save(tx, now, true)
	return r.ID, err
}
