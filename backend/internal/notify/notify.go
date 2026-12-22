// Package notify 只负责一次投递，调度和重试由调用方控制。
package notify

import (
	"context"
	"errors"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const TestMessage = "日序测试消息 | 如果你收到这条消息，说明通知渠道可以正常接收。"

type Config struct {
	AppID    string `json:"appId,omitempty"`
	Target   string `json:"target,omitempty"`
	OpenID   string `json:"openid,omitempty"`
	URL      string `json:"url"`
	Secret   string `json:"secret"`
	Keyword  string `json:"keyword"`
	Host     string `json:"host"`
	Username string `json:"username"`
	Password string `json:"password"`
	From     string `json:"from"`
	To       string `json:"to"`
	Port     int    `json:"port"`
}

var (
	hostName = regexp.MustCompile(`^[a-zA-Z0-9-]+(\.[a-zA-Z0-9-]+)*$`)
	hookID   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

func Validate(kind string, c Config) error {
	if kind == "qq" {
		return validateQQ(c)
	}
	if kind == "email" {
		return validateEmail(c)
	}
	if len(c.Keyword) > 128 || strings.ContainsAny(c.Keyword, "\r\n") {
		return errors.New("关键词请使用单行，最多 128 字节")
	}
	if len(c.URL) > 2048 {
		return errors.New("Webhook 地址过长")
	}
	u, err := url.Parse(c.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.RawPath != "" {
		return errors.New("请填写完整的 HTTPS Webhook 地址")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return errors.New("Webhook 参数无效")
	}
	only := func(key string) bool {
		return len(q) == 1 && len(q[key]) == 1 && hookID.MatchString(q.Get(key))
	}
	switch kind {
	case "wecom":
		if u.Host != "qyapi.weixin.qq.com" || u.Path != "/cgi-bin/webhook/send" || !only("key") {
			return errors.New("请检查企业微信群机器人的 Webhook 地址和 key")
		}
	case "feishu":
		id, ok := strings.CutPrefix(u.Path, "/open-apis/bot/v2/hook/")
		if u.Host != "open.feishu.cn" || !ok || !hookID.MatchString(id) || u.RawQuery != "" {
			return errors.New("请填写飞书自定义机器人的 v2 Webhook 地址")
		}
	case "dingtalk":
		if u.Host != "oapi.dingtalk.com" || u.Path != "/robot/send" || !only("access_token") {
			return errors.New("请检查钉钉自定义机器人的 Webhook 地址和 access_token")
		}
	default:
		return errors.New("未知通知渠道")
	}
	return nil
}

func validateEmail(c Config) error {
	if !hostName.MatchString(c.Host) || len(c.Host) > 253 || (c.Port != 465 && c.Port != 587) {
		return errors.New("请填写 SMTP 主机名，端口请选择 465 或 587")
	}
	if strings.TrimSpace(c.Username) == "" || c.Password == "" || strings.ContainsAny(c.Username+c.Password, "\x00\r\n") {
		return errors.New("请填写 SMTP 用户名和密码或授权码")
	}
	for _, addr := range []string{c.From, c.To} {
		a, err := mail.ParseAddress(addr)
		if err != nil || a.Address != addr || len(addr) > 254 || strings.ContainsAny(addr, "<>\r\n") {
			return errors.New("发件人和收件人请各填写一个纯邮箱地址")
		}
	}
	return nil
}

func Send(ctx context.Context, kind string, c Config, text string) error {
	if err := Validate(kind, c); err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return errors.New("通知内容为空")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if kind == "qq" {
		return qqBot.send(ctx, c, text)
	}
	if kind == "email" {
		return sendMail(ctx, c, text)
	}
	return postHook(ctx, kind, c, text, time.Now(), httpClient)
}
