package backend

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sync"
	"time"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/webapi"
	"daybook/internal/apierror"
)

type automationControl struct {
	sync.Mutex
	active map[string]context.CancelFunc
}

type automationRule struct {
	ID                 string `json:"id"`
	Version            int64  `json:"version"`
	Template           string `json:"template"`
	Enabled            bool   `json:"enabled"`
	Time               string `json:"time"`
	Zone               string `json:"zone"`
	Channel            string `json:"channel"`
	QuietStart         string `json:"quietStart"`
	QuietEnd           string `json:"quietEnd"`
	Start              string `json:"start"`
	End                string `json:"end"`
	Threshold          int    `json:"threshold"`
	Sensitive          bool   `json:"sensitive"`
	NeedsAuthorization bool   `json:"needsAuthorization,omitempty"`
	binding            string
	since              int64
}

type automationInput struct {
	Instance        string         `json:"instance"`
	RequestID       string         `json:"requestId"`
	Action          string         `json:"action"`
	Rule            automationRule `json:"rule"`
	AuthorizeWechat bool           `json:"authorizeWechat"`
	WechatRevision  string         `json:"wechatRevision"`
}

type automationRun struct {
	ID       int64  `json:"id"`
	RuleID   string `json:"ruleId"`
	At       int64  `json:"at"`
	Template string `json:"template"`
	State    string `json:"state"`
	Message  string `json:"message"`
	Error    string `json:"error"`
	Channel  string `json:"channel"`
	Cycle    string `json:"cycle"`
	Attempts int    `json:"attempts"`
	NextAt   int64  `json:"nextAt,omitempty"`
}

var automationID = regexp.MustCompile("^[a-zA-Z0-9_-]{8,80}$")

func (r automationRule) valid() bool {
	clock := func(s string) bool { _, err := time.Parse("15:04", s); return len(s) == 5 && err == nil }
	_, err := time.LoadLocation(r.Zone)
	return err == nil && r.Zone != "" && len(r.Zone) <= 80 && clock(r.Time) && automationSpec(r.Template) != nil &&
		(r.Channel == "local" || r.Channel == "wechat") &&
		((r.QuietStart == "" && r.QuietEnd == "") || (clock(r.QuietStart) && clock(r.QuietEnd) && r.QuietStart != r.QuietEnd)) &&
		(r.Start == "" || tasks.ValidDate(r.Start)) && (r.End == "" || tasks.ValidDate(r.End) && r.End >= r.Start) &&
		(r.Threshold == 0 || r.Threshold > 0 && r.Threshold <= 365 && (r.Template == "countdown" || r.Template == "subscription"))
}

func (r automationRule) sensitive() bool {
	return r.Template == "monthly" || r.Template == "subscription" || r.Template == "drink"
}

// 浏览器只回传页面打开时的授权版本。内部投递绑定和微信身份均不下发。
func automationRevision(binding string) string {
	if binding == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte("view:"+binding)))
}

func (a *App) automationHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := req.Context()
	instance := storage.Pref(a.db, "tasks.instance")
	preview := ""
	if req.Method == http.MethodPost {
		var in automationInput
		if webapi.Decode(w, req, &in) != nil || (in.Action != "save" && in.Action != "delete" && in.Action != "test") ||
			in.Action != "delete" && !in.Rule.valid() {
			apierror.Reply(w, 400, apierror.Invalid, "请核对规则、时区、时间及有效期")
			return
		}
		if !webapi.Match(in.Instance, instance) {
			apierror.Reply(w, 409, apierror.InstanceConflict, "数据实例已变化，请刷新")
			return
		}
		if in.Action == "test" {
			read, cancel := context.WithTimeout(ctx, 5*time.Second)
			message, err := a.automationMessage(read, in.Rule, time.Now())
			cancel()
			if err != nil {
				apierror.Reply(w, 503, apierror.Unavailable, "业务数据暂不可用，请核对模块状态")
				return
			}
			preview = message
			if preview == "" {
				preview = "当前不满足触发条件"
			}
		} else if code, problem := a.saveAutomation(ctx, in, time.Now()); code != 0 {
			kind := map[int]apierror.Code{400: apierror.Invalid, 403: apierror.Forbidden, 409: apierror.VersionConflict, 503: apierror.Unavailable}[code]
			if code == 409 && in.Rule.ID == "" {
				kind = apierror.RequestConflict
			}
			apierror.Reply(w, code, kind, problem)
			return
		}
	}
	rules, err := a.automationRules(ctx, false)
	history, hErr := a.automationHistory(ctx)
	loc, zErr := tasks.Location(a.db)
	if err != nil || hErr != nil || zErr != nil || instance == "" {
		apierror.Reply(w, 503, apierror.Unavailable, "规则读取失败，请刷新核对")
		return
	}
	stale := []string{}
	for i := range rules {
		r := &rules[i]
		if r.Channel == "wechat" && !webapi.Match(r.binding, a.assistant.AutomationBinding(instance, automationSpec(r.Template).grants)) {
			r.NeedsAuthorization = true
			stale = append(stale, r.ID)
		}
	}
	revision := automationRevision(a.assistant.AutomationBinding(instance, nil))
	webapi.Reply(w, map[string]any{"instance": instance, "rules": rules, "templates": automationTemplates, "history": history, "zone": loc.String(),
		"preview": preview, "wechatReady": revision != "", "wechatRevision": revision, "stale": stale})
}

