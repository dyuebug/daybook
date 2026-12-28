package tasks

import (
	"database/sql"
	"time"

	"daybook/backend/internal/storage"
)

// 首页日格只下发作图所需信息。具体备注、目标版本和原始事件按所选日期读取。
type habitHeatCell struct {
	Date       string  `json:"date"`
	State      string  `json:"state"`
	Amount     float64 `json:"amount"`
	Completion float64 `json:"completion"`
	Recorded   bool    `json:"recorded"`
	Unit       string  `json:"unit"`
}

type habitHomeCard struct {
	Streak      int             `json:"streak"`
	StreakUnit  string          `json:"streakUnit"`
	Link        *habitLink      `json:"link,omitempty"`
	LastEventID int64           `json:"lastEventId"`
	Days        []habitHeatCell `json:"days"`
}

type habitHomeHealth struct {
	Hidden     []string `json:"hidden"`
	Water      *float64 `json:"water"`
	Steps      *float64 `json:"steps"`
	Sport      *float64 `json:"sport"`
	Sleep      *float64 `json:"sleep"`
	Weight     *float64 `json:"weight"`
	Mood       *int     `json:"mood"`
	MoodMetric string   `json:"moodMetric"`
	WaterGoal  int      `json:"waterGoal"`
}

type habitHome struct {
	habitScore
	Remaining int                      `json:"remaining"`
	Rate      *int                     `json:"rate"`
	Hour      int                      `json:"hour"`
	Clock     string                   `json:"clock"`
	DayEnd    int64                    `json:"dayEnd"`
	Health    habitHomeHealth          `json:"health"`
	Cards     map[int64]*habitHomeCard `json:"cards"`
}

// 仅取所选自然日。SUM 的 NULL 表示无记录，不能与明确记录 0 步混用。
// 睡眠已按醒来日入账，称重和心情取当日最后一笔，排序沿用健康原件查询规则。
const habitHomeHealthSQL = `SELECT
 sum(r.amount) FILTER (WHERE d.metric='water'),
 sum(r.amount) FILTER (WHERE d.metric='steps'),
 sum(r.amount) FILTER (WHERE d.metric='sport'),
 sum(r.amount) FILTER (WHERE d.metric='sleep'),
 (SELECT r.amount FROM records r JOIN health_details d ON d.record_id=r.id
 JOIN health_metrics m ON m.code=d.metric AND m.hidden=0
 WHERE r.date=?1 AND r.kind='weight' AND d.metric='weight' AND d.deleted_at IS NULL
 ORDER BY ` + storage.HealthOrderTimeSQL + ` DESC,r.time DESC,r.id DESC LIMIT 1),
 (SELECT CAST(r.amount AS INTEGER) FROM records r JOIN health_details d ON d.record_id=r.id
 JOIN health_metrics m ON m.code=d.metric AND m.hidden=0
 WHERE r.date=?1 AND r.kind='health' AND d.metric=` + storage.MoodMetricSQL + ` AND d.deleted_at IS NULL
 ORDER BY ` + storage.HealthOrderTimeSQL + ` DESC,r.time DESC,r.id DESC LIMIT 1),
 ` + storage.MoodMetricSQL + `,
 (SELECT value FROM prefs WHERE key='goal')
 FROM records r JOIN health_details d ON d.record_id=r.id
 JOIN health_metrics m ON m.code=d.metric AND m.hidden=0
 WHERE r.date=?1 AND d.deleted_at IS NULL AND d.metric IN ('water','steps','sport','sleep')`

// 反向查找最后一笔未撤销事件，按 habit_events_day 的习惯 / 日期 / ID 顺序定位。
const habitHomeCardsSQL = `SELECT h.record_id,
 coalesce((SELECT e.id FROM habit_events e WHERE e.record_id=h.record_id AND e.date=?1
 AND e.revoked_at IS NULL ORDER BY e.id DESC LIMIT 1),0),
 coalesce(l.metric,''),coalesce(l.mode,''),coalesce(l.valid_from,''),coalesce(l.valid_until,'')
 FROM habit_meta h LEFT JOIN habit_health_links l ON l.record_id=h.record_id
 AND l.valid_from<=?1 AND (l.valid_until IS NULL OR l.valid_until>?1)
 WHERE h.deleted_at IS NULL`

func readHabitHome(tx *sql.Tx, date string, now time.Time) (*habitHome, error) {
	out := &habitHome{Hour: now.Hour(), Clock: now.Format("15:04"), Cards: make(map[int64]*habitHomeCard)}
	// 午夜跳时或重复时，与计时器共用自然日边界。
	period, err := Days(now, now.Location(), 0, 1)
	if err != nil {
		return nil, err
	}
	out.DayEnd = period.End.Unix()
	h := &out.Health
	hidden, err := storage.Query(tx, "SELECT code FROM health_metrics WHERE hidden=1 ORDER BY code", func(rows *sql.Rows, code *string) error {
		return rows.Scan(code)
	})
	if err != nil {
		return nil, err
	}
	h.Hidden = hidden
	if err := tx.QueryRow(habitHomeHealthSQL, date).Scan(&h.Water, &h.Steps, &h.Sport, &h.Sleep, &h.Weight, &h.Mood, &h.MoodMetric, &h.WaterGoal); err != nil {
		return nil, err
	}
	rows, err := tx.Query(habitHomeCardsSQL, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var card habitHomeCard
		var l habitLink
		if err = rows.Scan(&id, &card.LastEventID, &l.Metric, &l.Mode, &l.From, &l.Until); err != nil {
			return nil, err
		}
		if l.Metric != "" {
			card.Link = &l
		}
		out.Cards[id] = &card
	}
	return out, rows.Err()
}

func (home *habitHome) populate(result habitResult) {
	const weeks = 24
	var dates [weeks * 7]string
	monday := habitMonday(habitDate(result.Date)).AddDate(0, 0, -(weeks-1)*7)
	for i := range dates {
		dates[i] = habitISO(monday.AddDate(0, 0, i))
	}
	// 过滤分类时只返回本次列表的卡片。归档仍可查图表，但退出当日分母。
	all := home.Cards
	home.Cards = make(map[int64]*habitHomeCard, len(result.Items))
	for _, h := range result.Items {
		if !h.Archived && h.Day.Planned {
			home.add(h.Day.Done)
		}
		card := all[h.ID]
		home.Cards[h.ID] = card
		if h.Stats != nil {
			card.Streak, card.StreakUnit = h.Stats.Streak, h.Stats.StreakUnit
		} else {
			stats := h.stats(result.Date, result.Today)
			card.Streak, card.StreakUnit = stats.Streak, stats.StreakUnit
		}
		card.Days = make([]habitHeatCell, 0, len(dates))
		for _, date := range dates {
			d := h.day(date)
			card.Days = append(card.Days, habitHeatCell{Date: date, State: d.State, Amount: d.Amount, Completion: d.Completion, Recorded: d.Recorded, Unit: d.Goal.Unit})
		}
	}
	home.Remaining = home.Planned - home.Done
	if home.Planned > 0 {
		rate := (100*home.Done + home.Planned/2) / home.Planned
		home.Rate = &rate
	}
}
