package reminders

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"daybook/backend/internal/notify"
)

// 只测试已保存的单个渠道。请求结束即释放，不进入正式提醒队列。
func (a *Service) testChannel(ctx context.Context, kind string, revision *string) (int, string) {
	if _, busy := a.pendingTests.LoadOrStore(kind, struct{}{}); busy {
		return http.StatusConflict, "该渠道正在发送测试消息，请稍候"
	}
	defer a.pendingTests.Delete(kind)

	var raw, current string
	err := a.DB.QueryRowContext(ctx, "SELECT config, COALESCE((SELECT value FROM prefs WHERE key=?),'') FROM channels WHERE kind=?", revisionPrefix+kind, kind).Scan(&raw, &current)
	if errors.Is(err, sql.ErrNoRows) {
		return http.StatusBadRequest, "请先配置并保存该通知渠道"
	}
	if err != nil {
		return http.StatusInternalServerError, "无法读取通知配置，请稍后重试"
	}
	if revision != nil && *revision != current {
		return http.StatusConflict, errSettingsChanged.Error()
	}
	config, err := a.channelConfig(kind, raw)
	if err != nil || notify.Validate(kind, config) != nil {
		return http.StatusBadRequest, "无法使用已保存的凭据，请在原电脑账户下重新配置"
	}

	return a.sendTest(ctx, kind, config)
}

func (a *Service) sendTest(ctx context.Context, kind string, config notify.Config) (int, string) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if a.testSender == nil {
		return http.StatusServiceUnavailable, "通知服务暂不可用，请稍后重试"
	}
	err := a.testSender(ctx, kind, config, notify.TestMessage)
	if err == nil {
		return http.StatusOK, ""
	}
	// 网络错误可能包含完整地址或凭据，不将其原文返回页面。
	if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
		return http.StatusGatewayTimeout, "测试超时，未确认是否送达，请先检查接收端"
	}
	return http.StatusBadGateway, deliveryFailure(kind, err)
}

// 测试和定时投递共用脱敏规则，禁止透传底层错误原文。
func deliveryFailure(kind string, err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "请求超时，未确认是否送达，请先检查接收端"
	}
	switch kind {
	case "qq":
		if reason := notify.QQFailureReason(err); reason != "" {
			return reason
		}
		return "未收到 QQ 消息回执，请检查网络、机器人凭据、目标 OpenID 和主动发送权限"
	case "email":
		return "邮件提交未获确认，请检查 SMTP 地址、端口、授权码和收件人"
	case "wechat":
		return "微信未确认投递，请检查连接并向助手发一条消息"
	default:
		return "未收到机器人成功回执，请检查网络、Webhook 地址、关键词和安全设置"
	}
}