func (a *App) automationRules(ctx context.Context, enabledOnly bool) ([]automationRule, error) {
	rows, err := a.db.QueryContext(ctx, "SELECT config,binding,since FROM automation_rules WHERE version>0 AND (enabled OR NOT ?) ORDER BY rowid DESC", enabledOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rules := []automationRule{}
	for rows.Next() {
		var raw string
		var r automationRule
		if err = rows.Scan(&raw, &r.binding, &r.since); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(raw), &r) != nil || !r.valid() {
			return nil, errors.New("规则配置无效")
		}
		rules = append(rules, r)
	}
	return rules, rows.Err()
}

func (a *App) automationHistory(ctx context.Context) ([]automationRun, error) {
	private, _ := finance.DisplaySettings(a.db)
	rows, err := a.db.QueryContext(ctx, "SELECT id,rule_id,at,template,state,message,error,channel,cycle,attempts,next_at FROM automation_runs ORDER BY at DESC,id DESC LIMIT 100")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := []automationRun{}
	for rows.Next() {
		var r automationRun
		if err = rows.Scan(&r.ID, &r.RuleID, &r.At, &r.Template, &r.State, &r.Message, &r.Error, &r.Channel, &r.Cycle, &r.Attempts, &r.NextAt); err != nil {
			return nil, err
		}
		if private && (r.Template == "monthly" || r.Template == "subscription") && r.Message != "" {
			r.Message = "财务内容已隐藏，请在账本内查看。"
		}
		history = append(history, r)
	}
	return history, rows.Err()
}

// 删除只保留请求号墓碑，防止旧创建请求在删除后重放。编辑、停用原子取消尚未发送的重试。
func (a *App) saveAutomation(ctx context.Context, in automationInput, now time.Time) (int, string) {
	r := in.Rule
	create := r.ID == "" && r.Version == 0 && in.Action == "save"
	if create {
		r.ID = in.RequestID
	}
	if !automationID.MatchString(r.ID) || !create && r.Version < 1 {
		return 400, "规则标识或版本无效"
	}
	a.automationGate.Lock()
	defer a.automationGate.Unlock()
	var binding string
	if in.Action == "save" && r.Channel == "wechat" && r.Enabled {
		binding = a.assistant.AutomationBinding(in.Instance, automationSpec(r.Template).grants)
		if binding == "" || r.sensitive() && !r.Sensitive {
			return 403, "请先开启微信提醒并授权对应模块，财务和饮水需另行确认"
		}
		if !in.AuthorizeWechat || !webapi.Match(in.WechatRevision, automationRevision(binding)) {
			return 403, "请刷新规则并明确确认当前微信推送授权"
		}
	}
	failure := "规则保存失败，请刷新核对"
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 503, failure
	}
	defer tx.Rollback()
	var version int64
	var raw, previous string
	err = tx.QueryRow("SELECT version,config,binding FROM automation_rules WHERE id=?", r.ID).Scan(&version, &raw, &previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 503, failure
	}
	r.NeedsAuthorization = false
	r.Version++
	config, _ := json.Marshal(r)
	if version != r.Version-1 {
		if in.Action == "save" && version == r.Version && raw == string(config) && binding == previous {
			return 0, ""
		}
		return 409, "规则已删除或版本已变化，请刷新核对"
	}
	if in.Action == "delete" {
		_, err = tx.Exec("UPDATE automation_rules SET version=-1,enabled=0,config='',binding='' WHERE id=?", r.ID)
	} else {
		_, err = tx.Exec(`INSERT INTO automation_rules(id,version,enabled,config,since,binding) VALUES(?,?,?,?,?,?)
   ON CONFLICT(id) DO UPDATE SET version=excluded.version,enabled=excluded.enabled,config=excluded.config,since=excluded.since,binding=excluded.binding`, r.ID, r.Version, r.Enabled, string(config), now.Unix(), binding)
	}
	if err == nil {
		_, err = tx.Exec("UPDATE automation_runs SET state='cancelled',error='规则已变更',next_at=0 WHERE rule_id=? AND next_at>0", r.ID)
	}
	if err != nil || tx.Commit() != nil {
		return 503, failure
	}
	if cancel := a.automationGate.active[r.ID]; cancel != nil {
		cancel()
	}
	return 0, ""
}
