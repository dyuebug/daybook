package tasks

import (
	"context"
	"database/sql"
	"time"
)

// AgentList 在调用方核验实例的同一快照内查询，不导出工作区内部筛选字段。
func AgentList(ctx context.Context, tx *sql.Tx, f Filter) ([]Task, error) {
	return list(ctx, tx, f, false)
}

// AgentTask 限制助手可写字段，仍通过待办页的版本、撤销与幂等路径提交。
type AgentTask struct {
	ID, Version, ListID          int64
	Title, Body, DueDate, Status string
}

func (d AgentTask) mutation(instance, requestID string) (string, mutation, error) {
	op := "item"
	m := mutation{Instance: instance, RequestID: requestID, Version: d.Version}
	if d.ID == 0 {
		op = "collection"
		m.ListID = &d.ListID
	}
	if d.Title != "" {
		m.Title = &d.Title
	}
	if d.Body != "" {
		m.Body = &d.Body
	}
	if d.DueDate != "" {
		m.DueDate = &d.DueDate
	}
	if d.Status != "" {
		m.Status = &d.Status
	}
	return op, m, m.validate(op, d.ID)
}

func (d AgentTask) Validate(tx *sql.Tx, current Task) error {
	_, m, err := d.mutation("", "")
	if err != nil {
		return err
	}
	parent, listID := current.ParentID, current.ListID
	if d.ID == 0 {
		current.Status = Todo
	}
	m.patch(current.Schedule).apply(&current)
	return validate(tx, &current, parent, listID, d.ID == 0 || m.DueDate != nil)
}

func (d AgentTask) Save(tx *sql.Tx, instance, requestID string) (Task, error) {
	if instance == "" || requestID == "" {
		return Task{}, ErrInvalid
	}
	op, m, err := d.mutation(instance, requestID)
	if err != nil {
		return Task{}, err
	}
	out, err := mutateTx(tx, op, d.ID, m, nil)
	return out.task, err
}

// AgentHabit 只对目标日期读一次，使用领域定义的单次步长，关联健康的日期不允许直接打卡。
func AgentHabit(tx *sql.Tx, id int64, date string) (name string, version int64, amount float64, unit string, err error) {
	items, err := readHabitForWrite(tx, id, "check", date)
	if err != nil {
		return "", 0, 0, "", err
	}
	if len(items) != 1 || items[0].Archived || items[0].Deleted {
		return "", 0, 0, "", ErrNotFound
	}
	h := items[0]
	g := h.goalAt(date)
	link, err := activeHealthLink(tx, id, date)
	if err != nil {
		return "", 0, 0, "", err
	}
	if link != nil || date < h.StartDate || !h.planned(date, g) || h.entries[date].skipped {
		return "", 0, 0, "", ErrInvalid
	}
	if g.RecordType == "boolean" && h.entries[date].amount > 0 {
		return "", 0, 0, "", ErrConflict
	}
	return h.Name, h.Version, h.stepFor(g), g.Unit, nil
}

func AgentCheck(tx *sql.Tx, instance, requestID string, id, version int64, date string, now time.Time) (int64, error) {
	if err := checkInstance(tx, instance); err != nil {
		return 0, err
	}
	return (habitRequest{Instance: instance, RequestID: requestID, ID: id, Version: version, Action: "check", Date: date}).save(tx, now)
}
