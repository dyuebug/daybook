package tasks

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// 所有数量在存储、合计和比较时使用千分位整数。星期一为 1，星期日为 7。
const firstHabitGoal = "0001-01-01"

type habitGoal struct {
	Kind     string  `json:"kind"`
	Target   float64 `json:"target"`
	Unit     string  `json:"unit"`
	Weekdays []int   `json:"weekdays"`
}
type habitReminder struct {
	Time     string `json:"time"`
	Weekdays []int  `json:"weekdays"`
}
type habitDef struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Icon        string          `json:"icon"`
	Color       string          `json:"color"`
	StartDate   string          `json:"startDate"`
	TaskID      int64           `json:"taskId"`
	Goal        habitGoal       `json:"goal"`
	Reminders   []habitReminder `json:"reminders"`
}
type habit struct {
	habitDef
	ID       int64       `json:"id"`
	Version  int64       `json:"version"`
	Archived bool        `json:"archived"`
	GoalFrom string      `json:"goalFrom"`
	Day      habitDay    `json:"day"`
	Stats    *habitStats `json:"stats,omitempty"`
	order    int64
	goals    []habitPlan
	entries  map[string]habitEntry
	weeks    map[string]int64
	pauses   []habitPause
}
type habitPlan struct {
	since string
	habitGoal
}
type habitPause struct{ since, until string }
type habitEntry struct {
	amount int64
	note   string
}

var habitIcon = regexp.MustCompile("^[a-z][a-z0-9-]{0,47}$")
var habitColor = regexp.MustCompile("^#[0-9a-fA-F]{6}$")

func habitInvalid(text string) error { return fmt.Errorf("%w：%s", ErrInvalid, text) }
func habitUnits(n float64) int64     { return int64(math.Round(n * 1000)) }
func validHabitValue(n float64, kind string) bool {
	return n >= 0 && n <= 999999 && float64(habitUnits(n))/1000 == n && (kind == "quantity" || math.Trunc(n) == n)
}
func habitMask(days []int) int {
	mask := 0
	for _, d := range days {
		if d < 1 || d > 7 || mask&(1<<uint(d-1)) != 0 {
			return -1
		}
		mask |= 1 << uint(d-1)
	}
	return mask
}
func habitDays(mask int) []int {
	days := []int{}
	for i := 1; i <= 7; i++ {
		if mask&(1<<uint(i-1)) != 0 {
			days = append(days, i)
		}
	}
	return days
}
func (d *habitDef) validate(tx *sql.Tx, current *habit) error {
	d.Name = strings.TrimSpace(d.Name)
	if d.Icon == "" {
		d.Icon = "check"
	}
	if d.Color == "" {
		d.Color = "#26836b"
	}
	if len(d.Description) > 60000 {
		return habitInvalid("习惯说明最多 60000 字节")
	}
	if !validText(d.Name, 120) || !habitIcon.MatchString(d.Icon) || !habitColor.MatchString(d.Color) || !ValidDate(d.StartDate) {
		return habitInvalid("请核对习惯名称、说明、图标、颜色和开始日")
	}
	g := &d.Goal
	if g.Unit == "" {
		g.Unit = "次"
	}
	if !slices.Contains([]string{"daily", "weekly", "weekdays", "quantity"}, g.Kind) || !validHabitValue(g.Target, g.Kind) || g.Target <= 0 || !validText(g.Unit, 12) {
		return habitInvalid("请核对目标类型、数量和单位")
	}
	if g.Kind != "weekdays" {
		g.Weekdays = []int{}
	} else if habitMask(g.Weekdays) <= 0 {
		return habitInvalid("请选择有效的执行星期")
	}
	if len(d.Reminders) > 8 {
		return habitInvalid("最多设置 8 个提醒")
	}
	if d.Reminders == nil {
		d.Reminders = []habitReminder{}
	}
	seen := map[string]bool{}
	for i := range d.Reminders {
		r := &d.Reminders[i]
		t, err := time.Parse("15:04", r.Time)
		if err != nil || t.Format("15:04") != r.Time || seen[r.Time] || habitMask(r.Weekdays) < 0 {
			return habitInvalid("请核对提醒时间和星期，时间不能重复")
		}
		if len(r.Weekdays) == 0 {
			r.Weekdays = habitDays(127)
		}
		seen[r.Time] = true
	}
	// 原关联可保留，只有新选的任务才需要校验当前生命周期。
	if d.TaskID != 0 && (current == nil || d.TaskID != current.TaskID) {
		var found bool
		err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM task_meta WHERE record_id=? AND deleted_at IS NULL AND archived_at IS NULL)", d.TaskID).Scan(&found)
		if err != nil {
			return err
		}
		if !found {
			return habitInvalid("关联的任务已不可用")
		}
	}
	return nil
}

func habitDate(date string) time.Time   { d, _ := time.Parse(time.DateOnly, date); return d }
func habitISO(d time.Time) string       { return d.Format(time.DateOnly) }
func habitWeekday(d time.Time) int      { return (int(d.Weekday())+6)%7 + 1 }
func habitMonday(d time.Time) time.Time { return d.AddDate(0, 0, 1-habitWeekday(d)) }

type habitEntryRange struct{ first, last string }

