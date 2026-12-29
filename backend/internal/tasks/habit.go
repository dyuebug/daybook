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
	Kind       string  `json:"kind"`
	Target     float64 `json:"target"`
	Unit       string  `json:"unit"`
	Weekdays   []int   `json:"weekdays"`
	Direction  string  `json:"direction,omitempty"`
	RecordType string  `json:"recordType,omitempty"`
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
	Category    string          `json:"category,omitempty"`
	Pinned      bool            `json:"pinned,omitempty"`
	Step        float64         `json:"step,omitempty"`
	EndDate     string          `json:"endDate,omitempty"`
}
type habit struct {
	habitDef
	ID       int64       `json:"id"`
	Version  int64       `json:"version"`
	Archived bool        `json:"archived"`
	Paused   bool        `json:"paused"`
	Deleted  bool        `json:"deleted,omitempty"`
	GoalFrom string      `json:"goalFrom"`
	Day      habitDay    `json:"day"`
	Stats    *habitStats `json:"stats,omitempty"`
	order    int64
	today    string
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
	amount  int64
	note    string
	skipped bool
}

var habitIcon = regexp.MustCompile("^[a-z][a-z0-9-]{0,47}$")
var habitColor = regexp.MustCompile("^#[0-9a-fA-F]{6}$")

func habitInvalid(text string) error { return fmt.Errorf("%w：%s", ErrInvalid, text) }
func habitUnits(n float64) int64     { return int64(math.Round(n * 1000)) }
func validHabitValue(n float64, kind string) bool {
	return n >= 0 && n <= 999999 && float64(habitUnits(n))/1000 == n && (kind == "quantity" || math.Trunc(n) == n)
}

func (g habitGoal) limited() bool {
	return g.RecordType == "limit" || g.RecordType == "quit"
}

// 旧版本的 kind 同时决定计量精度和执行周期，新类型允许指定星期的小数数量。
func (g habitGoal) validAmount(n float64) bool {
	switch {
	case g.RecordType == "boolean":
		return n == 0 || n == 1
	case g.RecordType == "" || g.Kind == "weekly":
		return validHabitValue(n, g.Kind)
	default:
		return validHabitValue(n, "quantity")
	}
}

