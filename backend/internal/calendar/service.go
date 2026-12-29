// Package calendar 管理原生日历与日程。其他业务仅由应用层按需投影。
package calendar

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalid   = errors.New("日历参数无效")
	ErrForbidden = errors.New("请在本机管理日历和偏好")
	ErrNotFound  = errors.New("日历或日程不存在或已归档")
	ErrInstance  = errors.New("数据实例已切换，请保留草稿后刷新")
	ErrVersion   = errors.New("内容已变更，请重新读取")
	ErrRequest   = errors.New("请求号已用于其他操作或内容")
	ErrDefault   = errors.New("请先更换默认日历")
	requestKey   = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)
	colorCode    = regexp.MustCompile(`^#[a-fA-F0-9]{6}$`)
)

func invalid(msg string) error { return fmt.Errorf("%w：%s", ErrInvalid, msg) }

func ValidID(id string) bool {
	n, err := strconv.ParseInt(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == id
}

func textOK(s string, max int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, unicode.IsControl) < 0
}

func descriptionOK(s string) bool {
	return len(s) <= 60000 && !strings.ContainsRune(s, 0)
}

type Receipt struct {
	Instance        string `json:"instance"`
	ID              string `json:"id"`
	Version         int64  `json:"version"`
	Replayed        bool   `json:"replayed"`
	RefreshRequired bool   `json:"refreshRequired"`
}

type command struct {
	Instance  string `json:"instance"`
	RequestID string `json:"requestId"`
	ID        string `json:"id"`
	Version   int64  `json:"version"`
}

func (c command) header() command { return c }

type mutation interface {
	header() command
	apply(tx *sql.Tx, op string, now int64) (string, error)
}

func parseCommand(ctx context.Context, local bool, op string, raw []byte) (mutation, error) {
	var m mutation
	switch op {
	case "events/create", "events/update":
		m = &saveEvent{ctx: ctx}
	case "events/delete":
		m = &deleteEvent{ctx: ctx}
	case "relations/link", "relations/unlink":
		m = &changeRelation{ctx: ctx}
	case "calendars/create", "calendars/update":
		m = &saveCalendar{}
	case "calendars/archive":
		m = &archiveCalendar{}
	case "calendars/restore":
		m = &restoreCalendar{}
	case "preferences":
		m = &savePreferences{}
	case "reminders":
		m = &saveReminders{ctx: ctx}
	default:
		return nil, ErrNotFound
	}
	if !local && !eventOperation(op) {
		return nil, ErrForbidden
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if len(raw) > 128<<10 || !utf8.Valid(raw) || d.Decode(m) != nil || d.Decode(&struct{}{}) != io.EOF {
		return nil, invalid("提交格式或内容长度有误")
	}
	c := m.header()
	if c.Instance == "" || !requestKey.MatchString(c.RequestID) {
		return nil, invalid("需要实例和有效的请求号")
	}
	if strings.HasSuffix(op, "/create") {
		if c.ID != "" || c.Version != 0 {
			return nil, ErrInvalid
		}
	} else if c.Version < 1 || op == "preferences" && c.ID != "" || op != "preferences" && !ValidID(c.ID) {
		return nil, invalid("需要有效的标识和版本")
	}
	return m, nil
}

// Instance 与 /api/info 使用相同的库身份。读请求可在首次绑定时省略期望值。
func Instance(tx *sql.Tx, expected string) (string, error) {
	var actual string
	if err := tx.QueryRow("SELECT value FROM prefs WHERE key='tasks.instance'").Scan(&actual); err != nil {
		return "", err
	}
	if actual == "" || expected != "" && actual != expected {
		return "", ErrInstance
	}
	return actual, nil
}

// Write 以原始命令的类型化 JSON 为指纹，重试先查回执，再考虑当前业务版本。
func Write(ctx context.Context, db *sql.DB, local bool, op string, raw []byte) (Receipt, error) {
	var out Receipt
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out, err = WriteTx(ctx, tx, local, op, raw)
	if err != nil {
		return Receipt{}, err
	}
	if err = tx.Commit(); err != nil {
		return Receipt{}, err
	}
	return out, nil
}

// WriteTx 供需要在同一快照复核冲突的调用方使用。请求回执、版本和提醒仍走相同路径。
func WriteTx(ctx context.Context, tx *sql.Tx, local bool, op string, raw []byte) (Receipt, error) {
	var out Receipt
	m, err := parseCommand(ctx, local, op, raw)
	if err != nil {
		return out, err
	}
	c := m.header()
	data, err := json.Marshal([]any{op, m})
	if err != nil {
		return out, err
	}
	fingerprint := fmt.Sprintf("%x", sha256.Sum256(data))
	if _, err = Instance(tx, c.Instance); err != nil {
		return out, err
	}
	var previous, stored string
	err = tx.QueryRow("SELECT fingerprint,receipt FROM calendar_requests WHERE instance=? AND request_id=?", c.Instance, c.RequestID).Scan(&previous, &stored)
	if err == nil {
		if fingerprint != previous {
			return out, ErrRequest
		}
		return replay(tx, op, stored)
	}
	if err != sql.ErrNoRows {
		return out, err
	}
	if !local && (op == "events/update" || op == "events/delete") {
		if active, err := HasReminders(tx, c.ID); err != nil {
			return out, err
		} else if active {
			return out, fmt.Errorf("%w，含外发提醒的日程仅允许在本机修改或删除", ErrForbidden)
		}
	}
	now := time.Now().Unix()
	id, err := m.apply(tx, op, now)
	if err != nil {
		return out, err
	}
	if err = reconcileReminders(ctx, tx, op, c.ID, id, now); err != nil {
		return out, err
	}
	out = Receipt{Instance: c.Instance, ID: id, Version: c.Version + 1}
	if op == "events/update" && id != c.ID {
		out.Version = 1 // 拆分后的新段独立计版本。
	}
	receipt, err := json.Marshal(out)
	if err != nil {
		return Receipt{}, err
	}
	_, err = tx.Exec(`INSERT INTO calendar_requests(instance,request_id,operation,fingerprint,result_id,result_version,receipt,created_at)
 VALUES(?,?,?,?,?,?,?,?)`, c.Instance, c.RequestID, op, fingerprint, id, out.Version, string(receipt), now)
	if err != nil {
		return Receipt{}, err
	}
	return out, nil
}

func eventOperation(op string) bool {
	return strings.HasPrefix(op, "events/") || op == "relations/link" || op == "relations/unlink"
}

func replay(tx *sql.Tx, op, stored string) (Receipt, error) {
	var out Receipt
	if err := json.Unmarshal([]byte(stored), &out); err != nil {
		return out, err
	}
	query := "SELECT version FROM calendars WHERE id=?"
	if op == "preferences" {
		query = "SELECT version FROM calendar_preferences WHERE id=?"
	}
	if eventOperation(op) || op == "reminders" {
		query = `SELECT e.version FROM calendar_events e JOIN calendars c ON c.id=e.calendar_id WHERE e.id=? AND c.archived_at IS NULL`
	}
	var version int64
	err := tx.QueryRow(query, out.ID).Scan(&version)
	if err != nil && err != sql.ErrNoRows {
		return Receipt{}, err
	}
	out.Replayed = true
	out.RefreshRequired = version != out.Version
	return out, nil
}

func inserted(res sql.Result, err error) (string, error) {
	if err != nil {
		return "", err
	}
	id, err := res.LastInsertId()
	return strconv.FormatInt(id, 10), err
}

func updated(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return ErrVersion
	}
	return nil
}
