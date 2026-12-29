package reminders

import (
	"errors"
	"net/http"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

type deliveryInfo struct {
	Planned  string `json:"planned"`
	Attempts int    `json:"attempts"`
	Reason   string `json:"reason,omitempty"`
}

func (a *Service) settings() (map[string]any, error) {
	// 先取版本再读配置，并发写入最多令此快照过期，不能把旧配置标为新版本。
	versions, err := revisions(a.DB)
	if err != nil {
		return nil, err
	}
	rows, e := a.DB.Query(`SELECT c.kind,coalesce(last.state,'ready'),
 coalesce(last.date||' '||last.time,''),coalesce(last.attempts,0),coalesce(p.value,''),
 EXISTS(SELECT 1 FROM prefs WHERE key='` + pausePrefix + `'||c.kind),
 CASE WHEN c.kind IN ('feishu','dingtalk') THEN c.config ELSE '' END
 FROM channels c
 LEFT JOIN deliveries last ON last.rowid=(
   SELECT d.rowid FROM deliveries d JOIN records r ON r.id=d.record ` + reminderMeta + `
   WHERE d.channel=c.kind AND d.state!='cancelled' AND (d.state!='queued' OR (` + eligibleReminder + `))
   ORDER BY d.date DESC,d.time DESC,d.state='failed' DESC,d.state='queued' DESC,d.record DESC LIMIT 1)
 LEFT JOIN prefs p ON last.state IN ('failed','queued') AND
 p.key='delivery.error.'||last.record||'.'||last.date||'.'||last.time||'.'||last.channel`)
	if e != nil {
		return nil, e
	}
	channels := map[string]string{}
	details := map[string]deliveryInfo{}
	paused := map[string]bool{}
	signed := map[string]bool{}
	for rows.Next() {
		var k, s, raw string
		var off bool
		var info deliveryInfo
		if e = rows.Scan(&k, &s, &info.Planned, &info.Attempts, &info.Reason, &off, &raw); e != nil {
			rows.Close()
			return nil, e
		}
		channels[k] = s
		if off {
			paused[k] = true
		}
		if raw != "" {
			if c, err := decodeChannel(raw); err == nil && c.Secret != "" {
				signed[k] = true
			}
		}
		if info.Planned != "" {
			details[k] = info
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{
		"revisions": versions, "channels": channels, "deliveries": details, "paused": paused, "signed": signed,
		"feed": storage.Pref(a.DB, "feed"), "pair": storage.Pref(a.DB, "pair"),
		"qqAssistant": a.qqAssistantStatus(),
	}, nil
}

func (a *Service) updateSettings(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Action, Kind       string
		Config             *notify.Config
		Ticket             string
		Goal               int
		ClearSignature     bool
		Instance, Revision *string
		ExpectedGoal       *int
	}
	if err := webapi.Decode(w, r, &p); err != nil {
		webapi.Fail(w, 400, err.Error())
		return
	}
	if !checkInstance(w, a.DB, p.Instance) {
		return
	}
	if p.ClearSignature && (p.Action != "connect" || !supportsSignature(p.Kind) || p.Config == nil || p.Config.Secret != "") {
		webapi.Fail(w, 400, "请确认签名密钥设置")
		return
	}
	if p.Kind == "wechat" {
		webapi.Fail(w, 400, "请在微信助手中管理连接和提醒")
		return
	}
	if p.Action == "disconnect" || p.Action == "pause" || p.Action == "resume" {
		switch p.Kind {
		case "qq", "wecom", "feishu", "dingtalk", "email":
		default:
			webapi.Fail(w, 400, "未知通知渠道")
			return
		}
	}
	if p.Ticket != "" && (p.Action != "connect" || p.Kind != "qq" || p.Config != nil) {
		webapi.Fail(w, 400, "助手确认信息无效")
		return
	}
	if p.Kind == "qq" && (p.Action == "connect" || p.Action == "disconnect") {
		if !a.reserveQQ(w) {
			return
		}
		defer a.pendingTests.Delete("qq")
	}
	var err error
	switch p.Action {
	case "test":
		if p.Config != nil && *p.Config != (notify.Config{}) {
			webapi.Fail(w, http.StatusBadRequest, "请先保存配置，再测试该渠道")
			return
		}
		if code, message := a.testChannel(r.Context(), p.Kind, p.Revision); code != http.StatusOK {
			webapi.Fail(w, code, message)
			return
		}
	case "connect":
		err = a.connectChannel(p.Kind, p.Config, p.Ticket, p.ClearSignature, p.Revision)
	case "disconnect":
		err = a.disconnectChannel(p.Kind, p.Revision)
		if err == nil && p.Kind == "qq" {
			a.qqPending = qqConfirmation{}
		}
	case "pause", "resume":
		if p.Config != nil || p.Goal != 0 {
			webapi.Fail(w, 400, "请单独修改渠道状态")
			return
		}
		err = a.setPaused(p.Kind, p.Action == "pause", p.Revision)
	case "feed", "pair":
		err = a.rotate(p.Action, p.Revision)
	case "goal":
		err = a.setWaterGoal(p.Goal, p.ExpectedGoal)
	default:
		err = errors.New("操作无效")
	}
	if err == nil && p.Kind == "qq" && (p.Action == "connect" || p.Action == "disconnect") && a.QQBindingChanged != nil {
		a.QQBindingChanged()
	}
	if errors.Is(err, errSettingsChanged) {
		conflict(w, "VERSION_CONFLICT", err.Error())
		return
	}
	webapi.Result(w, nil, err)
}

// 旧设置与健康页共用一个饮水目标，已打开的编辑器须能识别其他入口的修改。
func (a *Service) setWaterGoal(goal int, expected *int) error {
	if goal < 1 || goal > 50000 {
		return errors.New("饮水目标须为 1 至 50000 mL")
	}
	tx, err := a.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if expected != nil {
		var current int
		if err = tx.QueryRow("SELECT value FROM prefs WHERE key='goal'").Scan(&current); err != nil {
			return errors.New("无法读取饮水目标")
		}
		if current != *expected {
			return errSettingsChanged
		}
	}
	if err := requireOne(tx.Exec("UPDATE prefs SET value=? WHERE key='goal'", goal)); err != nil {
		return err
	}
	if err := requireOne(tx.Exec("UPDATE health_metrics SET version=version+1 WHERE code='water'")); err != nil {
		return err
	}
	return tx.Commit()
}
