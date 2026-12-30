package backend

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/tasks"
)

type linkMilestone struct {
	Title string `json:"title"`
	Date  string `json:"date"`
	Done  bool   `json:"done"`
}
type linkOptions struct {
	Previous   string          `json:"previous,omitempty"`
	Color      string          `json:"color"`
	Icon       string          `json:"icon"`
	Owner      string          `json:"owner"`
	Period     string          `json:"period"`
	Mode       string          `json:"mode"`
	Total      int64           `json:"total"`
	Current    int64           `json:"current"`
	Milestones []linkMilestone `json:"milestones"`
}
type linkFields struct {
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Status      string `json:"status"`
	Start       string `json:"start"`
	End         string `json:"end"`
	linkOptions
}
type linkItem struct {
	Ref  EntityRef `json:"ref"`
	Date string    `json:"date"`
	linkFields
}
type linkChange struct {
	Instance  string     `json:"instance"`
	RequestID string     `json:"requestId"`
	Action    string     `json:"action"`
	Item      linkFields `json:"item"`
	Ref       EntityRef  `json:"ref"`
	Target    EntityRef  `json:"target"`
	Memo      string     `json:"memo"`
	Finance   bool       `json:"finance"`
	Knowledge bool       `json:"knowledge"`
}
type linkSession struct {
	linkScope
	ctx  context.Context
	tx   *sql.Tx
	zone *time.Location
	now  int64
}

var linkColor = regexp.MustCompile("^#[0-9a-fA-F]{6}$")
var linkRequest = regexp.MustCompile("^[a-zA-Z0-9_.:-]{1,150}$")
var errTagTaken = errors.New("标签名已使用")

func linkKind(k string) bool { return k == "project" || k == "goal" || k == "tag" || k == "inbox" }
func linkOne(s, options string) bool {
	return s != "" && !strings.Contains(s, " ") && strings.Contains(" "+options+" ", " "+s+" ")
}
func linkDay(s string) bool {
	if s == "" {
		return true
	}
	_, err := time.Parse(time.DateOnly, s)
	return err == nil && s >= "0001-01-01"
}
func linkKey(ref EntityRef) string { ref.Version = 0; b, _ := json.Marshal(ref); return string(b) }
func linkText(s string, n int) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= n && !strings.ContainsRune(s, 0)
}

func (f *linkFields) validate(wechat bool) error {
	f.Previous = ""
	f.Title = strings.TrimSpace(f.Title)
	if !linkKind(f.Kind) || !linkText(f.Title, 200) || utf8.RuneCountInString(f.Description) > 20000 || utf8.RuneCountInString(f.Owner) > 300 || utf8.RuneCountInString(f.Icon) > 12 || f.Color != "" && !linkColor.MatchString(f.Color) {
		return calendar.ErrInvalid
	}
	if f.Status == "" {
		f.Status = "active"
	}
	if !linkOne(f.Status, "active paused planned done") || !linkDay(f.Start) || !linkDay(f.End) || f.End != "" && f.Start > f.End {
		return calendar.ErrInvalid
	}
	if len(f.Milestones) > 100 {
		return calendar.ErrInvalid
	}
	for _, m := range f.Milestones {
		if !linkText(m.Title, 200) || !linkDay(m.Date) {
			return calendar.ErrInvalid
		}
	}
	if f.Kind != "goal" && (f.Mode != "" || f.Current != 0 || f.Total != 0 || f.Period != "") {
		return calendar.ErrInvalid
	}
	switch f.Kind {
	case "project", "tag":
		if f.Category != "" {
			return calendar.ErrInvalid
		}
	case "inbox":
		if f.Category == "" {
			f.Category = "quick"
		}
		if !linkOne(f.Category, "idea quick material notes") && !(wechat && f.Category == "wechat") {
			return calendar.ErrInvalid
		}
	case "goal":
		if f.Start == "" || f.End == "" || !linkOne(f.Period, "year quarter month custom") {
			return calendar.ErrInvalid
		}
		if f.Mode == "habits" {
			start, _ := time.Parse(time.DateOnly, f.Start)
			if !tasks.ValidDate(f.Start) || !tasks.ValidDate(f.End) || f.End >= start.AddDate(10, 0, 0).Format(time.DateOnly) {
				return calendar.ErrInvalid
			}
		}
		if f.Period != "custom" {
			d, _ := time.Parse(time.DateOnly, f.Start)
			months := map[string]int{"year": 12, "quarter": 3, "month": 1}[f.Period]
			if d.Day() != 1 || (int(d.Month())-1)%months != 0 || d.AddDate(0, months, -1).Format(time.DateOnly) != f.End {
				return calendar.ErrInvalid
			}
		}
		if f.Total < 0 || f.Total > 9e14 || f.Current < 0 || f.Current > 9e14 || f.Mode != "manual" && f.Current != 0 {
			return calendar.ErrInvalid
		}
		switch f.Category {
		case "quantity":
			if !linkOne(f.Mode, "manual tasks habits projects") || f.Total == 0 {
				return calendar.ErrInvalid
			}
		case "money":
			if !linkOne(f.Mode, "manual savings") || f.Total == 0 {
				return calendar.ErrInvalid
			}
		case "milestone":
			if f.Mode != "milestones" || len(f.Milestones) == 0 {
				return calendar.ErrInvalid
			}
			f.Total = int64(len(f.Milestones))
		default:
			return calendar.ErrInvalid
		}
	}
	return nil
}

