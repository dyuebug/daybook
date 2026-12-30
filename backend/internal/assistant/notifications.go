package assistant

import (
	"crypto/sha256"
	"fmt"
	"time"
)

// WechatNotice 只传递业务状态和回复异常，绝不返回绑定、会话或计划标识。
type WechatNotice struct {
	Key, State  string
	At          int64
	ReplyFailed bool
}

// WechatNotices 在通知中心取得数据库事务前取快照，避免持有 SQLite 连接等待微信锁。
func (a *Service) WechatNotices(instance string, now time.Time) []WechatNotice {
	w := &a.wx
	w.Lock()
	defer w.Unlock()
	s := w.session
	if instance == "" || instance != s.Instance || w.running == nil || s.Account.UserID == "" || s.Account.Token == "" {
		return nil
	}
	s.prune(now)
	// 历史按新到旧排列。按同秒的原始顺序区分多个合法结果。
	seen := make(map[string]bool)
	out := make([]WechatNotice, 0, len(s.History))
	for i, item := range s.History {
		if i == 0 && w.messageState == "running" && w.messageAt == item.At {
			item.State = "processing"
		}
		if item.PlanID != "" {
			if seen[item.PlanID] && item.pending() {
				continue
			}
			seen[item.PlanID] = true
		}
		ordinal := 0
		for j := i + 1; j < len(s.History) && s.History[j].At == item.At; j++ {
			ordinal++
		}
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%d/%s/%s", s.Account.UserID, item.At, ordinal, item.PlanID, item.State)))
		out = append(out, WechatNotice{Key: fmt.Sprintf("%x", sum[:16]), At: item.At, State: item.State, ReplyFailed: item.Error == "微信回复投递失败，请核对业务记录"})
	}
	return out
}
