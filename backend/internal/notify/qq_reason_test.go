package notify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestQQFailureReason(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		auth                   bool
		status                 int
		body, original, reason string
	}{
		{"authDenied", true, 401, `{"err_code":11253,"message":"private"}`, "HTTP 401，QQ 错误码 11253", "QQ 鉴权失败 · HTTP 401，QQ 错误码 11253"},
		{"invalidToken", true, 200, `{"access_token":"private value"}`, "QQ 机器人未返回有效凭证", "QQ 鉴权失败 · 未返回有效凭证"},
		{"connection", true, 0, "", "QQ 机器人连接失败或超时", "QQ 鉴权失败 · 网络连接失败或超时"},
		{"denied", false, 403, `{"message":"private"}`, "HTTP 403", "QQ 消息发送失败 · HTTP 403"},
		{"platform", false, 200, `{"code":40034105,"id":"private","message":"private"}`, "QQ 机器人错误码 40034105", "QQ 消息发送失败 · HTTP 200，QQ 错误码 40034105"},
		{"badBody", false, 200, "private", "无法读取 QQ 机器人响应", "QQ 消息发送失败 · HTTP 200，无法读取平台响应"},
		{"timeout", false, 0, "", "QQ 机器人连接失败或超时", "QQ 消息发送失败 · 网络连接失败或超时"},
		{"noID", false, 200, `{"message":"private"}`, "QQ 机器人未返回消息 ID", "QQ 消息发送未确认 · 未返回消息 ID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := &qqClient{client: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				if !tc.auth && r.URL.Path == "/app/getAppAccessToken" {
					return qqResponse(200, `{"access_token":"private"}`)
				}
				if tc.status == 0 {
					return nil, fmt.Errorf("private %s: %w", r.URL, context.DeadlineExceeded)
				}
				return qqResponse(tc.status, tc.body)
			})}}
			err := q.send(context.Background(), qqFixture(), "private")
			if err == nil || err.Error() != tc.original {
				t.Fatalf("unexpected original error %v", err)
			}
			if got := QQFailureReason(fmt.Errorf("private: %w", err)); got != tc.reason {
				t.Fatalf("reason %q, want %q", got, tc.reason)
			}
		})
	}
	for _, err := range []error{nil, errors.New("HTTP 403，QQ 错误码 123"), context.DeadlineExceeded} {
		if got := QQFailureReason(err); got != "" {
			t.Fatalf("unexpected diagnostic %q", got)
		}
	}
}
