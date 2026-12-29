package tasks

import (
	"context"
	"database/sql"
	"slices"
	"time"
)

// CalendarHabit 只投影当前目标，不带说明、历史、备注或健康测量明细。
type CalendarHabit struct {
	ReminderTimes []string         `json:"-"`
	Today         string           `json:"today"`
	DayEnd        int64            `json:"dayEnd"`
	Day           calendarHabitDay `json:"day"`
	Link          *calendarLink    `json:"link,omitempty"`
}

type calendarHabitDay struct {
	Date       string    `json:"date"`
	Planned    bool      `json:"planned"`
	Goal       habitGoal `json:"goal"`
	Step       float64   `json:"step"`
	Daily      float64   `json:"daily"`
	Progress   float64   `json:"progress"`
	Recorded   bool      `json:"recorded"`
	State      string    `json:"state"`
	Done       bool      `json:"done"`
	PeriodDone bool      `json:"periodDone"`
}

type calendarLink struct {
	Metric string `json:"metric"`
	Mode   string `json:"mode"`
}

// CanCheckIn 对应习惯首页的快捷动作。补录和需要测量的关联走详情。
func (c CalendarHabit) CanCheckIn() bool {
	d, g := c.Day, c.Day.Goal
	if !d.Planned || d.Date != c.Today {
		return false
	}
	if g.limited() {
		return !d.Recorded && c.Link == nil
	}
	if c.Link != nil {
		return c.Link.Mode == "sum" && c.Link.Metric != "sleep" && c.Link.Metric != "distance" && c.Link.Metric != "kcal"
	}
	binary := g.RecordType == "boolean" || g.RecordType == "" && g.Kind == "daily" && g.Target == 1
	return !binary || !d.Recorded || d.Daily == 0
}

type CalendarHabitSnapshot struct {
	list               []*habit
	links              map[int64]*calendarLink
	from, until, today string
	dayEnd             int64
	forPlan            bool
}

// 只取与窗口相交的完整周。计算周进度时使用个人今天截断，日期标签不随显示时区偏移。
func ReadCalendarHabits(ctx context.Context, tx *sql.Tx, from, until string, now time.Time) (CalendarHabitSnapshot, error) {
	return readCalendarHabits(ctx, tx, from, until, now, false)
}

// ReadCalendarHabitPlan 只为本机推荐排程附加提醒时刻，不读取健康关联详情。
// now 及返回的星期、日期、时刻都以习惯个人时区为准。
func ReadCalendarHabitPlan(ctx context.Context, tx *sql.Tx, from, until string, now time.Time) (CalendarHabitSnapshot, error) {
	return readCalendarHabits(ctx, tx, from, until, now, true)
}

func readCalendarHabits(ctx context.Context, tx *sql.Tx, from, until string, now time.Time, reminders bool) (CalendarHabitSnapshot, error) {
	s := CalendarHabitSnapshot{from: from, until: until, today: habitISO(now), forPlan: reminders}
	if !ValidDate(from) || !validUntil(until) || from >= until {
		return s, ErrInvalid
	}
	week := habitEntryRange{
		first: habitISO(habitMonday(habitDate(from))),
		last:  habitISO(habitMonday(habitDate(until).AddDate(0, 0, -1)).AddDate(0, 0, 6)),
	}
	var err error
	if err = ctx.Err(); err != nil {
		return s, err
	}
	s.list, err = readHabitData(tx, 0, habitRead{today: s.today, periods: []habitEntryRange{week}, calendarReminders: reminders})
	if err != nil || reminders || len(s.list) == 0 || s.today < from || s.today >= until {
		return s, err
	}
	period, err := Days(now, now.Location(), 0, 1)
	if err != nil {
		return s, err
	}
	s.dayEnd = period.End.Unix()
	rows, err := tx.QueryContext(ctx, `SELECT record_id,metric,mode FROM habit_health_links
 WHERE valid_from<=?1 AND (valid_until IS NULL OR valid_until>?1)`, s.today)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	s.links = make(map[int64]*calendarLink)
	for rows.Next() {
		var id int64
		var link calendarLink
		if err := rows.Scan(&id, &link.Metric, &link.Mode); err != nil {
			return s, err
		}
		s.links[id] = &link
	}
	return s, rows.Err()
}

// Visit 在读事务释放后展开。调用方可在达到全局结果上限时中断。
func (s CalendarHabitSnapshot) Visit(ctx context.Context, add func(id, version int64, name, color string, item CalendarHabit) error) error {
	start, end := habitDate(s.from), habitDate(s.until)
	for _, h := range s.list {
		if err := ctx.Err(); err != nil {
			return err
		}
		if h.Archived || h.StartDate >= s.until || h.EndDate != "" && h.EndDate < s.from {
			continue
		}
		for cursor := start; cursor.Before(end); cursor = cursor.AddDate(0, 0, 1) {
			date := habitISO(cursor)
			c, ok := s.day(h, date)
			if !ok {
				continue
			}
			if err := add(h.ID, h.Version, h.Name, h.Color, c); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

func (s CalendarHabitSnapshot) day(h *habit, date string) (CalendarHabit, bool) {
	d := h.day(date)
	// day 对未来日优先返回 future，需另查星期、暂停和结束日。
	if d.State == "future" {
		if !h.planned(date, d.Goal) || h.entries[date].skipped {
			return CalendarHabit{}, false
		}
		d.Amount, d.Recorded = 0, false
	} else if !d.Planned {
		return CalendarHabit{}, false
	}
	c := CalendarHabit{Today: s.today, Day: calendarHabitDay{
		Date: date, Planned: d.Planned, Goal: d.Goal, Step: d.Step, Daily: d.Amount,
		Progress: d.Progress, Recorded: d.Recorded, State: d.State, Done: d.Done, PeriodDone: d.PeriodDone,
	}}
	if date == s.today {
		c.DayEnd, c.Link = s.dayEnd, s.links[h.ID]
	}
	if s.forPlan {
		if d.Done || d.PeriodDone {
			return c, false
		}
		day := habitDate(date)
		// future 不回显进度，但本周已达标的周目标无需继续留出提醒时间。
		if d.Goal.Kind == "weekly" {
			progress, recorded := h.weeks[habitISO(habitMonday(day))]
			if d.Goal.met(progress, recorded) {
				return c, false
			}
		}
		for _, r := range h.Reminders {
			if len(r.Weekdays) > 0 && !slices.Contains(r.Weekdays, habitWeekday(day)) {
				continue
			}
			if !slices.Contains(c.ReminderTimes, r.Time) {
				c.ReminderTimes = append(c.ReminderTimes, r.Time)
			}
		}
	}
	return c, true
}
