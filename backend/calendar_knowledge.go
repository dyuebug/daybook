package backend

import (
	"context"
	"database/sql"
	"encoding/json"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/knowledge"
)

// 按照日历命令相同的 struct 解码规则识别大小写变体，并拒绝重复的鉴权字段。
type relationField struct {
	value string
	seen  bool
}

func (f *relationField) UnmarshalJSON(data []byte) error {
	if f.seen {
		return calendar.ErrInvalid
	}
	f.seen = true
	return json.Unmarshal(data, &f.value)
}

func calendarKnowledgeTarget(raw []byte) (string, error) {
	var r struct {
		Kind           relationField `json:"kind"`
		TargetInstance relationField `json:"targetInstance"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return "", calendar.ErrInvalid
	}
	if r.Kind.value != "knowledge" {
		return "", nil
	}
	if r.TargetInstance.value == "" {
		return "", calendar.ErrInvalid
	}
	return r.TargetInstance.value, nil
}

type calendarKnowledge struct {
	BookID     string `json:"bookId"`
	InstanceID string `json:"instanceId"`
}

func readCalendarKnowledge(ctx context.Context, tx *sql.Tx, f calendarFilter) (calendarProjection, error) {
	days, err := knowledge.ReadCalendarDaily(ctx, tx, f.window.From, f.window.Until, f.density)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, limit int) ([]calendarItem, error) {
		if len(days) > limit {
			return nil, calendar.ErrLimit
		}
		items := make([]calendarItem, 0, len(days))
		for _, d := range days {
			items = append(items, calendarItem{
				Key: "knowledge:" + d.ID + ":" + d.Day, Source: "knowledge", SourceID: d.ID, OccurrenceID: d.Day,
				StartDate: d.Day, day: d.Day, AllDay: true, TimeKind: "business", Title: d.Title, Icon: "book-open", Version: d.Revision,
				Knowledge:  &calendarKnowledge{BookID: d.BookID, InstanceID: d.InstanceID},
				Navigation: calendarNavigation{"knowledge", d.ID}, Capabilities: calendarCapabilities{View: true, OpenSource: true},
			})
		}
		return items, ctx.Err()
	}, nil
}