type habitRead struct {
	periods     []habitEntryRange
	today       string // 周累计截止日。完整历史保留跨区后暂时晚于今天的打卡。
	compactDate string // 非空时只读取列表所需周及选中项的完整历史。
	detailID    int64
	entryDate   string // 写入前仅需单日打卡。
}

// 提供互不重叠的日期段时只读复盘所需字段，避免带出习惯正文和打卡备注。
func readHabitData(tx *sql.Tx, id int64, opt habitRead) ([]*habit, error) {
	list := []*habit{}
	byID := map[int64]*habit{}
	// 单项写入前按主键定位，避免带 OR 的可选条件扫描其他习惯的全部历史。
	where := ""
	var args []any
	if id != 0 {
		where = " WHERE record_id=?"
		args = append(args, id)
	}
	read := func(query string, scan func(*sql.Rows) error) error {
		rows, err := tx.Query(query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err = scan(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	body, reminders := "r.body", "h.reminders"
	if len(opt.periods) > 0 {
		body, reminders = "''", "'[]'"
	} else if opt.compactDate != "" {
		body = "CASE WHEN h.record_id=?1 THEN r.body ELSE '' END"
		reminders = "CASE WHEN h.record_id=?1 THEN h.reminders ELSE '[]' END"
		args = []any{opt.detailID}
	}
	err := read(`SELECT h.record_id,r.title,`+body+`,r.date,h.icon,h.color,h.sort_order,h.version,h.archived_at IS NOT NULL,
 coalesce(h.task_id,0),`+reminders+` FROM habit_meta h JOIN records r ON r.id=h.record_id
`+where+` ORDER BY h.archived_at IS NOT NULL,h.sort_order,h.record_id`, func(rows *sql.Rows) error {
		h := &habit{entries: map[string]habitEntry{}, weeks: map[string]int64{}}
		var raw string
		if err := rows.Scan(&h.ID, &h.Name, &h.Description, &h.StartDate, &h.Icon, &h.Color, &h.order, &h.Version, &h.Archived, &h.TaskID, &raw); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(raw), &h.Reminders); err != nil {
			return err
		}
		byID[h.ID] = h
		list = append(list, h)
		return nil
	})
	if err != nil || len(list) == 0 {
		return list, err
	}
	if opt.compactDate != "" {
		args = nil
	}
	err = read("SELECT record_id,effective,kind,target,unit,weekdays FROM habit_goals"+where+" ORDER BY record_id,effective", func(rows *sql.Rows) error {
		var key, target int64
		var mask int
		var g habitPlan
		if err := rows.Scan(&key, &g.since, &g.Kind, &target, &g.Unit, &mask); err != nil {
			return err
		}
		h := byID[key]
		g.Target, g.Weekdays = float64(target)/1000, habitDays(mask)
		h.goals = append(h.goals, g)
		h.Goal = g.habitGoal
		if g.since != firstHabitGoal {
			h.GoalFrom = g.since
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, h := range list {
		if len(h.goals) == 0 {
			return nil, fmt.Errorf("习惯 %d 缺少目标", h.ID)
		}
	}
	err = read("SELECT record_id,since,coalesce(until_day,'') FROM habit_pauses"+where, func(rows *sql.Rows) error {
		var key int64
		var p habitPause
		if err := rows.Scan(&key, &p.since, &p.until); err != nil {
			return err
		}
		h := byID[key]
		h.pauses = append(h.pauses, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	entries := "SELECT record_id,date,amount,note FROM habit_entries" + where
	if opt.entryDate != "" {
		entries += " AND date=?"
		args = append(args, opt.entryDate)
	} else if opt.compactDate != "" {
		// 分开查询详情和其余习惯的当周数据，按复合主键定位，避免 OR 扫描完整历史。
		monday := habitMonday(habitDate(opt.compactDate))
		entries = `SELECT record_id,date,amount,note FROM habit_entries WHERE record_id=?1
 UNION ALL SELECT e.record_id,e.date,e.amount,e.note FROM habit_meta h
 CROSS JOIN habit_entries e ON e.record_id=h.record_id
 WHERE h.record_id<>?1 AND e.date BETWEEN ?2 AND ?3`
		args = []any{opt.detailID, habitISO(monday), habitISO(monday.AddDate(0, 0, 6))}
	} else if len(opt.periods) > 0 {
		// 从习惯表驱动 (record_id,date) 主键范围查询，避免为每次总览扫描历史记录。
		var queries []string
		args = nil
		for _, p := range opt.periods {
			query := `SELECT e.record_id,e.date,e.amount,'' FROM habit_meta h
 CROSS JOIN habit_entries e ON e.record_id=h.record_id WHERE e.date BETWEEN ? AND ?`
			args = append(args, p.first, p.last)
			if id != 0 {
				query += " AND h.record_id=?"
				args = append(args, id)
			}
			queries = append(queries, query)
		}
		entries = strings.Join(queries, " UNION ALL ")
	}
	err = read(entries, func(rows *sql.Rows) error {
		var key int64
		var date string
		var e habitEntry
		if err := rows.Scan(&key, &date, &e.amount, &e.note); err != nil {
			return err
		}
		h := byID[key]
		h.entries[date] = e
		if opt.today == "" || date <= opt.today {
			h.weeks[habitISO(habitMonday(habitDate(date)))] += e.amount
		}
		return nil
	})
	return list, err
}

func habitNoteOK(note string) bool { return utf8.RuneCountInString(note) <= 500 }