const linkColumns = "id,instance,kind,title,description,category,status,start,end,version,created,options"

func (s linkSession) scan(row interface{ Scan(...any) error }) (linkItem, error) {
	var i linkItem
	var created int64
	var data string
	err := row.Scan(&i.Ref.ID, &i.Ref.Instance, &i.Kind, &i.Title, &i.Description, &i.Category, &i.Status, &i.Start, &i.End, &i.Ref.Version, &created, &data)
	if err != nil {
		return i, err
	}
	i.Ref.Kind = i.Kind
	i.Date = time.Unix(created, 0).In(s.zone).Format(time.DateOnly)
	err = json.Unmarshal([]byte(data), &i.linkOptions)
	return i, err
}
func (s linkSession) allowed(category string) error {
	if category == "wechat" && !s.Local {
		return calendar.ErrForbidden
	}
	if category == "money" {
		return s.allowFinance(s.ctx, s.tx)
	}
	return nil
}
func (s linkSession) item(r EntityRef) (linkItem, error) {
	if r.Instance != s.Instance {
		return linkItem{}, calendar.ErrInstance
	}
	if !linkKind(r.Kind) || r.ID == "" || r.KnowledgeInstance != "" || r.OccurrenceID != "" {
		return linkItem{}, calendar.ErrInvalid
	}
	i, err := s.scan(s.tx.QueryRow("SELECT "+linkColumns+" FROM link_items WHERE id=? AND kind=? AND instance=?", r.ID, r.Kind, r.Instance))
	if err != nil {
		return linkItem{}, err
	}
	if err = s.allowed(i.Category); err != nil {
		return linkItem{}, err
	}
	return i, nil
}
func (s linkSession) checkName(f linkFields, id string) error {
	if f.Kind != "tag" {
		return nil
	}
	var exists bool
	if err := s.tx.QueryRow("SELECT EXISTS(SELECT 1 FROM link_items WHERE instance=? AND kind='tag' AND lower(title)=lower(?) AND id<>?)", s.Instance, f.Title, id).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return errTagTaken
	}
	return nil
}
func (s linkSession) create(f linkFields, wechat bool) (EntityRef, error) {
	if err := f.validate(wechat); err != nil {
		return EntityRef{}, err
	}
	if err := s.allowed(f.Category); err != nil {
		return EntityRef{}, err
	}
	if err := s.checkName(f, ""); err != nil {
		return EntityRef{}, err
	}
	ref := EntityRef{Kind: f.Kind, Instance: s.Instance, ID: rand.Text(), Version: 1}
	opts, _ := json.Marshal(f.linkOptions)
	_, err := s.tx.Exec("INSERT INTO link_items("+linkColumns+",updated) VALUES(?,?,?,?,?,?,?,?,?,1,?,?,?)", ref.ID, s.Instance, f.Kind, f.Title, f.Description, f.Category, f.Status, f.Start, f.End, s.now, string(opts), s.now)
	if err != nil {
		return EntityRef{}, err
	}
	return ref, s.log(ref, "create", f.Current, f.Total, "")
}
func (s linkSession) log(ref EntityRef, action string, current, total int64, memo string) error {
	_, err := s.tx.Exec("INSERT INTO link_history VALUES(?,?,?,?,?,?,?)", ref.ID, ref.Version, action, s.now, current, total, memo)
	return err
}
func (s linkSession) save(i linkItem, action, memo string) (EntityRef, error) {
	if err := s.checkName(i.linkFields, i.Ref.ID); err != nil {
		return EntityRef{}, err
	}
	opts, _ := json.Marshal(i.linkOptions)
	result, err := s.tx.Exec(`UPDATE link_items SET title=?,description=?,category=?,status=?,start=?,end=?,options=?,updated=?,version=version+1 WHERE id=? AND instance=? AND version=?`, i.Title, i.Description, i.Category, i.Status, i.Start, i.End, string(opts), s.now, i.Ref.ID, s.Instance, i.Ref.Version)
	if err != nil {
		return EntityRef{}, err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return EntityRef{}, calendar.ErrVersion
	}
	i.Ref.Version++
	current, total := i.Current, i.Total
	if action == "review" || i.Kind == "goal" && action == "archive" {
		p, err := s.progress(i)
		if err != nil {
			return EntityRef{}, err
		}
		current, total = p.Current, p.Total
	}
	return i.Ref, s.log(i.Ref, action, current, total, memo)
}

