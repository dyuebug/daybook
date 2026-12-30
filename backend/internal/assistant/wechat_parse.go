package assistant

import (
	"daybook/backend/internal/records"
	"errors"
	"time"
)

// 只解析原有的时间语法，写入统一走计划和权限校验。
func ParseWechatTask(text string, now time.Time, reminder bool) (records.Record, error) {
	if reminder {
		parts := reminderPattern.FindStringSubmatch(text)
		if parts == nil {
			return records.Record{}, errors.New("请核对提醒时间和标题")
		}
		args, err := reminderArgs(parts, now)
		if err != nil {
			return records.Record{}, err
		}
		text = args
	}
	return parseTaskArgs(text, now)
}
func (a *Service) WechatModelRevision() (int64, error) {
	set, err := readModels(a.DB, "")
	if err != nil {
		return 0, err
	}
	return set.Revision, nil
}
