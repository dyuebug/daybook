package tasks

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// 仅允许本阶段可编辑的字段。排期合并时以同一事务中的任务版本为基准。
type edits struct {
	Title           *string `json:"title"`
	Body            *string `json:"body"`
	Status          *string `json:"status"`
	ListID          *int64  `json:"listId"`
	Priority        *int    `json:"priority"`
	EstimateMinutes *int    `json:"estimateMinutes"`
	Remind          *bool   `json:"remind"`
	StartDate       *string `json:"startDate"`
	StartTime       *string `json:"startTime"`
	DueDate         *string `json:"dueDate"`
	DueTime         *string `json:"dueTime"`
	AllDay          *bool   `json:"allDay"`
	// 省略未提供的新字段，保持旧请求的幂等指纹。
	SectionID   *int64   `json:"sectionId,omitempty"`
	TagIDs      *[]int64 `json:"tagIds,omitempty"`
	RepeatScope *string  `json:"repeatScope,omitempty"`
}

type mutation struct {
	edits
	RequestID string          `json:"requestId"`
	Instance  string          `json:"instance"`
	Version   int64           `json:"version"`
	Name      *string         `json:"name"`
	ParentID  *int64          `json:"parentId,omitempty"`
	Repeat    *repeatChange   `json:"repeatChange,omitempty"`
	Document  *documentChange `json:"documentChange,omitempty"`
	Block     *blockChange    `json:"blockChange,omitempty"`
}

func (e edits) patch(s Schedule) Patch {
	p := Patch{Title: e.Title, Body: e.Body, Status: e.Status, ListID: e.ListID, SectionID: e.SectionID,
		TagIDs: e.TagIDs, Priority: e.Priority, EstimateMinutes: e.EstimateMinutes, Remind: e.Remind}
	if e.StartDate != nil || e.StartTime != nil || e.DueDate != nil || e.DueTime != nil || e.AllDay != nil {
		assign(&s.StartDate, e.StartDate)
		assign(&s.StartTime, e.StartTime)
		assign(&s.DueDate, e.DueDate)
		assign(&s.DueTime, e.DueTime)
		if e.AllDay != nil && *e.AllDay {
			s.StartTime, s.DueTime = "", ""
		}
		p.Schedule = &s
	}
	return p
}

var requestKey = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)

func (m mutation) validate(op string, id int64) error {
	if (op == "documents") != (m.Document != nil) || op == "documents" && (m.Instance == "" || m.RequestID == "" || id <= 0) {
		return ErrInvalid
	}
	if (op == "time-block") != (m.Block != nil) || op == "time-block" && (m.RequestID == "" || m.Instance == "" || id <= 0) {
		return ErrInvalid
	}
	if (op == "repeat") != (m.Repeat != nil) || op == "repeat" && (m.RequestID == "" || m.Instance == "") {
		return ErrInvalid
	}
	if m.RepeatScope != nil {
		if op != "item" || (*m.RepeatScope != "one" && *m.RepeatScope != "future") {
			return ErrInvalid
		}
		fields := m.edits
		fields.RepeatScope = nil
		if fields == (edits{}) {
			return ErrInvalid
		}
	}
	if m.ParentID != nil && (op != "collection" || *m.ParentID < 0) {
		return ErrInvalid
	}
	if m.RequestID != "" && !requestKey.MatchString(m.RequestID) {
		return ErrInvalid
	}
	if id == 0 && m.Version != 0 || id > 0 && m.Version < 1 {
		return ErrInvalid
	}
	if (op == "lists") != (m.Name != nil) {
		return ErrInvalid
	}
	editable := op == "item" || op == "collection"
	if editable && m.edits == (edits{}) || !editable && m.edits != (edits{}) {
		return ErrInvalid
	}
	if op == "collection" && m.Title == nil {
		return fmt.Errorf("%w：请填写标题", ErrInvalid)
	}
	if m.AllDay != nil && *m.AllDay && ((m.StartTime != nil && *m.StartTime != "") || (m.DueTime != nil && *m.DueTime != "")) {
		return fmt.Errorf("%w：全天任务不能同时指定具体时刻", ErrInvalid)
	}
	if m.EstimateMinutes != nil && (*m.EstimateMinutes < 0 || int64(*m.EstimateMinutes) > 1<<53-1) {
		return fmt.Errorf("%w：预计耗时必须是非负整数分钟", ErrInvalid)
	}
	if m.ListID != nil && *m.ListID <= 0 || m.Status != nil && !validStatus(*m.Status) {
		return ErrInvalid
	}
	if m.Title != nil && !validText(strings.TrimSpace(*m.Title), 120) {
		return fmt.Errorf("%w：标题需为 1 至 120 字，不可包含控制符", ErrInvalid)
	}
	if m.Body != nil && len(*m.Body) > 60000 {
		return fmt.Errorf("%w：描述最多 60000 字节", ErrInvalid)
	}
	return nil
}

type result struct {
	task      Task
	list      TaskList
	undoToken string
}

// CreateQuickTask 与待办页共用收集箱、日期校验和幂等凭证。
func CreateQuickTask(db *sql.DB, instance, requestID, title, day string) (Task, error) {
	if instance == "" || requestID == "" {
		return Task{}, ErrInvalid
	}
	out, err := mutate(db, "collection", 0, mutation{Instance: instance, RequestID: requestID, edits: edits{
		Title: &title, DueDate: &day,
	}})
	return out.task, err
}

// 凭证与业务写入同事务提交。重试时仅回读原结果，绝不重新执行已提交的请求。
func mutate(db *sql.DB, op string, id int64, m mutation) (result, error) {
	if err := m.validate(op, id); err != nil {
		return result{}, err
	}
	return transaction(db, func(tx *sql.Tx) (result, error) {
		return mutateTx(tx, op, id, m, nil)
	})
}

