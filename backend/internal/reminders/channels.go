package reminders

import (
	"errors"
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

func (a *Service) connectChannel(kind string, config *notify.Config, ticket string) error {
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
	raw, err := credentials.Encode(c)
	if err != nil {
		return err
	}
	_, err = a.DB.Exec("INSERT OR REPLACE INTO channels VALUES(?,?)", kind, raw)
	if err == nil && kind == "qq" {
		a.qqPending = qqConfirmation{}
	}
	return err
}
