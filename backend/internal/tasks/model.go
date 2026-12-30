// Package tasks 管理待办及分类。所有业务写入同时维护旧版 records 投影。
package tasks

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

var (
	ErrInvalid  = errors.New("待办参数无效")
	ErrNotFound = errors.New("待办不存在或不可用")
	ErrConflict = errors.New("待办已被修改，请刷新后重试")
)

const (
	InboxID int64 = 1
	Todo          = "todo"
	Doing         = "doing"
	Done          = "done"
)

// 可选外键在 Go 中以 0 表示未设置，数据库中使用 NULL。
// 精确事件时间均为 Unix 秒，未知历史时间不推算。
type Task struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	ListID    int64  `json:"listId"`
	SectionID int64  `json:"sectionId"`
	ParentID  int64  `json:"parentId"`
	Priority  int    `json:"priority"`
	Status    string `json:"status"`
	Schedule

	TimeBlock      *TimeBlock `json:"timeBlock,omitempty"`
	BlockID        int64      `json:"blockId,omitempty"`
	TimeBlocks     []Segment  `json:"timeBlocks,omitempty"`
	primaryBlockID int64

	SortOrder       int64   `json:"sortOrder"`
	EstimateMinutes int     `json:"estimateMinutes"`
	SeriesID        int64   `json:"seriesId"`
	Repeating       bool    `json:"repeating"`
	AlertCount      int     `json:"alertCount"`
	TagIDs          []int64 `json:"tagIds"`
	Remind          bool    `json:"remind"`
	CreatedAt       *int64  `json:"createdAt"`
	CompletedAt     *int64  `json:"completedAt"`
	ArchivedAt      *int64  `json:"archivedAt"`
	DeletedAt       *int64  `json:"deletedAt"`
	UpdatedAt       int64   `json:"updatedAt"`
	Version         int64   `json:"version"`
	ChildCount      int     `json:"childCount"`
	ChildDone       int     `json:"childDone"`
}

// Patch 区分未提交与主动清空。排期作为一组提交，避免保留孤立的时钟字段。
type Patch struct {
	Title, Body                 *string
	ListID, SectionID, ParentID *int64
	Priority                    *int
	Status                      *string
	Schedule                    *Schedule
	SortOrder                   *int64
	EstimateMinutes             *int
	TagIDs                      *[]int64
	Remind                      *bool
}

func assign[T any](to *T, value *T) {
	if value != nil {
		*to = *value
	}
}

func (p Patch) apply(t *Task) {
	assign(&t.Title, p.Title)
	assign(&t.Body, p.Body)
	if p.ListID != nil && t.ListID != *p.ListID {
		t.SectionID = 0
	}
	assign(&t.ListID, p.ListID)
	assign(&t.SectionID, p.SectionID)
	assign(&t.ParentID, p.ParentID)
	assign(&t.Priority, p.Priority)
	assign(&t.Status, p.Status)
	assign(&t.Schedule, p.Schedule)
	assign(&t.SortOrder, p.SortOrder)
	assign(&t.EstimateMinutes, p.EstimateMinutes)
	assign(&t.TagIDs, p.TagIDs)
	assign(&t.Remind, p.Remind)
}

func validText(s string, max int) bool {
	return s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= max &&
		strings.IndexFunc(s, func(r rune) bool { return r < 32 || r == 127 }) < 0
}

func validStatus(status string) bool { return status == Todo || status == Doing || status == Done }

func transaction[T any](db *sql.DB, run func(*sql.Tx) (T, error)) (T, error) {
	return transactionContext(context.Background(), db, run)
}

func transactionContext[T any](ctx context.Context, db *sql.DB, run func(*sql.Tx) (T, error)) (T, error) {
	var zero T
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return zero, err
	}
	defer tx.Rollback()
	result, err := run(tx)
	if err != nil {
		return zero, err
	}
	if err = tx.Commit(); err != nil {
		return zero, err
	}
	return result, nil
}
