package calendar

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
)

// ExchangeGroup 按 UID 整组导入。Changes 的键是母项原时区的原始日期，nil 为取消。
type ExchangeGroup struct {
	UID     string
	Master  EventFields
	Changes map[string]*EventFields
	Problem string
}

type ImportCommand struct {
	Instance   string   `json:"instance"`
	CalendarID string   `json:"calendarId"`
	Version    int64    `json:"version"`
	Content    string   `json:"content"`
	Digest     string   `json:"digest"`
	RequestID  string   `json:"requestId"`
	Selected   []string `json:"selected"`
}
type ImportRow struct {
	UID    string   `json:"uid"`
	Title  string   `json:"title"`
	Date   string   `json:"date"`
	Timing Timing   `json:"timing"`
	Keys   []string `json:"keys"`
	Status string   `json:"status"`
	Reason string   `json:"reason,omitempty"`
}
type ImportResult struct {
	Digest   string      `json:"digest"`
	Rows     []ImportRow `json:"rows,omitempty"`
	Imported int         `json:"imported,omitempty"`
	Replayed bool        `json:"replayed,omitempty"`
}

func digestOf(value any) string {
	data, _ := json.Marshal(value)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (g *ExchangeGroup) validate(ctx context.Context, tx *sql.Tx, calendarID string, budget *int) error {
	if !textOK(g.UID, 512) || g.UID == "" {
		return invalid("UID 无效")
	}
	g.Master.CalendarID = calendarID
	if err := g.Master.Validate(tx); err != nil {
		return err
	}
	if len(g.Changes) == 0 {
		return nil
	}
	if g.Master.Rule.Frequency == "none" {
		return invalid("单次日程不允许例外")
	}
	keys := make([]remap, 0, len(g.Changes))
	for k, v := range g.Changes {
		if _, err := civilDay(k, false); err != nil {
			return ErrInvalid
		}
		keys = append(keys, remap{key: k})
		if v == nil {
			continue
		}
		v.CalendarID = calendarID
		if err := v.Validate(tx); err != nil {
			return err
		}
		if v.Rule.Frequency != "none" {
			return invalid("例外不能包含重复规则")
		}
	}
	slices.SortFunc(keys, func(a, b remap) int { return strings.Compare(a.key, b.key) })
	i := 0
	err := g.Master.walkKeys(ctx, keys, false, func(t Timing, _ int) bool {
		*budget--
		if *budget < 0 || t.StartDate > keys[i].key {
			return false
		}
		if t.StartDate == keys[i].key {
			i++
		}
		return i < len(keys)
	})
	if err != nil {
		return err
	}
	if *budget < 0 {
		return ErrLimit
	}
	if i != len(keys) {
		return invalid("无法匹配原实例 " + keys[i].key)
	}
	return nil
}

func readGroup(tx *sql.Tx, id string) (ExchangeGroup, error) {
	e, err := Detail(tx, id)
	if err != nil {
		return ExchangeGroup{}, err
	}
	g := ExchangeGroup{UID: e.UID, Master: e.EventFields, Changes: map[string]*EventFields{}}
	rows, err := tx.Query("SELECT original_key,action,override_fields,actual_start_at,actual_end_at FROM calendar_event_exceptions WHERE event_id=? LIMIT 1001", id)
	if err != nil {
		return g, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, op, raw string
		var f EventFields
		if err = rows.Scan(&k, &op, &raw, &f.StartAt, &f.EndAt); err != nil {
			return g, err
		}
		if len(g.Changes) >= 1000 {
			return g, ErrLimit
		}
		if op == "cancel" {
			g.Changes[k] = nil
			continue
		}
		if err = json.Unmarshal([]byte(raw), &f); err != nil {
			return g, err
		}
		g.Changes[k] = &f
	}
	return g, rows.Err()
}

func inspectGroup(ctx context.Context, tx *sql.Tx, id string, g *ExchangeGroup, budget *int) (ImportRow, error) {
	row := ImportRow{UID: g.UID, Title: g.Master.Title, Date: g.Master.StartDate, Status: "unsupported", Reason: g.Problem}
	if g.Problem != "" {
		return row, nil
	}
	if err := g.validate(ctx, tx, id, budget); err != nil {
		if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrLimit) {
			return row, err
		}
		row.Reason = err.Error()
		return row, nil
	}
	for key := range g.Changes {
		row.Keys = append(row.Keys, key)
	}
	row.Timing = g.Master.Timing
	slices.Sort(row.Keys)
	var existing string
	err := tx.QueryRow("SELECT id FROM calendar_events WHERE uid=?", g.UID).Scan(&existing)
	if err == sql.ErrNoRows {
		row.Status = "new"
		return row, nil
	}
	if err != nil {
		return row, err
	}
	old, err := readGroup(tx, existing)
	if err != nil && !errors.Is(err, ErrNotFound) && !errors.Is(err, ErrLimit) {
		return row, err
	}
	row.Status = "conflict"
	if err == nil && reflect.DeepEqual(old, *g) {
		row.Status = "duplicate"
	}
	return row, nil
}

func (g ExchangeGroup) insert(ctx context.Context, tx *sql.Tx, now int64) error {
	create := saveEvent{ctx: ctx, EventFields: g.Master}
	id, err := create.apply(tx, "events/create", now)
	if err != nil {
		return err
	}
	if err = updated(tx.Exec("UPDATE calendar_events SET uid=? WHERE id=? AND version=1", g.UID, id)); err != nil {
		return err
	}
	e := Event{ID: id, Version: 1, EventFields: g.Master}
	for key, f := range g.Changes {
		if err = e.changeOne(tx, key, f, now); err != nil {
			return err
		}
		e.Version++
	}
	return nil
}

