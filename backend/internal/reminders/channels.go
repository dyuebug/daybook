package reminders

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	"daybook/backend/internal/credentials"
	"daybook/backend/internal/notify"
	"daybook/backend/internal/webapi"
)

// 旧渠道的扁平 JSON 无需迁移。助手渠道只存应用标识和已验证的接收目标。
type storedChannel struct {
	notify.Config
	Assistant bool `json:"assistant,omitempty"`
}

func decodeChannel(raw string) (storedChannel, error) {
	var c storedChannel
	err := credentials.Decode(raw, &c)
	return c, err
}

// 测试和正式投递走同一条路径，凭据只在调用通知适配器前补齐。
func (a *Service) resolveChannel(kind string, c storedChannel) (notify.Config, error) {
	if c.Assistant {
		bot, err := a.loadQQAssistant()
		if err != nil || kind != "qq" || c.AppID != bot.AppID {
			return notify.Config{}, errors.New("日序小助手已更换，请重新绑定")
		}
		c.Secret = bot.Secret
	}
	return c.Config, nil
}

func (a *Service) channelConfig(kind, raw string) (notify.Config, error) {
	c, err := decodeChannel(raw)
	if err != nil {
		return notify.Config{}, err
	}
	return a.resolveChannel(kind, c)
}

const pausePrefix = "reminders.paused."

// 两种队列在领取前再次检查。暂停不影响手动测试、QQ 对话及已开始发送的请求。
const activeChannel = `NOT EXISTS(SELECT 1 FROM prefs WHERE key='` + pausePrefix + `'||c.kind)`

func (a *Service) setPaused(kind string, paused bool, revision *string) error {
	tx, err := a.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = nextRevision(tx, kind, revision); err != nil {
		return err
	}
	var exists bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM channels WHERE kind=?)", kind).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errors.New("请先配置该渠道")
	}
	if paused {
		_, err = tx.Exec("INSERT OR IGNORE INTO prefs(key,value) VALUES(?, '1')", pausePrefix+kind)
	} else {
		_, err = tx.Exec("DELETE FROM prefs WHERE key=?", pausePrefix+kind)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (a *Service) disconnectChannel(kind string, revision *string) error {
	tx, err := a.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = nextRevision(tx, kind, revision); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM channels WHERE kind=?", kind); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM prefs WHERE key=?", pausePrefix+kind); err != nil {
		return err
	}
	return tx.Commit()
}

func supportsSignature(kind string) bool {
	return kind == "feishu" || kind == "dingtalk"
}

// 在同一事务中读取旧凭据并写入新配置，避免空输入抹掉签名，或把签名复用到其他机器人。
func preserveSignature(tx *sql.Tx, kind string, c *storedChannel) error {
	var raw string
	err := tx.QueryRow("SELECT config FROM channels WHERE kind=?", kind).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	old, err := decodeChannel(raw)
	if err != nil {
		return errors.New("无法读取原签名，请重新填写密钥，或断开旧渠道后配置")
	}
	if old.Secret != "" && old.URL != c.URL {
		return errors.New("更换 Webhook 地址时请重新填写签名密钥，或明确移除原签名")
	}
	c.Secret = old.Secret
	return nil
}

func (a *Service) connectChannel(kind string, config *notify.Config, ticket string, clearSignature bool, revision *string) error {
	var c storedChannel
	if ticket != "" {
		p := a.qqPending
		if !webapi.Match(ticket, p.ticket) || !time.Now().Before(p.expires) {
			return errors.New("助手绑定已失效，请重新绑定")
		}
		c = storedChannel{Config: p.target, Assistant: true}
	} else if config != nil {
		c.Config = *config
	}
	resolved, err := a.resolveChannel(kind, c)
	if err != nil {
		return err
	}
	if err := notify.Validate(kind, resolved); err != nil {
		return err
	}
	tx, err := a.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = nextRevision(tx, kind, revision); err != nil {
		return err
	}
	if supportsSignature(kind) && strings.TrimSpace(c.Secret) == "" && !clearSignature {
		c.Secret = ""
		if err := preserveSignature(tx, kind, &c); err != nil {
			return err
		}
	}
	raw, err := credentials.Encode(c)
	if err != nil {
		return err
	}
	if err = requireOne(tx.Exec("INSERT OR REPLACE INTO channels VALUES(?,?)", kind, raw)); err != nil {
		return err
	}
	err = tx.Commit()
	if err == nil && kind == "qq" {
		a.qqPending = qqConfirmation{}
	}
	return err
}
