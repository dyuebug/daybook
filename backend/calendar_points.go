package backend

import (
	"context"
	"database/sql"
	"encoding/json"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/countdate"
	"daybook/backend/internal/finance"
	"daybook/backend/internal/records"
	"daybook/backend/internal/tasks"
)

// 沿用旧日历的业务日标记。截止、目标和记录日期都没有占用时长。
type calendarPointQuery struct {
	prefix, day, fields, from string
	args                      []any
}

func pointQuery(tx *sql.Tx, f calendarFilter, source string) (calendarPointQuery, error) {
	q := calendarPointQuery{day: "r.date", args: []any{f.window.From, f.window.Until}}
	switch source {
	case "note":
		q.fields = `r.id,r.kind,coalesce(nullif(r.title,''),'未命名备忘录'),'',0,coalesce(m.version,0),'business'`
		q.from = ` FROM records r LEFT JOIN note_meta m ON m.record_id=r.id WHERE r.kind='note'`
	case "finance":
		if !finance.Ready(tx) {
			return q, errLayerUnavailable
		}
		q.day = "r.day"
		q.fields = `r.id,CASE WHEN r.kind IN ('income','collect') THEN 'income' ELSE 'expense' END,'',r.clock,0,r.version,'business'`
		q.from = ` FROM finance_transactions r WHERE r.book=1 AND r.deleted=0 AND (r.stats OR r.fee>0 OR r.interest>0)`
	case "habit":
		// 仅供年视图计数，范围视图按习惯域的完整目标周期展开。
		if f.density == nil {
			return q, calendar.ErrInvalid
		}
		q.prefix = `WITH RECURSIVE days(d) AS (SELECT ?1 UNION ALL SELECT date(d,'+1 day') FROM days WHERE date(d,'+1 day')<?2) `
		q.day = "d"
		q.from = ` FROM days JOIN records r ON r.kind='habit' AND r.date<=d JOIN habit_meta m ON m.record_id=r.id
 WHERE m.archived_at IS NULL AND ` + tasks.HabitScheduledSQL("r.id", "d")
		return q, nil
	default:
		return q, calendar.ErrInvalid
	}
	q.from += " AND " + q.day + ">=?1 AND " + q.day + "<?2"
	return q, nil
}

func readCalendarPoints(source string) calendarSource {
	return func(ctx context.Context, tx *sql.Tx, f calendarFilter) (calendarProjection, error) {
		q, err := pointQuery(tx, f, source)
		if err != nil {
			return nil, err
		}
		query := q.prefix + "SELECT " + q.day + "," + q.fields + q.from + " LIMIT 10001"
		if f.density != nil {
			// 年视图直接在库内分日聚合，不取标题、完成明细或逐条版本。
			query = q.prefix + "SELECT " + q.day + ",count(*)" + q.from + " GROUP BY " + q.day
		}
		rows, err := tx.QueryContext(ctx, query, q.args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var items []calendarItem
		for rows.Next() {
			if f.density != nil {
				var day string
				var count int
				if err = rows.Scan(&day, &count); err != nil {
					return nil, err
				}
				f.density[day] += count
				continue
			}
			if len(items) >= 10000 {
				return nil, calendar.ErrLimit
			}
			item, err := scanCalendarPoint(rows, source)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, limit int) ([]calendarItem, error) {
			if len(items) > limit {
				return nil, calendar.ErrLimit
			}
			return items, ctx.Err()
		}, nil
	}
}

func scanCalendarPoint(rows *sql.Rows, source string) (calendarItem, error) {
	var item calendarItem
	var kind string
	var done bool
	if err := rows.Scan(&item.StartDate, &item.SourceID, &kind, &item.Title, &item.Clock, &done, &item.Version, &item.TimeKind); err != nil {
		return item, err
	}
	item.Source, item.AllDay, item.Icon, item.day = source, true, kind, item.StartDate
	item.OccurrenceID = item.TimeKind
	item.Key = source + ":" + item.SourceID + ":" + item.OccurrenceID
	item.Navigation = calendarNavigation{kind, item.SourceID}
	item.Capabilities = calendarCapabilities{View: true, OpenSource: true}
	if source == "finance" {
		item.Title = records.PublicTitle(kind, "", "")
	}
	return item, nil
}

type countdownDisplay struct {
	RepeatType string `json:"repeatType"`
	Milestone  string `json:"milestone,omitempty"`
}

type calendarCountdown struct {
	milestones                             records.MilestoneOptions
	id, title, anchor, repeat, icon, color string
	interval                               int64
}

func readCalendarCountdowns(ctx context.Context, tx *sql.Tx, f calendarFilter) (calendarProjection, error) {
	display := `r.title,m.icon,m.color,CASE WHEN coalesce((SELECT value FROM prefs WHERE key='` + records.MilestoneSwitch + `'),'1')='1'
 THEN (SELECT value FROM prefs WHERE key='` + records.MilestonePrefix + `'||r.id) END`
	if f.density != nil {
		display = "'','','',NULL"
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.id,r.date,m.repeat_type,m.repeat_interval,`+display+`
 FROM records r JOIN countdown_meta m ON m.record_id=r.id WHERE r.kind='count' AND m.archived=0
 AND r.date<?2 AND (m.repeat_type!='none' OR r.date>=?1) LIMIT 10001`, f.window.From, f.window.Until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var counts []calendarCountdown
	for rows.Next() {
		if len(counts) >= 10000 {
			return nil, calendar.ErrLimit
		}
		var c calendarCountdown
		var raw []byte
		if err = rows.Scan(&c.id, &c.anchor, &c.repeat, &c.interval, &c.title, &c.icon, &c.color, &raw); err != nil {
			return nil, err
		}
		if len(raw) > 0 && (json.Unmarshal(raw, &c.milestones) != nil || c.milestones.Validate() != nil) {
			c.milestones = records.MilestoneOptions{}
		}
		counts = append(counts, c)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return func(ctx context.Context, limit int) ([]calendarItem, error) {
		var items []calendarItem
		days := f.window.Days()
		for _, c := range counts {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			candidates := days
			if c.repeat == "none" {
				// 单次事件的锚点已在 SQL 中按窗口过滤。
				candidates = []calendar.Window{{From: c.anchor}}
			}
			for _, d := range candidates {
				// 只投影发生日，不把提前提醒或里程碑算作事件。
				if !countdate.Due(c.anchor, d.From, c.repeat, c.interval, 0) {
					continue
				}
				if f.density != nil {
					f.density[d.From]++
					continue
				}
				if len(items) >= limit {
					return nil, calendar.ErrLimit
				}
				display := countdownDisplay{RepeatType: c.repeat}
				if opts := c.milestones; opts.Enabled {
					display.Milestone = countdate.Milestone(c.anchor, d.From, opts.Mode, opts.Days, opts.Annual)
				}
				items = append(items, calendarItem{
					Countdown: &display,
					Key:       "count:" + c.id + ":" + d.From, Source: "count", SourceID: c.id, OccurrenceID: d.From, Title: c.title,
					StartDate: d.From, day: d.From, AllDay: true, Recurring: c.repeat != "none", Color: c.color, Icon: c.icon, TimeKind: "target",
					Capabilities: calendarCapabilities{View: true, OpenSource: true}, Navigation: calendarNavigation{"count", c.id},
				})
			}
		}
		return items, nil
	}, nil
}
