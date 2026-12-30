package backend

import (
	"database/sql"
	"encoding/json"
	"errors"

	"daybook/backend/internal/calendar"
)

// 只为尚未拥有原生关系的组合建边。正反方向共用唯一主键。
func supportsLink(a, b string) bool {
	switch a {
	case "tag":
		return linkOne(b, "project goal inbox task note document event focus habit transaction budget saving")
	case "goal":
		return linkOne(b, "task project habit saving")
	case "project":
		return linkOne(b, "task event document note transaction budget inbox")
	case "task":
		return b == "note"
	}
	return false
}
func (s linkSession) view(r EntityRef) (RefView, error) {
	if !linkKind(r.Kind) {
		return s.Resolve(s.ctx, s.tx, r)
	}
	i, err := s.item(r)
	if err != nil {
		return RefView{}, err
	}
	return RefView{Ref: i.Ref, Title: i.Title, Category: i.Category, Status: i.Status, Date: i.Start, Done: i.Status == "done"}, nil
}
func missingLink(err error) bool {
	return errors.Is(err, calendar.ErrNotFound) || errors.Is(err, sql.ErrNoRows)
}
func (s linkSession) checked(r EntityRef) (RefView, error) {
	v, err := s.view(r)
	if err == nil && v.Ref.Version != r.Version {
		return v, calendar.ErrVersion
	}
	return v, err
}
func (s linkSession) edge(c linkChange) (EntityRef, error) {
	a, b := c.Ref, c.Target
	if !supportsLink(a.Kind, b.Kind) && !supportsLink(b.Kind, a.Kind) {
		return a, calendar.ErrInvalid
	}
	source, err := s.checked(a)
	if err != nil {
		return a, err
	}
	target, err := s.checked(b)
	// 已失效的旧知识库引用只能断开，不能跳转到同 ID 的新文档。
	stale := b.Kind == "document" && b.Instance == s.Instance && s.KnowledgeInstance != "" && b.KnowledgeInstance != s.KnowledgeInstance && s.Local
	if err != nil && !(c.Action == "unlink" && (missingLink(err) || stale)) {
		return a, err
	}
	if c.Action == "link" && (linkKind(a.Kind) && source.Status == "archived" || linkKind(b.Kind) && target.Status == "archived") {
		return a, calendar.ErrInvalid
	}
	if !supportsLink(a.Kind, b.Kind) {
		a, b = b, a
	}
	query := "INSERT OR IGNORE INTO link_edges(source,target,created) VALUES(?,?,?)"
	args := []any{linkKey(a), linkKey(b), s.now}
	if c.Action == "unlink" {
		query = "DELETE FROM link_edges WHERE source=? AND target=?"
		args = args[:2]
	}
	result, err := s.tx.Exec(query, args...)
	if err != nil {
		return a, err
	}
	ref := c.Ref
	if n, _ := result.RowsAffected(); n == 0 {
		return ref, nil
	}
	for _, r := range []EntityRef{a, b} {
		if !linkKind(r.Kind) {
			continue
		}
		item, err := s.item(r)
		if err != nil {
			return ref, err
		}
		updated, err := s.save(item, c.Action, "")
		if err != nil {
			return ref, err
		}
		if r == c.Ref {
			ref = updated
		}
	}
	return ref, nil
}
func (s linkSession) remove(r EntityRef) error {
	k := linkKey(r)
	if _, err := s.tx.Exec("DELETE FROM link_edges WHERE source=? OR target=?", k, k); err != nil {
		return err
	}
	res, err := s.tx.Exec("DELETE FROM link_items WHERE id=? AND instance=? AND kind=? AND version=?", r.ID, r.Instance, r.Kind, r.Version)
	if err == nil {
		if n, _ := res.RowsAffected(); n != 1 {
			return calendar.ErrVersion
		}
	}
	return err
}
func (s linkSession) mutate(c linkChange) (EntityRef, error) {
	if c.Action == "link" || c.Action == "unlink" {
		return s.edge(c)
	}
	r := c.Ref
	i, err := s.item(r)
	if err != nil {
		return r, err
	}
	if i.Ref.Version != r.Version {
		return r, calendar.ErrVersion
	}
	if i.Status == "archived" && !linkOne(c.Action, "restore delete") {
		return r, calendar.ErrInvalid
	}
	switch c.Action {
	case "edit":
		if i.Kind != c.Item.Kind || i.Category != c.Item.Category && (i.Category == "wechat" || i.Category == "money" || c.Item.Category == "money") {
			return r, calendar.ErrInvalid
		}
		if err := c.Item.validate(i.Category == "wechat"); err != nil {
			return r, err
		}
		i.linkFields = c.Item
	case "archive":
		i.Previous = i.Status
		i.Status = "archived"
	case "restore":
		if i.Status != "archived" {
			return r, calendar.ErrInvalid
		}
		i.Status = i.Previous
		i.Previous = ""
		if i.Status == "" {
			i.Status = "active"
		}
	case "delete":
		return r, s.remove(r)
	case "merge":
		if i.Kind != "tag" || c.Target.Kind != "tag" || c.Target.ID == r.ID {
			return r, calendar.ErrInvalid
		}
		dst, err := s.item(c.Target)
		if err != nil {
			return r, err
		}
		if dst.Ref.Version != c.Target.Version {
			return r, calendar.ErrVersion
		}
		if dst.Status == "archived" {
			return r, calendar.ErrInvalid
		}
		if _, err = s.tx.Exec("INSERT OR IGNORE INTO link_edges SELECT ?,target,created FROM link_edges WHERE source=?", linkKey(dst.Ref), linkKey(r)); err != nil {
			return r, err
		}
		if err = s.remove(r); err != nil {
			return r, err
		}
		i = dst
	case "review":
		if i.Kind != "goal" || !linkText(c.Memo, 2000) {
			return r, calendar.ErrInvalid
		}
	default:
		return r, calendar.ErrInvalid
	}
	return s.save(i, c.Action, c.Memo)
}

