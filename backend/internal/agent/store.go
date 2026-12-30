package agent

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type snapshot struct {
	Plan     Plan
	Bindings []string
}

func encode(p Plan) (string, error) {
	s := snapshot{Plan: p}
	for _, step := range p.Steps {
		s.Bindings = append(s.Bindings, step.Binding)
	}
	raw, err := json.Marshal(s)
	return string(raw), err
}

type row interface{ Scan(...any) error }

func (e Engine) scan(r row) (Plan, error) {
	var s snapshot
	var data, id, conversation string
	var version int
	if err := r.Scan(&id, &conversation, &version, &data); err != nil {
		return Plan{}, err
	}
	p := &s.Plan
	if json.Unmarshal([]byte(data), &s) != nil || p.ID != id || p.ConversationID != conversation || p.Version != version ||
		p.Channel != e.Channel || p.Subject != e.Subject || p.Instance != e.Instance || len(p.Steps) != len(s.Bindings) {
		return Plan{}, ErrConflict
	}
	for i, b := range s.Bindings {
		p.Steps[i].Binding = b
	}
	if !e.now().Before(p.ExpiresAt) {
		switch p.State {
		case "waiting_input", "waiting_confirmation", "processing", "received":
			p.State = "expired"
			p.Reply = "已过期，请重新发起"
		case "executing":
			p.State = "unknown"
			p.Reply = ErrUnknown.Error()
		}
	}
	return *p, nil
}
func (e Engine) scope() string { return e.Channel + "/" + e.Subject + "/" + e.Instance }

type reader interface{ QueryRow(string, ...any) *sql.Row }

func (e Engine) authorized(db reader) error {
	if !e.identityAllowed() || e.Instance == "" {
		return ErrForbidden
	}
	var current string
	if err := db.QueryRow("SELECT value FROM prefs WHERE key='tasks.instance'").Scan(&current); err != nil {
		return err
	}
	if current != e.Instance {
		return ErrConflict
	}
	return nil
}

const loadPlan = "SELECT id,conversation,version,payload FROM assistant_plans WHERE scope=? AND "

func (e Engine) replay(db reader, request, fingerprint string) (Plan, error) {
	var id, fp string
	if err := db.QueryRow("SELECT plan,fingerprint FROM assistant_actions WHERE scope=? AND request=?", e.scope(), request).Scan(&id, &fp); err != nil {
		return Plan{}, err
	}
	if fingerprint != "" && fp != fingerprint {
		return Plan{}, ErrConflict
	}
	return e.scan(db.QueryRow(loadPlan+"id=?", e.scope(), id))
}
func (e Engine) Lookup(request string) (Plan, error) {
	if err := e.authorized(e.DB); err != nil {
		return Plan{}, err
	}
	return e.replay(e.DB, request, "")
}

type History struct {
	Instance      string         `json:"instance"`
	Tools         []Tool         `json:"tools"`
	Conversations []Conversation `json:"conversations"`
	Plans         []Plan         `json:"plans"`
}

func (e Engine) History() (History, error) {
	h := History{e.Instance, registry, []Conversation{}, []Plan{}}
	if err := e.authorized(e.DB); err != nil {
		return h, err
	}
	rows, err := e.DB.Query(loadPlan+"1 ORDER BY rowid DESC LIMIT 100", e.scope())
	if err != nil {
		return h, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		p, err := e.scan(rows)
		if err != nil {
			return h, err
		}
		h.Plans = append(h.Plans, p)
		if !seen[p.ConversationID] {
			seen[p.ConversationID] = true
			h.Conversations = append(h.Conversations, Conversation{p.ConversationID, "会话 " + p.CreatedAt.Local().Format("01-02 15:04") + " · " + p.ConversationID[:min(len(p.ConversationID), 4)]})
		}
	}
	return h, rows.Err()
}

