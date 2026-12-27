package tasks

import (
	"database/sql"
	"fmt"
	"time"
	_ "time/tzdata"
)

// Schedule 保存个人时区下的日历日期与分钟，不把全天日期转成 UTC 日期。
// 空字符串表示该端点或时刻未指定。事件发生时间另用 Unix 秒保存。
type Schedule struct {
	StartDate string `json:"startDate"`
	StartTime string `json:"startTime"`
	DueDate   string `json:"dueDate"`
	DueTime   string `json:"dueTime"`
	AllDay    bool   `json:"allDay"`
}

func taskZone(name string) (*time.Location, error) {
	loc, err := time.LoadLocation(name)
	if name == "" || err != nil {
		return nil, fmt.Errorf("%w: 任务时区无效", ErrInvalid)
	}
	return loc, nil
}

// Location 也接受当前事务，避免占用唯一连接时再次从 db 查询。
func Location(q reader) (*time.Location, error) {
	var name string
	err := q.QueryRow("SELECT value FROM prefs WHERE key='tasks.timezone'").Scan(&name)
	if err == sql.ErrNoRows {
		return time.Local, nil
	}
	if err != nil {
		return nil, err
	}
	return taskZone(name)
}

// SetTimezone 更改民用排期的解释时区，不改写日期标签和历史时间戳。
func SetTimezone(db *sql.DB, name string) error {
	if _, err := taskZone(name); err != nil {
		return err
	}
	_, err := transaction(db, func(tx *sql.Tx) (int, error) {
		// 旧库可能只有 prefs。先建立默认值，确保初次设置也经过改区触发器。
		if _, err := tx.Exec(`INSERT INTO prefs(key,value) VALUES('tasks.timezone','Local')
			ON CONFLICT(key) DO NOTHING`); err != nil {
			return 0, err
		}
		res, err := tx.Exec("UPDATE prefs SET value=? WHERE key='tasks.timezone' AND value<>?", name, name)
		if err != nil {
			return 0, err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return 0, err
		}
		return 0, pauseInvalidAlerts(tx)
	})
	return err
}

func ValidDate(day string) bool {
	t, err := time.Parse(time.DateOnly, day)
	return err == nil && t.Year() >= 1900 && t.Year() <= 9998
}

const lastRangeEnd = "9999-01-01"

func validUntil(day string) bool {
	return day == lastRangeEnd || ValidDate(day)
}

// 回拨时同一个钟面时刻有两个瞬间。即使解析器选中了第二个，也统一取第一次。
func firstOccurrence(t time.Time) time.Time {
	change, _ := t.ZoneBounds()
	if !change.IsZero() {
		_, previous := change.Add(-time.Second).Zone()
		_, current := t.Zone()
		if previous > current {
			earlier := t.Add(-time.Duration(previous-current) * time.Second)
			if earlier.Before(change) {
				return earlier
			}
		}
	}
	return t
}

// TimePoint 把具体排期解析为唯一瞬间，供提醒与日历订阅共用。
func TimePoint(day, clock string, loc *time.Location) (time.Time, error) {
	if day == "" || clock == "" {
		return time.Time{}, ErrInvalid
	}
	return endpoint(day, clock, loc)
}

func endpoint(day, clock string, loc *time.Location) (time.Time, error) {
	if day == "" && clock == "" {
		return time.Time{}, nil
	}
	if loc == nil || !ValidDate(day) {
		return time.Time{}, fmt.Errorf("%w: 任务日期无效", ErrInvalid)
	}
	if clock == "" {
		return time.Time{}, nil
	}
	const layout = "2006-01-02 15:04"
	wall := day + " " + clock
	value, err := time.ParseInLocation(layout, wall, loc)
	if err != nil || value.Format(layout) != wall {
		return time.Time{}, fmt.Errorf("%w: 任务时间无效或在当前时区不存在", ErrInvalid)
	}
	return firstOccurrence(value), nil
}

// Normalize 仅日期的开始、截止端点分别表示当天开始、当天结束。
func (s *Schedule) Normalize(loc *time.Location) error {
	if _, err := endpoint(s.StartDate, s.StartTime, loc); err != nil {
		return err
	}
	if _, err := endpoint(s.DueDate, s.DueTime, loc); err != nil {
		return err
	}
	if s.StartDate != "" && s.DueDate != "" {
		if s.StartDate > s.DueDate || (s.StartDate == s.DueDate && s.DueTime != "" && s.StartTime > s.DueTime) {
			return fmt.Errorf("%w: 截止时间不能早于开始时间", ErrInvalid)
		}
	}
	s.AllDay = (s.StartDate != "" || s.DueDate != "") && s.StartTime == "" && s.DueTime == ""
	return nil
}

func (s Schedule) Legacy() (string, string) {
	if s.DueDate != "" {
		return s.DueDate, s.DueTime
	}
	return s.StartDate, s.StartTime
}

// IsOverdue 只判定截止边界，任务状态与删除、归档过滤由调用方处理。
func (s Schedule) IsOverdue(now time.Time, loc *time.Location) (bool, error) {
	due, err := endpoint(s.DueDate, s.DueTime, loc)
	if err != nil || s.DueDate == "" {
		return false, err
	}
	if s.DueTime == "" {
		return now.In(loc).Format(time.DateOnly) > s.DueDate, nil
	}
	return now.After(due), nil
}

// DateRange 使用左闭右开区间。按日期查询取本地日期，按事件查询取 Unix 秒。
type DateRange struct {
	Start, End time.Time
}

func dayStart(day time.Time, loc *time.Location) time.Time {
	y, m, d := day.Date()
	t := time.Date(y, m, d, 0, 0, 0, 0, loc)
	// 少数时区在午夜跳时，取跳变后第一个有效瞬间。
	if t.Hour() != 0 || t.Minute() != 0 || t.Second() != 0 || t.Day() != d {
		before, after := t.ZoneBounds()
		if t.Format(time.DateOnly) < day.Format(time.DateOnly) {
			return after
		}
		return before
	}
	return firstOccurrence(t)
}

// CalendarRange 接收自然日起点和不包含的终点。允许 9999-01-01 作为上界。
func CalendarRange(from, until string, loc *time.Location) (DateRange, error) {
	start, e1 := time.Parse(time.DateOnly, from)
	end, e2 := time.Parse(time.DateOnly, until)
	if e1 != nil || e2 != nil || loc == nil || !start.Before(end) || start.Year() < 1900 || until > lastRangeEnd {
		return DateRange{}, fmt.Errorf("%w: 日期范围无效", ErrInvalid)
	}
	return DateRange{dayStart(start, loc), dayStart(end, loc)}, nil
}

// Days 的 (offset,count) 取 (0,1)、(1,1)、(0,7) 分别为今天、明天、最近七天。
func Days(now time.Time, loc *time.Location, offset, count int) (DateRange, error) {
	if loc == nil || count < 1 {
		return DateRange{}, fmt.Errorf("%w: 天数或时区无效", ErrInvalid)
	}
	y, m, d := now.In(loc).Date()
	// 仅用 UTC 做公历日期运算，避免把夏令时切换日固定为 24 小时。
	first := time.Date(y, m, d, 0, 0, 0, 0, time.UTC).AddDate(0, 0, offset)
	end := first.AddDate(0, 0, count)
	return CalendarRange(first.Format(time.DateOnly), end.Format(time.DateOnly), loc)
}