type linkRelated struct {
	RefView
	Native  bool `json:"native,omitempty"`
	Missing bool `json:"missing,omitempty"`
}

func (s linkSession) related(r EntityRef) ([]linkRelated, error) {
	out := []linkRelated{}
	if !linkKind(r.Kind) {
		views, err := s.Native(s.ctx, s.tx, r)
		if err != nil {
			return nil, err
		}
		for _, v := range views {
			out = append(out, linkRelated{RefView: v, Native: true})
		}
	}
	k := linkKey(r)
	rows, err := s.tx.Query("SELECT target FROM link_edges WHERE source=? UNION ALL SELECT source FROM link_edges WHERE target=?", k, k)
	if err != nil {
		return nil, err
	}
	var refs []EntityRef
	for rows.Next() {
		var data string
		if err = rows.Scan(&data); err != nil {
			rows.Close()
			return nil, err
		}
		var ref EntityRef
		if err = json.Unmarshal([]byte(data), &ref); err != nil {
			rows.Close()
			return nil, err
		}
		refs = append(refs, ref)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for _, ref := range refs {
		if ref.Instance != s.Instance || ref.Kind == "document" && s.KnowledgeInstance == "" {
			continue
		}
		v, err := s.view(ref)
		switch {
		case err == nil:
			out = append(out, linkRelated{RefView: v})
		case errors.Is(err, calendar.ErrForbidden):
			continue
		case missingLink(err) || errors.Is(err, calendar.ErrInstance) && ref.Kind == "document" && s.Local:
			out = append(out, linkRelated{RefView: RefView{Ref: ref, Title: "原件已移除或实例已变化"}, Missing: true})
		case errors.Is(err, calendar.ErrInstance):
			continue
		default:
			return nil, err
		}
	}
	return out, nil
}

type linkProgress struct {
	Mode         string `json:"mode"`
	Current      int64  `json:"current"`
	Total        int64  `json:"total"`
	FocusSeconds int64  `json:"focusSeconds"`
}

func (s linkSession) progress(i linkItem) (linkProgress, error) {
	links, err := s.related(i.Ref)
	if err != nil {
		return linkProgress{}, err
	}
	return s.calculate(i, links)
}
func (s linkSession) calculate(i linkItem, links []linkRelated) (linkProgress, error) {
	p := linkProgress{Mode: i.Mode, Current: i.Current, Total: i.Total}
	if i.Kind == "project" {
		p.Mode = "tasks"
	}
	var refs []EntityRef
	for _, v := range links {
		if v.Missing {
			continue
		}
		refs = append(refs, v.Ref)
		if i.Kind == "project" && v.Ref.Kind == "task" {
			p.Total++
		}
		if p.Mode == "tasks" && v.Ref.Kind == "task" && v.Done || p.Mode == "projects" && v.Ref.Kind == "project" && v.Done {
			p.Current++
		}
		if p.Mode == "savings" && v.Ref.Kind == "saving" {
			if v.Value > 9e15-p.Current || v.Value < -9e15-p.Current {
				return p, calendar.ErrLimit
			}
			p.Current += v.Value
		}
	}
	if i.Kind == "project" && p.Total == 0 {
		p.Mode = "milestones"
	}
	if p.Mode == "milestones" {
		p.Total = int64(len(i.Milestones))
		for _, m := range i.Milestones {
			if m.Done {
				p.Current++
			}
		}
	}
	var err error
	if p.Mode == "habits" {
		p.Current, err = s.HabitProgress(s.ctx, s.tx, refs, i.Start, i.End)
	}
	if i.Kind == "project" {
		p.FocusSeconds, err = s.FocusSeconds(s.ctx, s.tx, refs)
	}
	return p, err
}
