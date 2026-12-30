package tasks

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"daybook/backend/internal/storage"
)

// 只保存可复制的任务属性。原 ID 仅用于快照内部映射，不复用提醒、历史或执行块。
type templateTask struct {
	ID       int64   `json:"id"`
	Parent   int64   `json:"parent"`
	Section  int64   `json:"section"`
	Title    string  `json:"title"`
	Body     string  `json:"body"`
	Priority int     `json:"priority"`
	Estimate int     `json:"estimate"`
	Tags     []int64 `json:"tags"`
	Schedule
}

type taskTemplate struct {
	BaseDate string         `json:"baseDate"`
	Sections []Section      `json:"sections,omitempty"`
	Tasks    []templateTask `json:"tasks"`
}

type templateEntry struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Count    int    `json:"count"`
	BaseDate string `json:"baseDate"`
}

func templateIndex(tx *sql.Tx, instance string) (any, error) {
	entries, err := storage.Query(tx, `SELECT id,name,kind,json_array_length(content,'$.tasks'),json_extract(content,'$.baseDate')
 FROM task_templates ORDER BY id DESC`, func(rows *sql.Rows, t *templateEntry) error {
		return rows.Scan(&t.ID, &t.Name, &t.Kind, &t.Count, &t.BaseDate)
	})
	return map[string]any{"instance": instance, "items": entries}, err
}

func (q structureAction) changeTemplate(tx *sql.Tx) (out structureReceipt, err error) {
	q.Name = strings.TrimSpace(q.Name)
	if q.PeerID != 0 || q.PeerVersion != 0 || q.Direction != "" || (q.ParentID != 0 && q.Action != "apply") {
		return out, ErrInvalid
	}
	if q.Action == "delete" {
		if q.TemplateID < 1 || q.SourceID != 0 || q.ListID != 0 || q.BaseDate != "" || q.Version != 0 || q.Name != "" {
			return out, ErrInvalid
		}
		return structureReceipt{q.TemplateID, 1}, checkChange(tx.Exec("DELETE FROM task_templates WHERE id=?", q.TemplateID))
	}
	if !ValidDate(q.BaseDate) {
		return out, ErrInvalid
	}
	if q.Action == "copyTree" {
		if q.SourceID < 1 || q.Version < 1 || q.ListID < 1 || q.TemplateID != 0 || q.Name != "" {
			return out, ErrInvalid
		}
		snapshot, err := q.snapshot(tx, "task")
		if err != nil {
			return out, err
		}
		title := []rune(snapshot.Tasks[0].Title)
		snapshot.Tasks[0].Title = string(title[:min(len(title), 116)]) + "（副本）"
		return snapshot.instantiate(tx, "task", q)
	}
	if q.Action == "apply" {
		if q.TemplateID < 1 || q.SourceID != 0 || q.ParentID < 0 || (q.ParentID == 0 && q.Version != 0) {
			return out, ErrInvalid
		}
		var kind, content string
		err = tx.QueryRow("SELECT kind,content FROM task_templates WHERE id=?", q.TemplateID).Scan(&kind, &content)
		if err == sql.ErrNoRows {
			return out, ErrNotFound
		}
		if err != nil {
			return out, err
		}
		var snapshot taskTemplate
		if err = json.Unmarshal([]byte(content), &snapshot); err != nil {
			return out, err
		}
		return snapshot.instantiate(tx, kind, q)
	}
	if q.TemplateID != 0 || q.SourceID < 1 || q.ListID != 0 || !validText(q.Name, 120) {
		return out, ErrInvalid
	}
	kind := "task"
	switch q.Action {
	case "saveList":
		if q.Version != 0 {
			return out, ErrInvalid
		}
		kind = "list"
	case "saveTask":
		if q.Version < 1 {
			return out, ErrInvalid
		}
	default:
		return out, ErrInvalid
	}
	snapshot, err := q.snapshot(tx, kind)
	if err != nil {
		return out, err
	}
	content, err := json.Marshal(snapshot)
	if err != nil {
		return out, err
	}
	err = tx.QueryRow("INSERT INTO task_templates(name,kind,content,created_at) VALUES(?,?,?,unixepoch()) RETURNING id", q.Name, kind, string(content)).Scan(&out.ID)
	out.Version = 1
	return
}

const maxTemplateTasks = 500