// Import 先验证文件绑定与请求重放，再在同一快照里检查所选 UID，全部通过才写入。
func Import(ctx context.Context, db *sql.DB, local, confirm bool, c ImportCommand, groups []ExchangeGroup) (ImportResult, error) {
	var out ImportResult
	if !local {
		return out, ErrForbidden
	}
	if c.Instance == "" || !ValidID(c.CalendarID) || c.Version <= 0 || len(groups) == 0 || len(groups) > 500 {
		return out, ErrInvalid
	}
	out.Digest = digestOf([]any{c.Instance, c.CalendarID, c.Version, c.Content})
	selected := map[string]bool{}
	if confirm {
		if c.Digest != out.Digest || !requestKey.MatchString(c.RequestID) || len(c.Selected) == 0 || len(c.Selected) > len(groups) {
			return out, ErrInvalid
		}
		for _, uid := range c.Selected {
			if selected[uid] {
				return out, ErrInvalid
			}
			selected[uid] = true
		}
	} else if c.Digest != "" || c.RequestID != "" || c.Selected != nil {
		return out, ErrInvalid
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: !confirm})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if _, err = Instance(tx, c.Instance); err != nil {
		return out, err
	}
	const op = "ics/confirm"
	fingerprint := digestOf([]any{op, out.Digest, c.Selected})
	if confirm {
		var prev, receipt string
		err = tx.QueryRow("SELECT fingerprint,receipt FROM calendar_requests WHERE instance=? AND request_id=?", c.Instance, c.RequestID).Scan(&prev, &receipt)
		if err == nil {
			if prev != fingerprint {
				return out, ErrRequest
			}
			if err = json.Unmarshal([]byte(receipt), &out); err != nil {
				return out, err
			}
			out.Replayed = true
			return out, nil
		}
		if err != sql.ErrNoRows {
			return out, err
		}
	}
	var version int64
	err = tx.QueryRow("SELECT version FROM calendars WHERE id=? AND archived_at IS NULL", c.CalendarID).Scan(&version)
	if err == sql.ErrNoRows {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	if version != c.Version {
		return out, ErrVersion
	}
	budget := 65536
	for i := range groups {
		g := &groups[i]
		if confirm && !selected[g.UID] {
			continue
		}
		row, err := inspectGroup(ctx, tx, c.CalendarID, g, &budget)
		if err != nil {
			return out, err
		}
		if confirm {
			if row.Status == "unsupported" {
				return out, ErrInvalid
			}
			if row.Status != "new" {
				return out, ErrVersion
			}
			delete(selected, g.UID)
		} else {
			out.Rows = append(out.Rows, row)
		}
	}
	if !confirm {
		return out, nil
	}
	if len(selected) != 0 {
		return out, ErrInvalid
	}
	now := time.Now().Unix()
	for _, g := range groups {
		if !slices.Contains(c.Selected, g.UID) {
			continue
		}
		if err = g.insert(ctx, tx, now); err != nil {
			return ImportResult{}, err
		}
		out.Imported++
	}
	receipt, err := json.Marshal(out)
	if err != nil {
		return ImportResult{}, err
	}
	_, err = tx.Exec("INSERT INTO calendar_requests(instance,request_id,operation,fingerprint,result_id,result_version,receipt,created_at) VALUES(?,?,?,?,?,?,?,?)", c.Instance, c.RequestID, op, fingerprint, c.CalendarID, c.Version, string(receipt), now)
	if err != nil {
		return ImportResult{}, err
	}
	return out, tx.Commit()
}

// Export 在同一个只读快照中按组输出，避免把未选中的日历内容带入文件。
func Export(ctx context.Context, db *sql.DB, local bool, instance string, ids []string, emit func(ExchangeGroup) error) error {
	if !local {
		return ErrForbidden
	}
	if instance == "" || len(ids) == 0 || len(ids) > 100 {
		return ErrInvalid
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = Instance(tx, instance); err != nil {
		return err
	}
	var events []string
	for i, id := range ids {
		if slices.Contains(ids[:i], id) {
			return ErrInvalid
		}
		if err := activeCalendar(tx, id); err != nil {
			return err
		}
		rows, err := tx.Query("SELECT id FROM calendar_events WHERE calendar_id=? AND deleted_at IS NULL ORDER BY id LIMIT 501", id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var eid string
			if err = rows.Scan(&eid); err != nil {
				rows.Close()
				return err
			}
			events = append(events, eid)
			if len(events) > 500 {
				rows.Close()
				return ErrLimit
			}
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
	}
	// 反向检查仅选改期目标日历的情况；不允许漏掉母项并导出孤立实例。
	selection, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	var incomplete bool
	err = tx.QueryRow(`WITH chosen(id) AS (SELECT CAST(value AS INTEGER) FROM json_each(?))
 SELECT EXISTS(SELECT 1 FROM calendar_event_exceptions x
 JOIN calendar_events e ON x.event_id=e.id JOIN calendars c ON c.id=e.calendar_id
 WHERE x.action='override' AND e.deleted_at IS NULL AND c.archived_at IS NULL
 AND e.calendar_id NOT IN (SELECT id FROM chosen)
 AND CAST(json_extract(x.override_fields,'$.calendarId') AS INTEGER) IN (SELECT id FROM chosen))`, string(selection)).Scan(&incomplete)
	if err != nil {
		return err
	}
	if incomplete {
		return invalid("跨日历例外需同时选择母项日历")
	}
	for _, id := range events {
		g, err := readGroup(tx, id)
		if err != nil {
			return err
		}
		for _, v := range g.Changes {
			if v != nil && !slices.Contains(ids, v.CalendarID) {
				return invalid("跨日历例外需同时选择所属日历")
			}
		}
		if err = emit(g); err != nil {
			return err
		}
	}
	return nil
}
