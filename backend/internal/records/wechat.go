package records

import (
	"database/sql"
	"time"

	"daybook/backend/internal/tasks"
)

func AgentWeight(tx *sql.Tx, instance, requestID, date, clock string, kg float64, now time.Time) (int64, error) {
	if instance == "" || !healthRequestID.MatchString(requestID) || kg <= 0 {
		return 0, tasks.ErrInvalid
	}
	out, err := (healthRequest{Action: "create", Instance: instance, RequestID: requestID, Date: date, Time: clock, Title: "体重", Metric: "weight", Amount: &kg}).save(tx, now, false)
	return out.ID, err
}

func AgentUndoDrink(tx *sql.Tx, instance, requestID string, id, version int64, now time.Time) error {
	if instance == "" || !healthRequestID.MatchString(requestID) || version != 1 {
		return tasks.ErrInvalid
	}
	_, err := (healthRequest{Action: "delete", Instance: instance, RequestID: requestID, ID: id, Version: version, Metric: "water"}).save(tx, now, false)
	return err
}
