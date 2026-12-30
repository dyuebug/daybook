package backend

import (
	"context"
	"database/sql"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/finance"
	"daybook/backend/internal/tasks"
)

// EntityRef 的身份由类型、工作区、领域实例、原件 ID 和原始日程实例键构成。
// Version 仅用于写前核对，不参与身份比较。
type EntityRef struct {
	Kind              string `json:"kind"`
	Instance          string `json:"instance"`
	KnowledgeInstance string `json:"knowledgeInstance,omitempty"`
	ID                string `json:"id"`
	OccurrenceID      string `json:"occurrenceId,omitempty"`
	Version           int64  `json:"version,omitempty"`
}

type RefView struct {
	Ref      EntityRef `json:"ref"`
	Title    string    `json:"title"`
	Date     string    `json:"date,omitempty"`
	Status   string    `json:"status,omitempty"`
	Value    int64     `json:"value,omitempty"`
	Done     bool      `json:"done"`
	Category string    `json:"category,omitempty"`
	BookID   string    `json:"bookId,omitempty"`
	UserID   string    `json:"userId,omitempty"`
	Route    string    `json:"route,omitempty"`
}

type linkScope struct {
	Local, Finance              bool
	Instance, KnowledgeInstance string
}

func (s linkScope) allowFinance(ctx context.Context, tx *sql.Tx) error {
	if !s.Local || !s.Finance {
		return calendar.ErrForbidden
	}
	ok, err := finance.AllowSearch(ctx, tx)
	if err != nil {
		return err
	}
	if !ok {
		return calendar.ErrForbidden
	}
	return nil
}

func (s linkScope) validate(ctx context.Context, tx *sql.Tx, ref EntityRef) error {
	if s.Instance == "" || ref.Instance != s.Instance {
		return calendar.ErrInstance
	}
	if _, err := calendar.Instance(tx, s.Instance); err != nil {
		return err
	}
	if ref.Version < 0 || (ref.Kind != "event" && ref.OccurrenceID != "") || (ref.Kind != "document" && ref.KnowledgeInstance != "") {
		return calendar.ErrInvalid
	}
	switch ref.Kind {
	case "transaction", "saving", "budget":
		return s.allowFinance(ctx, tx)
	case "document":
		if ref.KnowledgeInstance == "" || ref.KnowledgeInstance != s.KnowledgeInstance {
			return calendar.ErrInstance
		}
		var instance string
		if err := tx.QueryRowContext(ctx, "SELECT instance_id FROM kb_scope WHERE id=1").Scan(&instance); err != nil {
			return err
		}
		if instance != s.KnowledgeInstance {
			return calendar.ErrInstance
		}
	case "task", "habit", "note", "focus", "event":
	default:
		return calendar.ErrInvalid
	}
	return nil
}

// Resolve 总是重查当前原件，读取返回新版本，建立关系时由调用方比较版本。
func (s linkScope) Resolve(ctx context.Context, tx *sql.Tx, ref EntityRef) (RefView, error) {
	if err := s.validate(ctx, tx, ref); err != nil {
		return RefView{}, err
	}
	if ref.ID == "" || len(ref.ID) > 256 || strings.ContainsRune(ref.ID, 0) || ref.Kind != "document" && !calendar.ValidID(ref.ID) {
		return RefView{}, calendar.ErrInvalid
	}
	if ref.Kind == "event" {
		return resolveLinkEvent(ctx, tx, ref)
	}
	views, err := readLinkViews(ctx, tx, ref, "", "")
	if err != nil {
		return RefView{}, err
	}
	if len(views) == 0 {
		return RefView{}, calendar.ErrNotFound
	}
	return views[0], nil
}

const maxLinkCandidates = 50

func (s linkScope) Candidates(ctx context.Context, tx *sql.Tx, kind, query, day string) ([]RefView, error) {
	ref := EntityRef{Kind: kind, Instance: s.Instance}
	if kind == "document" {
		ref.KnowledgeInstance = s.KnowledgeInstance
	}
	if err := s.validate(ctx, tx, ref); err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	if utf8.RuneCountInString(query) > 200 || strings.ContainsRune(query, 0) || day != "" && !validDiscoveryDay(day) {
		return nil, calendar.ErrInvalid
	}
	if kind == "event" {
		return s.linkEvents(ctx, tx, query, day)
	}
	return readLinkViews(ctx, tx, ref, query, day)
}

