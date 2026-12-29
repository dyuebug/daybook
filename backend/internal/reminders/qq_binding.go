package reminders

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"time"

	"daybook/backend/internal/notify"
	"daybook/backend/internal/webapi"
)

type qqBinder func(context.Context, notify.Config, func(string) error) (string, error)

// 绑定只返回已测试的目标，确认接收后由原设置接口加密保存。
func (a *Service) qqBinding(w http.ResponseWriter, r *http.Request) {
	var input struct {
		AppID, Secret, Target string
		Assistant             bool
		Instance              *string
	}
	if err := webapi.Decode(w, r, &input); err != nil {
		webapi.Fail(w, 400, err.Error())
		return
	}
	if !checkInstance(w, a.DB, input.Instance) || !a.reserveQQ(w) {
		return
	}
	defer a.pendingTests.Delete("qq")
	c := notify.Config{AppID: input.AppID, Secret: input.Secret, Target: input.Target}
	if input.Assistant {
		if input.Target != "c2c" {
			webapi.Fail(w, 400, "QQ 助手当前仅支持绑定私聊，避免群成员访问个人日程")
			return
		}
		if input.AppID != "" || input.Secret != "" {
			webapi.Fail(w, 400, "使用日序小助手时无需提供凭据")
			return
		}
		bot, err := a.loadQQAssistant()
		if err != nil {
			webapi.Fail(w, 400, err.Error())
			return
		}
		c.AppID, c.Secret = bot.AppID, bot.Secret
	}
	if err := notify.ValidateQQBinding(c); err != nil {
		webapi.Fail(w, 400, err.Error())
		return
	}
	if a.bindQQ == nil || a.testSender == nil {
		webapi.Fail(w, 503, "QQ 绑定服务暂不可用")
		return
	}
	a.qqPending = qqConfirmation{}
	// 单独放宽绑定流的写入期限，断开浏览器连接会取消网关等待。
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(3 * time.Minute))
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	enc := json.NewEncoder(w)
	ctx := r.Context()
	id, err := a.bindQQ(ctx, c, func(code string) error {
		if err := enc.Encode(map[string]string{"code": code}); err != nil {
			return err
		}
		return rc.Flush()
	})
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		// 绑定层只返回固定文案和数字状态码，不透传网络错误和事件。
		webapi.Reply(w, map[string]string{"error": err.Error()})
		return
	}
	c.OpenID = id
	if notify.Validate("qq", c) != nil {
		webapi.Reply(w, map[string]string{"error": "未获得有效的 QQ 目标，请重新绑定"})
		return
	}
	if status, msg := a.sendTest(ctx, "qq", c); status != http.StatusOK {
		webapi.Reply(w, map[string]string{"error": msg})
		return
	}
	if input.Assistant {
		if ctx.Err() != nil {
			return
		}
		c.Secret = ""
		a.qqPending = qqConfirmation{ticket: rand.Text(), expires: time.Now().Add(5 * time.Minute), target: c}
		webapi.Reply(w, map[string]string{"ticket": a.qqPending.ticket})
		return
	}
	webapi.Reply(w, map[string]string{"openID": id})
}