// 单事务占用请求号与计划版本。随后释放连接，模型等待和业务调用均在事务外。
func (e Engine) begin(m *Message) (Plan, bool, error) {
	tx, err := e.DB.Begin()
	if err != nil {
		return Plan{}, false, err
	}
	defer tx.Rollback()
	if err = e.authorized(tx); err != nil {
		return Plan{}, false, err
	}
	raw, _ := json.Marshal(m)
	if e.Channel == "wechat" {
		extra, _ := json.Marshal(e.Wechat.Selected)
		raw = append(raw, extra...)
	}
	fp := fmt.Sprintf("%x", sha256.Sum256(raw))
	if prev, err := e.replay(tx, m.RequestID, fp); err != sql.ErrNoRows {
		return prev, false, err
	}
	var p Plan
	if m.Action == "send" {
		if m.PlanID != "" || m.Version != 0 {
			return p, false, ErrInput
		}
		if m.ConversationID == "" {
			m.ConversationID = rand.Text()
		} else {
			last, err := e.scan(tx.QueryRow(loadPlan+"conversation=? ORDER BY rowid DESC LIMIT 1", e.scope(), m.ConversationID))
			if err != nil {
				return p, false, ErrConflict
			}
			if last.State == "waiting_input" && !control(m.Text) {
				if m.Text, err = localFollowUp(last.Text, m.Text); err != nil {
					return p, false, err
				}
			}
		}
		p = Plan{ID: rand.Text(), ConversationID: m.ConversationID, Instance: e.Instance, Subject: e.Subject, Channel: e.Channel, State: "received"}
	} else {
		p, err = e.scan(tx.QueryRow(loadPlan+"id=?", e.scope(), m.PlanID))
		if err != nil || p.Version != m.Version || p.ConversationID != m.ConversationID {
			return Plan{}, false, ErrConflict
		}
		if p.State == "expired" {
			return p, false, nil
		}
		if p.State != "waiting_confirmation" && p.State != "waiting_input" || m.Action == "confirm" && p.State != "waiting_confirmation" {
			return Plan{}, false, ErrConflict
		}
	}
	p.Version++
	p.RequestID = m.RequestID
	switch m.Action {
	case "edit", "send":
		p.Choices = nil
		p.Text = m.Text
		p.ModelID = m.ModelID
		p.Steps = []PlanStep{}
		p.Receipts = []Receipt{}
		p.CreatedAt = e.now().UTC()
		p.ExpiresAt = p.CreatedAt.Add(15 * time.Minute)
		if e.Channel == "wechat" {
			p.ExpiresAt = p.CreatedAt.Add(e.Wechat.TTL)
		}
		p.State = "processing"
		p.Reply = "正在生成候选"
	case "cancel":
		p.State = "cancelled"
		p.Reply = "已取消，没有执行"
	case "confirm":
		p.State = "executing"
		p.Reply = "正在执行，请勿重复提交"
	default:
		return Plan{}, false, ErrInput
	}
	data, err := encode(p)
	if err != nil {
		return Plan{}, false, err
	}
	if p.Version == 1 {
		_, err = tx.Exec("INSERT INTO assistant_plans VALUES(?,?,?,?,?)", p.ID, e.scope(), p.ConversationID, p.Version, data)
	} else {
		err = e.update(tx, p, p.Version-1, data)
	}
	if err != nil {
		return Plan{}, false, err
	}
	if _, err = tx.Exec("INSERT INTO assistant_actions VALUES(?,?,?,?,?,?,?,?)", e.scope(), m.RequestID, fp, p.ID, p.Version, m.Action, p.State, e.now().Unix()); err != nil {
		return Plan{}, false, err
	}
	return p, true, tx.Commit()
}
func (e Engine) update(tx *sql.Tx, p Plan, old int, data string) error {
	res, err := tx.Exec("UPDATE assistant_plans SET payload=?,version=? WHERE scope=? AND id=? AND version=?", data, p.Version, e.scope(), p.ID, old)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	return nil
}
func (e Engine) save(p Plan) error {
	tx, err := e.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = e.authorized(tx); err != nil {
		return err
	}
	data, err := encode(p)
	if err != nil {
		return err
	}
	if err = e.update(tx, p, p.Version, data); err != nil {
		return err
	}
	res, err := tx.Exec("UPDATE assistant_actions SET state=? WHERE scope=? AND request=? AND version=?", p.State, e.scope(), p.RequestID, p.Version)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrConflict
	}
	return tx.Commit()
}

// 隐私变化后不再返回旧账单原文，复合计划一并遮蔽。
func (p *Plan) Protect(sensitive bool) {
	for _, step := range p.Steps {
		sensitive = sensitive || strings.HasPrefix(step.Tool, "finance.")
	}
	if sensitive {
		p.Text = "财务隐私保护"
		p.Reply = "请先核对账本状态和隐私设置"
		p.Steps = []PlanStep{}
		p.Receipts = []Receipt{}
	}
}