// 查询固定字段，不投影正文或财务备注。定位时使用原表 ID，避免把文本 ID 转成数字。
type linkSource struct {
	id, title, fields, from, order string
}

var linkSources = map[string]linkSource{
	"task": {"r.id", "r.title", `m.version,coalesce(nullif(m.due_date,''),m.start_date,''),m.status,0,'',''`,
		`task_meta m JOIN records r ON r.id=m.record_id JOIN task_lists l ON l.id=m.list_id WHERE r.kind='task' AND m.deleted_at IS NULL AND m.archived_at IS NULL AND l.archived_at IS NULL`, "r.updated DESC,r.id DESC"},
	"habit":       {"r.id", "r.title", `h.version,r.date,'',0,'',''`, `records r JOIN habit_meta h ON h.record_id=r.id WHERE r.kind='habit' AND h.archived_at IS NULL`, "h.sort_order,r.id"},
	"note":        {"r.id", "r.title", `n.version,r.date,'',0,'',''`, `records r JOIN note_meta n ON n.record_id=r.id WHERE r.kind='note'`, "r.updated DESC,r.id DESC"},
	"document":    {"v.id", "v.title", `n.revision,v.edited_at,'',0,v.book_id,k.user_id`, `kb_visible_edits v JOIN kb_nodes n ON n.id=v.id JOIN kb_documents d ON d.node_id=v.id JOIN kb_scope k ON k.id=1 WHERE v.kind='document'`, "v.edited_at DESC,v.id"},
	"transaction": {"id", `coalesce(nullif(json_extract(info,'$.title'),''),'')`, `version,day,kind,amount,'',''`, `finance_transactions WHERE book=1 AND deleted=0`, "day DESC,clock DESC,id DESC"},
	"budget":      {"id", `coalesce(json_extract(info,'$.name'),'')`, `coalesce(updated,0),coalesce(json_extract(info,'$.from'),''),'',amount,'',''`, `finance_budgets WHERE book=1`, "updated DESC,id DESC"},
	"saving":      {"g.id", "g.name", `g.version,g.due,g.status,coalesce((SELECT sum(delta) FROM finance_savings WHERE goal=g.id AND day<=?),0),'',''`, `finance_goals g WHERE g.status!='archived'`, "g.due,g.id"},
	"focus":       {"id", "title", `0,ended_at,mode,elapsed,'',''`, `focus_sessions WHERE ` + linkFocusVisible, "ended_at DESC,id DESC"},
}

const linkFocusVisible = `state='finished' AND deleted_at IS NULL AND mode IN ('pomodoro','countup')`