func newLinkSession(ctx context.Context, tx *sql.Tx, scope linkScope) (linkSession, error) {
	var instance string
	if err := tx.QueryRow("SELECT value FROM prefs WHERE key='tasks.instance'").Scan(&instance); err != nil {
		return linkSession{}, err
	}
	if scope.Instance != "" && scope.Instance != instance {
		return linkSession{}, calendar.ErrInstance
	}
	scope.Instance = instance
	zone, err := tasks.Location(tx)
	return linkSession{scope, ctx, tx, zone, time.Now().Unix()}, err
}

// 回执只记录身份与内容摘要，绝不在重放时返回旧正文。
func (s linkSession) write(c linkChange, wechat bool) (EntityRef, error) {
	if c.Instance != s.Instance {
		return EntityRef{}, calendar.ErrInstance
	}
	if !linkRequest.MatchString(c.RequestID) || utf8.RuneCountInString(c.Memo) > 2000 {
		return EntityRef{}, calendar.ErrInvalid
	}
	raw, _ := json.Marshal(c)
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	namespace := "shared:"
	if s.Local {
		namespace = "local:"
	}
	if wechat {
		namespace = "wechat:"
	}
	key := namespace + c.RequestID
	var fp, data string
	err := s.tx.QueryRow("SELECT fingerprint,result FROM link_receipts WHERE instance=? AND request=?", s.Instance, key).Scan(&fp, &data)
	var ref EntityRef
	if err == nil {
		if fp != hash {
			return ref, calendar.ErrRequest
		}
		err = json.Unmarshal([]byte(data), &ref)
		return ref, err
	}
	if err != sql.ErrNoRows {
		return ref, err
	}
	if c.Action == "create" {
		ref, err = s.create(c.Item, wechat)
	} else {
		ref, err = s.mutate(c)
	}
	if err != nil {
		return EntityRef{}, err
	}
	b, _ := json.Marshal(ref)
	_, err = s.tx.Exec("INSERT INTO link_receipts VALUES(?,?,?,?)", s.Instance, key, hash, string(b))
	return ref, err
}

func createWechatInbox(tx *sql.Tx, title, description, requestID string) (string, error) {
	s, err := newLinkSession(context.Background(), tx, linkScope{Local: true})
	if err != nil {
		return "", err
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(requestID)))
	if requestID == "" {
		return "", calendar.ErrInvalid
	}
	r, err := s.write(linkChange{Instance: s.Instance, RequestID: key, Action: "create", Item: linkFields{Kind: "inbox", Category: "wechat", Title: title, Description: description}}, true)
	return r.ID, err
}