func (g *habitGoal) validate() error {
	if g.Unit == "" {
		g.Unit = "次"
	}
	if g.Direction == "" {
		g.Direction = "build"
		if g.limited() {
			g.Direction = "quit"
		}
	}
	if !slices.Contains([]string{"daily", "weekly", "weekdays", "quantity"}, g.Kind) ||
		!slices.Contains([]string{"", "boolean", "quantity", "duration", "limit", "quit"}, g.RecordType) ||
		!slices.Contains([]string{"build", "quit"}, g.Direction) || !validText(g.Unit, 12) {
		return habitInvalid("请核对目标类型、方向和单位")
	}
	if g.Kind == "weekly" {
		if g.limited() || g.Target <= 0 || !validHabitValue(g.Target, "weekly") || g.RecordType == "boolean" && g.Target > 7 {
			return habitInvalid("周目标需要正整数次数，布尔型每周最多七次，不支持每日上限")
		}
	} else if !g.validAmount(g.Target) || (!g.limited() && g.Target == 0) {
		return habitInvalid("请核对目标值，仅限制和戒除型允许零上限")
	}
	if g.Kind != "weekdays" {
		g.Weekdays = []int{}
	} else if habitMask(g.Weekdays) <= 0 {
		return habitInvalid("请选择有效的执行星期")
	}
	return nil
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
	// 旧表单只回传 v7 字段，不允许把反向目标悄悄改成正向计次或清空扩展配置。
	if current != nil && d.Goal.Direction == "" && d.Goal.RecordType == "" && d.Step == 0 &&
		d.Category == "" && !d.Pinned && d.EndDate == "" {
		if current.Goal.RecordType != "" {
			return fmt.Errorf("%w：请使用支持此习惯类型的客户端编辑", ErrConflict)
		}
		d.Goal.Direction = current.Goal.Direction
		d.Category, d.Pinned, d.Step, d.EndDate = current.Category, current.Pinned, current.Step, current.EndDate
	}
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
	d.Category = strings.TrimSpace(d.Category)
	if d.Category != "" && !validText(d.Category, 40) {
		return habitInvalid("分类最多 40 个字符")
	}
	if d.EndDate != "" && (!ValidDate(d.EndDate) || d.EndDate < d.StartDate) {
		return habitInvalid("结束日期不能早于开始日期")
	}
	if err := d.Goal.validate(); err != nil {
		return err
	}
	if d.Step == 0 {
		d.Step = 1
	}
	if !d.Goal.validAmount(d.Step) {
		return habitInvalid("请核对默认单次增加值")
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
	calendarReminders bool    // 仅在本地排程时附带提醒时刻，仍省略说明和打卡备注。
	planIDs           []int64 // 联动写入只批量读取指定习惯的配置，包括待恢复的习惯。
	periods           []habitEntryRange
	today             string // 周累计截止日。完整历史保留跨区后暂时晚于今天的打卡。
	compactDate       string // 非空时只读取列表所需周及选中项的完整历史。
	detailID          int64
	entryDate         string // 写入前仅需单日打卡。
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
	} else if len(opt.planIDs) != 0 {
		ids, err := json.Marshal(opt.planIDs)
		if err != nil {
			return nil, err
		}
		where = " WHERE record_id IN (SELECT value FROM json_each(?))"
		args = append(args, string(ids))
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
	if len(opt.periods) > 0 || len(opt.planIDs) > 0 {
		body, reminders = "''", "'[]'"
		if opt.calendarReminders {
			// 与 DispatchHabitAlerts 一致，旧版单次时刻无星期限制。
			reminders = `CASE WHEN r.remind=1 AND r.time!='' THEN json_insert(h.reminders,'$[#]',json_object('time',r.time)) ELSE h.reminders END`
		}
	} else if opt.compactDate != "" {
		body = "CASE WHEN h.record_id=?1 THEN r.body ELSE '' END"
		reminders = "CASE WHEN h.record_id=?1 THEN h.reminders ELSE '[]' END"
		args = []any{opt.detailID}
	}
	filter := where
	if id == 0 && len(opt.planIDs) == 0 {
		filter = " WHERE h.deleted_at IS NULL"
	}
	err := read(`SELECT h.record_id,r.title,`+body+`,r.date,h.icon,h.color,h.sort_order,h.version,h.archived_at IS NOT NULL,
 h.category,h.pinned,h.step,h.end_date,h.deleted_at IS NOT NULL,
 coalesce(h.task_id,0),`+reminders+` FROM habit_meta h JOIN records r ON r.id=h.record_id
`+filter+` ORDER BY h.archived_at IS NOT NULL,h.pinned DESC,h.sort_order,h.record_id`, func(rows *sql.Rows) error {
		h := &habit{today: opt.today, entries: map[string]habitEntry{}, weeks: map[string]int64{}}
		var raw string
		var step int64
		if err := rows.Scan(&h.ID, &h.Name, &h.Description, &h.StartDate, &h.Icon, &h.Color, &h.order, &h.Version, &h.Archived,
			&h.Category, &h.Pinned, &step, &h.EndDate, &h.Deleted, &h.TaskID, &raw); err != nil {
			return err
		}
		h.Step = float64(step) / 1000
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
	err = read("SELECT record_id,effective,kind,coalesce(limit_value,target),unit,weekdays,direction,record_type FROM habit_goals"+where+" ORDER BY record_id,effective", func(rows *sql.Rows) error {
		var key, target int64
		var mask int
		var g habitPlan
		if err := rows.Scan(&key, &g.since, &g.Kind, &target, &g.Unit, &mask, &g.Direction, &g.RecordType); err != nil {
			return err
		}
		h := byID[key]
		if h == nil {
			return nil
		}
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
	err = read("SELECT record_id,since,coalesce(until_day,''),reason FROM habit_pauses"+where, func(rows *sql.Rows) error {
		var key int64
		var p habitPause
		var reason string
		if err := rows.Scan(&key, &p.since, &p.until, &reason); err != nil {
			return err
		}
		h := byID[key]
		if h == nil {
			return nil
		}
		if reason == "pause" && p.until == "" {
			h.Paused = true
		}
		h.pauses = append(h.pauses, p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(opt.planIDs) > 0 {
		return list, nil
	}
	for _, source := range []string{"habit_entries", "habit_special_days", linkedZeroDays} {
		var query string
		query, args = opt.entryRangeSQL(id, source)
		if err := read(query, func(rows *sql.Rows) error {
			var key int64
			var date string
			var e habitEntry
			if err := rows.Scan(&key, &date, &e.amount, &e.note, &e.skipped); err != nil {
				return err
			}
			h := byID[key]
			if h == nil {
				return nil
			}
			if source == linkedZeroDays {
				if _, exists := h.entries[date]; exists || !h.planned(date, h.goalAt(date)) {
					return nil
				}
			}
			h.entries[date] = e
			// 周键存在代表至少有一笔有效记录，包含明确零，不包含跳过。
			if !e.skipped && (opt.today == "" || date <= opt.today) {
				h.weeks[habitISO(habitMonday(habitDate(date)))] += e.amount
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	return list, nil
}

// 分别读取正数汇总和零确认/跳过。先合并两个来源再联表会导致 SQLite 物化全部历史。
func (opt habitRead) entrySQL(id int64, special bool) (string, []any) {
	if special {
		return opt.entryRangeSQL(id, "habit_special_days")
	}
	return opt.entryRangeSQL(id, "habit_entries")
}

func (opt habitRead) entryRangeSQL(id int64, table string) (string, []any) {
	amount, note, skipped := "e.amount", "e.note", "0"
	switch table {
	case "habit_special_days":
		amount, skipped = "0", "e.action='skip'"
	case linkedZeroDays:
		amount, note = "0", "''"
	}
	if len(opt.periods) > 0 {
		note = "''"
	}
	fields := "SELECT e.record_id,e.date," + amount + "," + note + "," + skipped + " FROM "
	single := fields + table + " e"
	ranged := fields + "habit_meta h CROSS JOIN " + table + " e ON e.record_id=h.record_id WHERE h.deleted_at IS NULL "
	switch {
	case opt.entryDate != "":
		return single + " WHERE e.record_id=? AND e.date=?", []any{id, opt.entryDate}
	case opt.compactDate != "":
		monday := habitMonday(habitDate(opt.compactDate))
		return single + " WHERE e.record_id=?1 UNION ALL " + ranged + "AND h.record_id<>?1 AND e.date BETWEEN ?2 AND ?3", []any{opt.detailID, habitISO(monday), habitISO(monday.AddDate(0, 0, 6))}
	case len(opt.periods) > 0:
		var queries []string
		var args []any
		for _, p := range opt.periods {
			query := ranged + "AND e.date BETWEEN ? AND ?"
			args = append(args, p.first, p.last)
			if id != 0 {
				query += " AND h.record_id=?"
				args = append(args, id)
			}
			queries = append(queries, query)
		}
		return strings.Join(queries, " UNION ALL "), args
	case id != 0:
		return single + " WHERE e.record_id=?", []any{id}
	default:
		return single, nil
	}
}

func habitNoteOK(note string) bool { return utf8.RuneCountInString(note) <= 500 }