func (q structureAction) snapshot(tx *sql.Tx, kind string) (s taskTemplate, err error) {
	s.BaseDate = q.BaseDate
	condition := "(m.record_id=?1 OR m.parent_id=?1)"
	if kind == "list" {
		var ok bool
		err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM task_lists WHERE id=? AND archived_at IS NULL)", q.SourceID).Scan(&ok)
		if err != nil {
			return s, err
		}
		if !ok {
			return s, ErrNotFound
		}
		condition = "m.list_id=?1"
		s.Sections, err = storage.Query(tx, "SELECT id,name,sort_order FROM task_sections WHERE list_id=? ORDER BY sort_order,id", func(rows *sql.Rows, x *Section) error { return rows.Scan(&x.ID, &x.Name, &x.SortOrder) }, q.SourceID)
		if err != nil {
			return s, err
		}
	} else {
		t, err := Get(tx, q.SourceID)
		if err != nil {
			return s, err
		}
		if t.Version != q.Version {
			return s, ErrConflict
		}
	}
	// 父项在前。清单中父项已归档或删除的可见子任务提升为顶层。
	previous := map[int64]bool{}
	s.Tasks, err = storage.Query(tx, `SELECT m.record_id,coalesce(m.parent_id,0),coalesce(m.section_id,0),
 r.title,r.body,m.priority,m.estimate_minutes,m.start_date,m.start_time,m.due_date,m.due_time,m.all_day,
 (SELECT json_group_array(tag_id) FROM task_tag_links l WHERE l.record_id=m.record_id)
 FROM task_meta m JOIN records r ON r.id=m.record_id WHERE `+visibleTask+" AND "+condition+
		" ORDER BY m.parent_id IS NOT NULL,m.sort_order,m.record_id LIMIT ?2", func(rows *sql.Rows, x *templateTask) error {
		var tags string
		if err := rows.Scan(&x.ID, &x.Parent, &x.Section, &x.Title, &x.Body, &x.Priority, &x.Estimate, &x.StartDate, &x.StartTime, &x.DueDate, &x.DueTime, &x.AllDay, &tags); err != nil {
			return err
		}
		if !previous[x.Parent] {
			x.Parent = 0
		}
		previous[x.ID] = true
		return json.Unmarshal([]byte(tags), &x.Tags)
	}, q.SourceID, maxTemplateTasks+1)
	if err == nil && len(s.Tasks) > maxTemplateTasks {
		err = fmt.Errorf("%w：每个模板最多包含 %d 项任务", ErrInvalid, maxTemplateTasks)
	}
	return
}

func (s taskTemplate) instantiate(tx *sql.Tx, kind string, q structureAction) (out structureReceipt, err error) {
	if !ValidDate(s.BaseDate) || len(s.Tasks) > maxTemplateTasks {
		return out, ErrInvalid
	}
	sections := map[int64]int64{}
	listID := q.ListID
	if q.ParentID > 0 {
		if kind != "task" || len(s.Tasks) != 1 || listID != 0 || q.Version < 1 {
			return out, ErrInvalid
		}
		parent, err := Get(tx, q.ParentID)
		if err != nil {
			return out, err
		}
		if parent.Version != q.Version || parent.ParentID != 0 {
			return out, ErrConflict
		}
		listID = parent.ListID
	}
	if kind == "list" {
		if listID != 0 || !validText(q.Name, 120) {
			return out, ErrInvalid
		}
		list, err := CreateList(tx, TaskList{Name: q.Name})
		if err != nil {
			return out, err
		}
		listID = list.ID
		out = structureReceipt{list.ID, 1}
		for _, src := range s.Sections {
			x, err := CreateSection(tx, Section{ListID: listID, Name: src.Name, SortOrder: src.SortOrder})
			if err != nil {
				return out, err
			}
			sections[src.ID] = x.ID
		}
		if err = bumpCatalog(tx); err != nil {
			return out, err
		}
	} else if listID < 1 || q.Name != "" || len(s.Tasks) == 0 {
		return out, ErrInvalid
	}
	delta := int((naturalDate(q.BaseDate).Unix() - naturalDate(s.BaseDate).Unix()) / 86400)
	shift := func(day string) string {
		if day == "" {
			return ""
		}
		return naturalDate(day).AddDate(0, 0, delta).Format(time.DateOnly)
	}
	mapped := map[int64]int64{0: q.ParentID}
	for _, src := range s.Tasks {
		if src.Parent != 0 && mapped[src.Parent] == 0 {
			return out, ErrInvalid
		}
		src.StartDate, src.DueDate = shift(src.StartDate), shift(src.DueDate)
		created, err := create(tx, Task{Title: src.Title, Body: src.Body, ListID: listID, ParentID: mapped[src.Parent],
			SectionID: sections[src.Section], Priority: src.Priority, EstimateMinutes: src.Estimate, TagIDs: src.Tags, Schedule: src.Schedule})
		if err != nil {
			return out, err
		}
		mapped[src.ID] = created.ID
		if out.ID == 0 {
			out = structureReceipt{created.ID, created.Version}
		}
	}
	return out, nil
}
