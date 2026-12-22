package backend

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"daybook/backend/internal/notify"
)

type qqBinder func(context.Context, notify.Config, func(string) error) (string, error)

// 绑定只返回已测试的目标，确认接收后由原设置接口加密保存。
func (a *App) qqBinding(w http.ResponseWriter, r *http.Request) {
	if !a.local {
		fail(w, 403, "请在电脑端管理设置")
		return
	}
	var input struct{ AppID, Secret, Target string }
	if err := decode(w, r, &input); err != nil {
		fail(w, 400, err.Error())
		return
	}
	c := notify.Config{AppID: input.AppID, Secret: input.Secret, Target: input.Target}
	if err := notify.ValidateQQBinding(c); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if a.bindQQ == nil || a.testSender == nil {
		fail(w, 503, "QQ 绑定服务暂不可用")
		return
	}
	if _, busy := a.pendingTests.LoadOrStore("qq", struct{}{}); busy {
		fail(w, 409, "QQ 正在绑定或发送测试消息，请稍候")
		return
	}
	defer a.pendingTests.Delete("qq")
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
		// notify.QQBinding 只返回固定文案，不透传网络错误和事件。
		reply(w, map[string]string{"error": err.Error()})
		return
	}
	c.OpenID = id
	if notify.Validate("qq", c) != nil {
		reply(w, map[string]string{"error": "未获得有效的 QQ 目标，请重新绑定"})
		return
	}
	if status, msg := a.sendTest(ctx, "qq", c); status != http.StatusOK {
		reply(w, map[string]string{"error": msg})
		return
	}
	reply(w, map[string]string{"openID": id})
}