// 调用者先校验命令。额外的首次写入约束放在回执查询之后，避免拒绝已成功的重试。
func mutateTx(tx *sql.Tx, op string, id int64, m mutation, before func() error) (result, error) {
	if m.Instance != "" {
		if err := checkInstance(tx, m.Instance); err != nil {
			return result{}, err
		}
	}
	if m.RequestID == "" {
		return applyMutation(tx, op, id, m)
	}
	encoded, err := json.Marshal([]any{op, id, m})
	if err != nil {
		return result{}, err
	}
	sum := sha256.Sum256(encoded)
	var fingerprint []byte
	var target, version int64
	err = tx.QueryRow("SELECT fingerprint,result_id,result_version FROM task_requests WHERE request_id=?", m.RequestID).Scan(&fingerprint, &target, &version)
	if err == nil {
		if !bytes.Equal(fingerprint, sum[:]) {
			return result{}, ErrConflict
		}
		out, err := replay(tx, op, target, version)
		if err == nil && (op == "item" || op == "delete") {
			out.undoToken, err = replayToken(tx, m.RequestID)
		}
		return out, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return result{}, err
	}
	if before != nil {
		if err = before(); err != nil {
			return result{}, err
		}
	}
	out, err := applyMutation(tx, op, id, m)
	if err != nil {
		return result{}, err
	}
	target, version = out.task.ID, out.task.Version
	if op == "lists" {
		target = out.list.ID
	}
	_, err = tx.Exec("INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES(?,?,?,?)", m.RequestID, sum[:], target, version)
	return out, err
}

func replay(tx *sql.Tx, op string, id, version int64) (result, error) {
	if op == "lists" {
		var l TaskList
		err := tx.QueryRow(`SELECT id,name,color,icon,sort_order,coalesce(folder_id,0) FROM task_lists WHERE id=? AND archived_at IS NULL`, id).Scan(&l.ID, &l.Name, &l.Color, &l.Icon, &l.SortOrder, &l.FolderID)
		if errors.Is(err, sql.ErrNoRows) {
			return result{}, ErrNotFound
		}
		return result{list: l}, err
	}
	t, err := scanTask(tx.QueryRow(projection+"m.record_id=?", id))
	if err != nil {
		return result{}, err
	}
	if t.Version != version {
		return result{}, ErrConflict
	}
	return result{task: t}, nil
}

func applyMutation(tx *sql.Tx, op string, id int64, m mutation) (result, error) {
	switch op {
	case "lists":
		l, err := CreateList(tx, TaskList{Name: *m.Name})
		if err == nil {
			err = bumpCatalog(tx)
		}
		return result{list: l}, err
	case "collection":
		var t Task
		m.patch(Schedule{}).apply(&t)
		assign(&t.ParentID, m.ParentID)
		created, err := create(tx, t)
		return result{task: created}, err
	case "restore":
		changed, err := changeDeleted(tx, id, m.Version, false)
		return result{task: changed}, err
	case "delete":
		var hasChildren bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM task_meta WHERE parent_id=? AND deleted_at IS NULL AND archived_at IS NULL)", id).Scan(&hasChildren); err != nil {
			return result{}, err
		}
		if hasChildren {
			return result{}, fmt.Errorf("%w：请一起确认关联的子任务", ErrConflict)
		}
		token, err := saveUndo(tx, m.RequestID, []int64{id})
		if err != nil {
			return result{}, err
		}
		changed, err := changeDeleted(tx, id, m.Version, true)
		return result{task: changed, undoToken: token}, err
	}
	current, err := Get(tx, id)
	if err != nil {
		return result{}, err
	}
	if m.Version != current.Version {
		return result{}, ErrConflict
	}
	if op == "repeat" {
		changed, err := m.Repeat.apply(tx, current)
		return result{task: changed}, err
	}
	if op == "documents" {
		changed, err := m.Document.apply(tx, current)
		return result{task: changed}, err
	}
	if op == "time-block" {
		changed, err := m.Block.apply(tx, current)
		return result{task: changed}, err
	}
	if op == "copy" {
		// 只复制当前项，不重发原提醒，也不继承历史状态和父子关系。
		title := []rune(current.Title)
		copyTask, err := create(tx, Task{
			Title: string(title[:min(len(title), 116)]) + "（副本）", Body: current.Body,
			ListID: current.ListID, SectionID: current.SectionID, TagIDs: current.TagIDs,
			EstimateMinutes: current.EstimateMinutes, Schedule: current.Schedule, Priority: current.Priority,
		})
		return result{task: copyTask}, err
	}
	var token string
	if m.Status != nil && *m.Status != current.Status || m.ListID != nil && *m.ListID != current.ListID || m.Priority != nil && *m.Priority != current.Priority {
		token, err = saveUndo(tx, m.RequestID, []int64{id})
		if err != nil {
			return result{}, err
		}
	}
	var future *edits
	if m.RepeatScope != nil && *m.RepeatScope == "future" {
		future = &m.edits
	}
	if future != nil && token != "" {
		if err = rememberTemplates(tx, token, m.ListID != nil && *m.ListID != current.ListID, m.Priority != nil); err != nil {
			return result{}, err
		}
	}
	changed, err := updateScoped(tx, current, m.patch(current.Schedule), future)
	if err == nil && token != "" && (m.SectionID != nil || m.TagIDs != nil) {
		err = preserveCatalogEdits(tx, token, current, changed)
	}
	return result{task: changed, undoToken: token}, err
}
