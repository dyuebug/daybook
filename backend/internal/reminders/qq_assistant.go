package reminders

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"strings"
	"time"

	"daybook/backend/internal/credentials"
	"daybook/backend/internal/notify"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

// 助手属于本机，独立于可随时断开的接收目标。
type qqAssistant struct {
	AppID  string `json:"appId"`
	Secret string `json:"secret"`
	QR     string `json:"qr,omitempty"`
}

type qqConfirmation struct {
	ticket  string
	expires time.Time
	target  notify.Config
}

func (a *Service) reserveQQ(w http.ResponseWriter) bool {
	if _, busy := a.pendingTests.LoadOrStore("qq", struct{}{}); busy {
		webapi.Fail(w, 409, "QQ 正在配置、绑定或发送测试消息，请稍候")
		return false
	}
	return true
}

func (a *Service) loadQQAssistant() (qqAssistant, error) {
	var bot qqAssistant
	if credentials.Decode(storage.Pref(a.DB, "qqAssistant"), &bot) != nil || bot.AppID == "" || bot.Secret == "" {
		return qqAssistant{}, errors.New("请先在电脑端配置日序小助手")
	}
	return bot, nil
}

func (a *Service) assistantTarget() (string, error) {
	var raw string
	err := a.DB.QueryRow("SELECT config FROM channels WHERE kind='qq'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	c, err := decodeChannel(raw)
	if err != nil || !c.Assistant {
		return "", err
	}
	return c.Target, nil
}

func (a *Service) qqAssistantStatus() map[string]any {
	bot, err := a.loadQQAssistant()
	target, _ := a.assistantTarget()
	status := map[string]any{"ready": err == nil, "bound": target != "", "target": target}
	if bot.QR != "" {
		status["qr"] = bot.QR
	}
	return status
}

func validAssistantQR(qr string) bool {
	if qr == "" {
		return true
	}
	b, err := base64.StdEncoding.DecodeString(qr)
	if err != nil || len(b) > 90<<10 {
		return false
	}
	size, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || size.Width > 1024 || size.Height > 1024 {
		return false
	}
	_, err = png.Decode(bytes.NewReader(b))
	return err == nil
}

func (a *Service) configureQQAssistant(w http.ResponseWriter, r *http.Request) {
	var input struct {
		qqAssistant
		Clear              bool
		Instance, Revision *string
	}
	if err := webapi.Decode(w, r, &input); err != nil || (input.Clear && input.qqAssistant != (qqAssistant{})) {
		webapi.Fail(w, 400, "助手配置格式或内容长度有误")
		return
	}
	if !checkInstance(w, a.DB, input.Instance) || !a.reserveQQ(w) {
		return
	}
	defer a.pendingTests.Delete("qq")
	target, err := a.assistantTarget()
	if err != nil || target != "" {
		webapi.Fail(w, 409, "请先断开 QQ 助手绑定再修改配置")
		return
	}
	if input.Clear {
		err = a.saveQQAssistant("", input.Revision)
	} else {
		if err := notify.ValidateQQCredentials(input.AppID, input.Secret); err != nil {
			webapi.Fail(w, 400, err.Error())
			return
		}
		if !validAssistantQR(input.QR) {
			webapi.Fail(w, 400, "请使用不超过 90 KiB、尺寸不超过 1024 × 1024 的 PNG 二维码")
			return
		}
		var raw string
		raw, err = credentials.Encode(input.qqAssistant)
		if err == nil {
			err = a.saveQQAssistant(raw, input.Revision)
		}
	}
	if errors.Is(err, errSettingsChanged) {
		conflict(w, "VERSION_CONFLICT", err.Error())
		return
	}
	if err != nil {
		webapi.Fail(w, 500, "无法保存日序小助手配置")
		return
	}
	a.qqPending = qqConfirmation{}
	webapi.Result(w, nil, nil)
}

// 兼容旧版的会话副本，只去掉凭据，保留停用、已处理消息和未知字段。
func (a *Service) saveQQAssistant(value string, revision *string) error {
	tx, err := a.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = nextRevision(tx, "qq", revision); err != nil {
		return err
	}
	if value != "" {
		if err = requireOne(tx.Exec("INSERT OR REPLACE INTO prefs VALUES('qqAssistant',?)", value)); err != nil {
			return err
		}
		return tx.Commit()
	}
	if _, err = tx.Exec("DELETE FROM prefs WHERE key='qqAssistant'"); err != nil {
		return err
	}
	var raw string
	err = tx.QueryRow("SELECT value FROM prefs WHERE key='assistant.qq'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	var saved map[string]json.RawMessage
	if err = credentials.Decode(raw, &saved); err != nil {
		return err
	}
	for key, data := range saved {
		if !strings.EqualFold(key, "config") {
			continue
		}
		var config map[string]json.RawMessage
		if err = json.Unmarshal(data, &config); err != nil {
			return err
		}
		for field := range config {
			if strings.EqualFold(field, "secret") {
				delete(config, field)
			}
		}
		if saved[key], err = json.Marshal(config); err != nil {
			return err
		}
	}
	clean, err := credentials.Encode(saved)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE prefs SET value=? WHERE key='assistant.qq'", clean); err != nil {
		return err
	}
	return tx.Commit()
}