func readLinkViews(ctx context.Context, tx *sql.Tx, ref EntityRef, q, day string) ([]RefView, error) {
	src, ok := linkSources[ref.Kind]
	if !ok {
		return nil, calendar.ErrInvalid
	}
	query := "SELECT " + src.id + "," + src.title + "," + src.fields + " FROM " + src.from
	var args []any
	loc := time.Local
	switch ref.Kind {
	case "saving":
		today, err := finance.LinkDay(tx)
		if err != nil {
			return nil, err
		}
		args = append(args, today)
	case "focus":
		var err error
		loc, err = tasks.Location(tx)
		if err != nil {
			return nil, err
		}
	}
	if ref.ID != "" {
		query += " AND " + src.id + "=?"
		args = append(args, ref.ID)
	} else {
		if q != "" {
			query += " AND instr(lower(" + src.title + "),lower(?))>0"
			args = append(args, q)
		}
		if day != "" && ref.Kind == "transaction" {
			query += " AND day=?"
			args = append(args, day)
		}
		query += " ORDER BY " + src.order + " LIMIT ?"
		args = append(args, maxLinkCandidates)
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RefView{}
	for rows.Next() {
		v := RefView{Ref: ref}
		if err = rows.Scan(&v.Ref.ID, &v.Title, &v.Ref.Version, &v.Date, &v.Status, &v.Value, &v.BookID, &v.UserID); err != nil {
			return nil, err
		}
		switch ref.Kind {
		case "task":
			v.Done = v.Status == "done"
			v.Route = "#task"
		case "habit":
			v.Route = "#habit/" + v.Ref.ID
		case "note":
			if v.Title == "" {
				v.Title = "未命名备忘录"
			}
			v.Route = "#note"
		case "document", "focus":
			stamp, err := strconv.ParseInt(v.Date, 10, 64)
			if err != nil {
				return nil, err
			}
			if ref.Kind == "document" {
				v.Date = time.UnixMilli(stamp).Format(time.DateOnly)
				v.Route = "#knowledge/" + url.PathEscape(v.BookID) + "/" + url.PathEscape(v.Ref.ID)
			} else {
				if v.Title == "" {
					v.Title = "专注"
				}
				v.Date = time.Unix(stamp, 0).In(loc).Format(time.DateOnly)
				v.Route = "#focus"
			}
		case "transaction":
			if v.Title == "" {
				v.Title = financeKinds[v.Status]
			}
			if v.Title == "" {
				v.Title = "账单"
			}
			v.Route = "#ledger/transactions/" + v.Date
		case "budget":
			if v.Title == "" {
				v.Title = "预算"
			}
			v.Route = "#ledger/budgets"
		case "saving":
			v.Route = "#ledger/savings"
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func linkEventView(ref EntityRef, title, day string) RefView {
	return RefView{Ref: ref, Title: title, Date: day, Route: "#calendar/day/" + day + "/event/" + ref.Instance + "/" + ref.ID + "/" + ref.OccurrenceID}
}

func resolveLinkEvent(ctx context.Context, tx *sql.Tx, ref EntityRef) (RefView, error) {
	if ref.OccurrenceID == "" {
		return RefView{}, calendar.ErrInvalid
	}
	e, err := calendar.Detail(tx, ref.ID)
	if err != nil {
		return RefView{}, err
	}
	if ref.OccurrenceID == "single" && e.Rule.Frequency != "none" {
		return RefView{}, calendar.ErrNotFound
	}
	f, _, err := calendar.Selected(ctx, tx, e, ref.OccurrenceID)
	if err != nil {
		return RefView{}, err
	}
	day := f.StartDate
	if !f.AllDay {
		prefs, err := calendar.GetPreferences(tx)
		if err != nil {
			return RefView{}, err
		}
		loc, err := calendar.Zone(prefs.Timezone)
		if err != nil {
			return RefView{}, err
		}
		day = time.Unix(*f.StartAt, 0).In(loc).Format(time.DateOnly)
	}
	ref.Version = e.Version
	return linkEventView(ref, f.Title, day), nil
}

func (s linkScope) linkEvents(ctx context.Context, tx *sql.Tx, q, day string) ([]RefView, error) {
	prefs, err := calendar.GetPreferences(tx)
	if err != nil {
		return nil, err
	}
	start, end, err := discoverDates(discoverInput{From: day, To: day}, prefs.Timezone)
	if err != nil {
		return nil, err
	}
	visible, err := calendar.List(tx, false, false)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, c := range visible {
		ids = append(ids, c.ID)
	}
	out := []RefView{}
	seen := map[string]bool{}
	q = strings.ToLower(q)
	for start.Before(end) {
		until := start.AddDate(0, 0, 42)
		if until.After(end) {
			until = end
		}
		w, err := calendar.NewWindow(start.Format(time.DateOnly), until.Format(time.DateOnly), prefs.Timezone)
		if err != nil {
			return nil, err
		}
		project, err := readNativeCalendar(ctx, tx, calendarFilter{window: w, ids: ids, local: s.Local})
		if err != nil {
			return nil, err
		}
		items, err := project(ctx, 10000)
		if err != nil {
			return nil, err
		}
		slices.SortFunc(items, compareCalendarItems)
		for _, i := range items {
			if seen[i.Key] || !i.Capabilities.View || !strings.Contains(strings.ToLower(i.Title), q) {
				continue
			}
			seen[i.Key] = true
			ref := EntityRef{Kind: "event", Instance: s.Instance, ID: i.SourceID, OccurrenceID: i.OccurrenceID, Version: i.Version}
			out = append(out, linkEventView(ref, i.Title, i.day))
			if len(out) == maxLinkCandidates {
				return out, nil
			}
		}
		start = until
	}
	return out, nil
}
