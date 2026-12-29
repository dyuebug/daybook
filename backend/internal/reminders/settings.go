package reminders

import (
	"crypto/rand"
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
	rows, e := a.DB.Query(`SELECT c.kind,coalesce(last.state,'ready'),
 coalesce(last.date||' '||last.time,''),coalesce(last.attempts,0),coalesce(p.value,'')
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
	for rows.Next() {
		var k, s string
		var info deliveryInfo
		if e = rows.Scan(&k, &s, &info.Planned, &info.Attempts, &info.Reason); e != nil {
			rows.Close()
			return nil, e
		}
		channels[k] = s
		if info.Planned != "" {
			details[k] = info
		}
	}
	rows.Close()
	return map[string]any{"channels": channels, "deliveries": details, "feed": storage.Pref(a.DB, "feed"), "pair": storage.Pref(a.DB, "pair"), "qqAssistant": a.qqAssistantStatus()}, rows.Err()
}

func (a *Service) updateSettings(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Action, Kind string
		Config       *notify.Config
		Ticket       string
		Goal         int
	}
	if err := webapi.Decode(w, r, &p); err != nil {
		webapi.Fail(w, 400, err.Error())
		return
	}
	if p.Kind == "wechat" {
		webapi.Fail(w, 400, "请在微信助手中管理连接和提醒")
		return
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
		if code, message := a.testChannel(r.Context(), p.Kind); code != http.StatusOK {
			webapi.Fail(w, code, message)
			return
		}
	case "connect":
		err = a.connectChannel(p.Kind, p.Config, p.Ticket)
	case "disconnect":
		_, err = a.DB.Exec("DELETE FROM channels WHERE kind=?", p.Kind)
		if err == nil && p.Kind == "qq" {
			a.qqPending = qqConfirmation{}
		}
	case "feed", "pair":
		_, err = a.DB.Exec("UPDATE prefs SET value=? WHERE key=?", rand.Text()+rand.Text(), p.Action)
	case "goal":
		err = a.setWaterGoal(p.Goal)
	default:
		err = errors.New("操作无效")
	}
	if err == nil && p.Kind == "qq" && (p.Action == "connect" || p.Action == "disconnect") && a.QQBindingChanged != nil {
		a.QQBindingChanged()
	}
	webapi.Result(w, nil, err)
}

// 旧设置与健康页共用一个饮水目标，已打开的编辑器须能识别其他入口的修改。
func (a *Service) setWaterGoal(goal int) error {
	if goal < 1 || goal > 50000 {
		return errors.New("饮水目标须为 1 至 50000 mL")
	}
	tx, err := a.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE prefs SET value=? WHERE key='goal'", goal); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE health_metrics SET version=version+1 WHERE code='water'"); err != nil {
		return err
	}
	return tx.Commit()
}
