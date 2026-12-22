package notify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const qqAPI = "https://api.bot.qq.com"

var (
	qqAppID = regexp.MustCompile(`^[0-9]{1,32}$`)
	qqBot   = &qqClient{client: httpClient}
)

func validateQQ(c Config) error {
	if err := ValidateQQBinding(c); err != nil {
		return err
	}
	if len(c.OpenID) > 256 || !hookID.MatchString(c.OpenID) {
		return errors.New("请填写对应群或用户的 OpenID")
	}
	return nil
}

// ValidateQQBinding 在获取 OpenID 前检查机器人凭据和接收方式。
func ValidateQQBinding(c Config) error {
	if !qqAppID.MatchString(c.AppID) {
		return errors.New("请填写 QQ 机器人的数字 AppID")
	}
	if c.Secret == "" || len(c.Secret) > 512 || strings.ContainsAny(c.Secret, " \r\n\t") {
		return errors.New("请填写有效的 QQ 机器人 AppSecret")
	}
	if c.Target != "group" && c.Target != "c2c" {
		return errors.New("请选择 QQ 群或 QQ 私聊")
	}
	return nil
}

// 个人版只保存一个 QQ 渠道。换应用或密钥后，旧令牌不能用于新配置。
type qqClient struct {
	client    *http.Client
	mu        sync.Mutex
	key       [32]byte
	token     string
	refreshAt time.Time
}

type qqReply struct {
	URL     string      `json:"url"`
	Code    int         `json:"code"`
	Token   string      `json:"access_token"`
	Expires json.Number `json:"expires_in"`
	ID      string      `json:"id"`
}

func (q *qqClient) request(ctx context.Context, method, path, token string, payload any) (qqReply, error) {
	var result qqReply
	var input io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return result, errors.New("无法编码 QQ 机器人请求")
		}
		input = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, qqAPI+path, input)
	if err != nil {
		return result, errors.New("无法创建 QQ 机器人请求")
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "QQBot "+token)
	}
	resp, err := q.client.Do(req)
	if err != nil {
		return result, errors.New("QQ 机器人连接失败或超时")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return result, fmt.Errorf("QQ 机器人 HTTP 状态码 %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(body) > 65536 || json.Unmarshal(body, &result) != nil {
		return result, errors.New("无法读取 QQ 机器人响应")
	}
	if result.Code != 0 {
		return result, fmt.Errorf("QQ 机器人错误码 %d", result.Code)
	}
	return result, nil
}

func (q *qqClient) accessToken(ctx context.Context, c Config) (string, error) {
	key := sha256.Sum256([]byte(c.AppID + "\x00" + c.Secret))
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	if key == q.key && now.Before(q.refreshAt) {
		return q.token, nil
	}
	reply, err := q.request(ctx, http.MethodPost, "/app/getAppAccessToken", "", map[string]string{
		"appId": c.AppID, "clientSecret": c.Secret,
	})
	if err != nil {
		return "", err
	}
	if reply.Token == "" || strings.ContainsAny(reply.Token, " \t\r\n") {
		return "", errors.New("QQ 机器人未返回有效凭证")
	}
	// 官方示例和字段表中的有效期分别为字符串和数字。无法确认时只用一次。
	if seconds, err := reply.Expires.Int64(); err == nil && seconds > 60 && seconds <= 7200 {
		q.key, q.token = key, reply.Token
		q.refreshAt = now.Add(time.Duration(seconds-60) * time.Second)
	}
	return reply.Token, nil
}

func (q *qqClient) send(ctx context.Context, c Config, text string) error {
	token, err := q.accessToken(ctx, c)
	if err != nil {
		return err
	}
	path := "/v2/groups/"
	if c.Target == "c2c" {
		path = "/v2/users/"
	}
	reply, err := q.request(ctx, http.MethodPost, path+c.OpenID+"/messages", token, map[string]any{
		"msg_type": 0, "content": hookText("", text),
	})
	if err == nil && strings.TrimSpace(reply.ID) == "" {
		err = errors.New("QQ 机器人未返回消息 ID")
	}
	if err != nil {
		// 交给提醒队列重试，避免在回执不确定时立即重复发送。
		q.mu.Lock()
		if q.token == token {
			q.token, q.refreshAt = "", time.Time{}
		}
		q.mu.Unlock()
	}
	return err
}
