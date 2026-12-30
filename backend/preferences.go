package backend

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
	"daybook/internal/apierror"
)

// 仅保存本机明确确认的结构化偏好。旧的默认清单仍归各浏览器管理。
const personalKey = "notifications.preferences.v1"

type personalValue struct {
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}

type personalState struct {
	Version          int64
	Items            map[string]personalValue
	LastID, LastHash string
}

type personalChange struct {
	Instance, Action, Key, Value, RequestID string
	Version                                 int64
	Confirm                                 bool
	PreviousKey                             string `json:"previousKey,omitempty"`
}

var preferenceID = regexp.MustCompile("^[a-zA-Z0-9_-]{8,80}$")

func readPersonal(tx *sql.Tx) (personalState, error) {
	p := personalState{Items: map[string]personalValue{}}
	var raw string
	err := tx.QueryRow("SELECT value FROM prefs WHERE key=?", personalKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal([]byte(raw), &p); err != nil || p.Items == nil || p.Version < 1 {
		return p, errors.New("invalid personal preferences")
	}
	return p, nil
}

func prefText(v string, n int) bool {
	return v != "" && strings.TrimSpace(v) == v && utf8.RuneCountInString(v) <= n && strings.IndexFunc(v, unicode.IsControl) < 0
}

func validPersonal(tx *sql.Tx, key, value string) (bool, error) {
	kind, alias, compound := strings.Cut(key, ":")
	if compound != (kind == "habit" || kind == "project") || compound && (!prefText(alias, 24) || strings.IndexFunc(alias, unicode.IsSpace) >= 0) {
		return false, nil
	}
	switch kind {
	case "project":
		return prefText(value, 60), nil
	case "work":
		from, to, _ := strings.Cut(value, "-")
		a, err1 := time.Parse("15:04", from)
		b, err2 := time.Parse("15:04", to)
		return len(value) == 11 && err1 == nil && err2 == nil && a.Before(b), nil
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != value {
		return false, nil
	}
	var query string
	switch kind {
	case "drink":
		return n <= 1000000, nil
	case "meeting":
		return n <= 1440, nil
	case "account":
		query = "SELECT EXISTS(SELECT 1 FROM finance_accounts WHERE book=1 AND id=? AND json_extract(info,'$.archived')=0 AND json_extract(info,'$.kind')!='history')"
	case "habit":
		if strings.IndexFunc(alias, unicode.IsDigit) >= 0 {
			return false, nil
		}
		query = "SELECT EXISTS(SELECT 1 FROM habit_meta WHERE record_id=? AND archived_at IS NULL AND deleted_at IS NULL)"
	default:
		return false, nil
	}
	var found bool
	err = tx.QueryRow(query, n).Scan(&found)
	return found, err
}

func (p *personalState) change(tx *sql.Tx, c personalChange) (bool, error) {
	item, exists := p.Items[c.Key]
	if c.Action != "save" && (c.Value != "" || c.PreviousKey != "") {
		return false, nil
	}
	switch c.Action {
	case "clear":
		if c.Key != "" {
			return false, nil
		}
		p.Items = map[string]personalValue{}
		return true, nil
	case "delete":
		delete(p.Items, c.Key)
		return exists, nil
	case "toggle":
		if !exists {
			return false, nil
		}
		item.Enabled = !item.Enabled
	case "save":
		if c.PreviousKey != "" {
			kind, _, alias := strings.Cut(c.Key, ":")
			_, original := p.Items[c.PreviousKey]
			if !alias || !original || exists || !strings.HasPrefix(c.PreviousKey, kind+":") {
				return false, nil
			}
		} else if !exists && len(p.Items) >= 100 {
			return false, nil
		}
		item = personalValue{Value: c.Value, Enabled: true}
	default:
		return false, nil
	}
	if item.Enabled {
		if ok, err := validPersonal(tx, c.Key, item.Value); !ok || err != nil {
			return false, err
		}
	}
	if c.PreviousKey != "" {
		delete(p.Items, c.PreviousKey)
	}
	p.Items[c.Key] = item
	return true, nil
}

func personalScope(key, scope string) bool {
	switch scope {
	case "task":
		return strings.HasPrefix(key, "project:")
	case "event":
		return key == "work" || key == "meeting"
	case "water":
		return key == "drink"
	case "ledger":
		return key == "account"
	}
	return false
}

func (a *App) preferencesHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !a.local {
		apierror.Reply(w, 403, apierror.Forbidden, "请在本机管理个人偏好")
		return
	}
	post := r.Method == http.MethodPost
	scope := r.URL.Query().Get("scope")
	var c personalChange
	if post {
		if r.URL.RawQuery != "" || webapi.Decode(w, r, &c) != nil || !c.Confirm || !preferenceID.MatchString(c.RequestID) {
			apierror.Reply(w, 400, apierror.Invalid, "请确认偏好修改并检查请求标识")
			return
		}
	} else if r.Method != http.MethodGet || (scope != "" && scope != "task" && scope != "event" && scope != "water" && scope != "ledger") {
		apierror.Reply(w, 400, apierror.Invalid, "偏好读取范围无效")
		return
	}
	unavailable := func() { apierror.Reply(w, 503, apierror.Unavailable, "个人偏好暂不可用，请稍后核对") }
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		unavailable()
		return
	}
	defer tx.Rollback()
	var instance string
	if err = tx.QueryRow("SELECT value FROM prefs WHERE key='tasks.instance'").Scan(&instance); err != nil || instance == "" {
		unavailable()
		return
	}
	if post && c.Instance != instance {
		apierror.Reply(w, 409, apierror.InstanceConflict, "数据实例已变化，请刷新后重试")
		return
	}
	p, err := readPersonal(tx)
	if err != nil {
		unavailable()
		return
	}
	if post {
		payload, _ := json.Marshal(c)
		stamp := fmt.Sprintf("%x", sha256.Sum256(payload))
		switch {
		case c.RequestID == p.LastID:
			if p.LastHash != stamp {
				apierror.Reply(w, 409, apierror.RequestConflict, "请求标识已用于其他修改")
				return
			}
		case c.Version != p.Version:
			apierror.Reply(w, 409, apierror.VersionConflict, "个人偏好已更新，请先核对再修改")
			return
		default:
			ok, err := p.change(tx, c)
			if err != nil {
				unavailable()
				return
			}
			if !ok {
				apierror.Reply(w, 400, apierror.Invalid, "请检查偏好值、可用对象和数量上限（共 100 项）")
				return
			}
			p.Version++
			p.LastID, p.LastHash = c.RequestID, stamp
			data, _ := json.Marshal(p)
			_, err = tx.Exec("INSERT INTO prefs(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", personalKey, string(data))
			if err != nil {
				unavailable()
				return
			}
		}
	}
	out := map[string]any{"instance": instance, "version": p.Version, "items": p.Items}
	if scope != "" {
		for key, v := range p.Items {
			if !v.Enabled || !personalScope(key, scope) {
				delete(p.Items, key)
			}
		}
	} else if !post {
		type habitChoice struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		out["habits"], err = storage.Query(tx, "SELECT r.id,r.title FROM records r JOIN habit_meta h ON h.record_id=r.id WHERE h.archived_at IS NULL AND h.deleted_at IS NULL ORDER BY r.title,r.id", func(rows *sql.Rows, h *habitChoice) error { return rows.Scan(&h.ID, &h.Name) })
		if err != nil {
			unavailable()
			return
		}
	}
	if tx.Commit() != nil {
		unavailable()
		return
	}
	webapi.Reply(w, out)
}
