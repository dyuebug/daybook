package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"unicode/utf8"
)

var httpClient = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func signature(key, data string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(data))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func hookText(keyword, text string) string {
	if keyword != "" {
		text = keyword + " " + text
	}
	const limit = 2048
	if len(text) <= limit {
		return text
	}
	n := limit - len("…")
	for !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n] + "…"
}

func hookPayload(kind string, c Config, text string, now time.Time) (string, []byte) {
	addr := c.URL
	payload := map[string]any{"msgtype": "text", "text": map[string]string{"content": hookText(c.Keyword, text)}}
	if kind == "feishu" {
		payload = map[string]any{"msg_type": "text", "content": map[string]string{"text": hookText(c.Keyword, text)}}
		if c.Secret != "" {
			ts := strconv.FormatInt(now.Unix(), 10)
			payload["timestamp"] = ts
			payload["sign"] = signature(ts+"\n"+c.Secret, "")
		}
	} else if kind == "dingtalk" && c.Secret != "" {
		ts := strconv.FormatInt(now.UnixMilli(), 10)
		sign := signature(c.Secret, ts+"\n"+c.Secret)
		addr += "&timestamp=" + ts + "&sign=" + url.QueryEscape(sign)
	}
	data, _ := json.Marshal(payload)
	return addr, data
}

func postHook(ctx context.Context, kind string, c Config, text string, now time.Time, client *http.Client) error {
	addr, data := hookPayload(kind, c, text, now)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, addr, bytes.NewReader(data))
	if err != nil {
		return errors.New("无法创建 Webhook 请求")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := client.Do(req)
	if err != nil {
		// net/http 的原始错误可能包含完整 URL。
		return errors.New("Webhook 连接失败或超时")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Webhook HTTP 状态码 %d", resp.StatusCode)
	}
	var result struct {
		Code    *int `json:"code"`
		Errcode *int `json:"errcode"`
		Status  *int `json:"StatusCode"`
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(body) > 65536 || json.Unmarshal(body, &result) != nil {
		return errors.New("无法读取机器人响应")
	}
	code := result.Errcode
	if kind == "feishu" {
		code = result.Code
		if code == nil {
			code = result.Status
		}
	}
	if code == nil {
		return errors.New("机器人未返回业务状态码")
	}
	if *code != 0 {
		return fmt.Errorf("机器人拒绝了消息，错误码 %d", *code)
	}
	return nil
}
