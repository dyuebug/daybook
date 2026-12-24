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
	if err := ValidateQQCredentials(c.AppID, c.Secret); err != nil {
		return err
	}
	if c.Target != "group" && c.Target != "c2c" {
		return errors.New("请选择 QQ 群或 QQ 私聊")
	}
	return nil
}

func ValidateQQCredentials(appID, secret string) error {
	if !qqAppID.MatchString(appID) {
		return errors.New("请填写 QQ 机器人的数字 AppID")
	}
	if secret == "" || len(secret) > 512 || strings.ContainsAny(secret, " \r\n\t") {
		return errors.New("请填写有效的 QQ 机器人 AppSecret")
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
	Status  int         `json:"-"`
	Code    int         `json:"code"`
	ErrCode int         `json:"err_code"`
	Token   string      `json:"access_token"`
	Expires json.Number `json:"expires_in"`
	ID      string      `json:"id"`
}

// qqFailure 只保存固定诊断文案和已有的脱敏错误，不携带响应体或请求地址。
type qqFailure struct {
	cause  error
	reason string
}

func (e *qqFailure) Error() string { return e.cause.Error() }
func (e *qqFailure) Unwrap() error { return e.cause }

// QQFailureReason 仅返回本适配器生成的诊断，不展示调用方包装错误中的文字。
func QQFailureReason(err error) string {
	var failure *qqFailure
	if errors.As(err, &failure) && failure != nil {
		return failure.reason
	}
	return ""
}

func qqRequestFailure(stage string, reply qqReply, err error) error {
	reason := "网络连接失败或超时"
	if reply.Status != 0 {
		reason = fmt.Sprintf("HTTP %d", reply.Status)
		if reply.Code != 0 {
			reason += fmt.Sprintf("，QQ 错误码 %d", reply.Code)
		} else if reply.Status >= 200 && reply.Status < 300 {
			reason += "，无法读取平台响应"
		}
	}
	return &qqFailure{err, stage + "失败 · " + reason}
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
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	valid := err == nil && len(body) <= 65536 && json.Unmarshal(body, &result) == nil
	result.Status = resp.StatusCode
	if result.ErrCode != 0 {
		result.Code = result.ErrCode
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if valid && result.Code != 0 {
			return result, fmt.Errorf("HTTP %d，QQ 错误码 %d", resp.StatusCode, result.Code)
		}
		return result, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if !valid {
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
		return "", qqRequestFailure("QQ 鉴权", reply, err)
	}
	if reply.Token == "" || strings.ContainsAny(reply.Token, " \t\r\n") {
		return "", &qqFailure{errors.New("QQ 机器人未返回有效凭证"), "QQ 鉴权失败 · 未返回有效凭证"}
	}
	// 官方示例和字段表中的有效期分别为字符串和数字。无法确认时只用一次。
	if seconds, err := reply.Expires.Int64(); err == nil && seconds > 60 && seconds <= 7200 {
		q.key, q.token = key, reply.Token
		q.refreshAt = now.Add(time.Duration(seconds-60) * time.Second)
	}
	return reply.Token, nil
}

func (q *qqClient) invalidateToken(token string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.token == token {
		q.token, q.refreshAt = "", time.Time{}
	}
}

func (q *qqClient) send(ctx context.Context, c Config, text string) error {
	return q.sendMessage(ctx, c, text, "")
}

func (q *qqClient) sendMessage(ctx context.Context, c Config, text, id string) error {
	token, err := q.accessToken(ctx, c)
	if err != nil {
		return err
	}
	path := "/v2/groups/"
	if c.Target == "c2c" {
		path = "/v2/users/"
	}
	payload := map[string]any{
		"msg_type": 0, "content": hookText("", text),
	}
	if id != "" {
		payload["msg_id"], payload["msg_seq"] = id, 1
	}
	reply, err := q.request(ctx, http.MethodPost, path+c.OpenID+"/messages", token, payload)
	if err != nil {
		err = qqRequestFailure("QQ 消息发送", reply, err)
	} else if strings.TrimSpace(reply.ID) == "" {
		err = &qqFailure{errors.New("QQ 机器人未返回消息 ID"), "QQ 消息发送未确认 · 未返回消息 ID"}
	}
	if err != nil {
		// 交给提醒队列重试，避免在回执不确定时立即重复发送。
		q.invalidateToken(token)
	}
	return err
}
