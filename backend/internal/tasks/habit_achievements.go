package tasks

import (
	"cmp"
	"database/sql"
	"fmt"
	"slices"
	"time"
)

const awardRuleVersion = 1

type awardKey struct {
	HabitID int64  `json:"habitId"`
	Code    string `json:"code"`
}

type habitAward struct {
	awardKey
	ID          int64  `json:"id"`
	HabitName   string `json:"habitName"`
	Icon        string `json:"icon"`
	Color       string `json:"color"`
	Name        string `json:"name"`
	Condition   string `json:"condition"`
	Date        string `json:"date"`
	Read        bool   `json:"read"`
	RuleVersion int    `json:"ruleVersion"`
}

type earnedAwards map[awardKey]habitAward

// 按日期正序扫描。同一规则只保留最早满足条件的日期，补录会将日期提前。
func (a earnedAwards) earn(id int64, code, date, name, condition string) {
	key := awardKey{id, code}
	if _, ok := a[key]; !ok {
		a[key] = habitAward{awardKey: key, Date: date, Name: name, Condition: condition, RuleVersion: awardRuleVersion}
	}
}

var dailyStreakNames = map[int]string{
	2: "接连不断", 3: "三日掌控", 7: "坚持一周", 14: "两周坚持", 30: "一月坚持", 100: "百日坚持", 365: "年度坚持",
}

func (a earnedAwards) milestone(id int64, weekly bool, date string, streak, total int) {
	prefix, unit, period := "", "天", "计划日"
	if weekly {
		prefix, unit, period = "week_", "周", "计划周"
	}
	if total == 1 {
		name := "第一步"
		if weekly {
			name = "首次周达标"
		}
		a.earn(id, prefix+"first", date, name, "首次完成一个"+period+"的目标")
	}
	if name, ok := dailyStreakNames[streak]; ok {
		if weekly {
			name = fmt.Sprintf("连续 %d 周", streak)
		}
		a.earn(id, fmt.Sprintf("%sstreak_%d", prefix, streak), date, name, fmt.Sprintf("连续完成 %d 个%s的目标", streak, period))
	}
	switch total {
	case 10, 50, 100:
		a.earn(id, fmt.Sprintf("%stotal_%d", prefix, total), date,
			fmt.Sprintf("累计 %d %s", total, unit), fmt.Sprintf("累计完成 %d 个%s的目标", total, period))
	}
}

// 周累计会使整周的 day.Done 为真。勋章日期取实际达到周目标的那天，不倒推到周一。
func weekEarnedDate(h *habit, monday time.Time, g habitGoal) string {
	var progress int64
	for i := 0; i < 7; i++ {
		date := habitISO(monday.AddDate(0, 0, i))
		if date > h.today {
			break
		}
		progress += h.entries[date].amount
		if g.met(progress, true) {
			return date
		}
	}
	return ""
}

// 首次及累计按完整达标的计划期计数；切换日、周目标中断连续，不合并单位。
// 只遍历该习惯有记录的首尾区间。停用、跳过或非计划日不消耗连续。
func (a earnedAwards) collect(h *habit, candidates map[string]bool) {
	var first, last string
	for date, e := range h.entries {
		if e.skipped || date > h.today || date < h.StartDate || !ValidDate(date) {
			continue
		}
		if first == "" || date < first {
			first = date
		}
		last = max(last, date)
	}
	if first == "" {
		return
	}
	lastWeek := ""
	var weekly bool
	var streak, days, weeks int
	end := habitDate(last)
	for t := habitDate(first); !t.After(end); t = t.AddDate(0, 0, 1) {
		d := h.day(habitISO(t))
		if !d.Planned {
			continue
		}
		if weekly != (d.Goal.Kind == "weekly") {
			weekly = d.Goal.Kind == "weekly"
			streak = 0
		}
		monday := habitMonday(t)
		if weekly {
			week := habitISO(monday)
			if week == lastWeek {
				continue
			}
			lastWeek = week
		}
		if !d.Done {
			if d.Closed && !d.Transition {
				streak = 0
			}
			continue
		}
		streak++
		if weekly {
			weeks++
			a.milestone(h.ID, true, weekEarnedDate(h, monday, d.Goal), streak, weeks)
			candidates[habitISO(monday.AddDate(0, 0, 6))] = true
		} else {
			days++
			a.milestone(h.ID, false, d.Date, streak, days)
			candidates[d.Date] = true
		}
	}
}

func computeAwards(list []*habit, today string) earnedAwards {
	earned := earnedAwards{}
	candidates := map[string]bool{}
	for _, h := range list {
		earned.collect(h, candidates)
	}
	// 全勤只在日结束后结算。仅检查至少有一项达标的候选日期。
	dates := make([]string, 0, len(candidates))
	for date := range candidates {
		if date < today {
			dates = append(dates, date)
		}
	}
	slices.Sort(dates)
	for _, date := range dates {
		var score habitScore
		for _, h := range list {
			d := h.day(date)
			if countsForFullDay(d) {
				score.add(d.Done)
			}
		}
		if score.Planned > 0 && score.Done == score.Planned {
			earned.earn(0, "full_day", date, "今日全勤", "当日所有有效计划均达标，周目标在周日结算")
			break
		}
	}
	return earned
}

// 失效的勋章标为已读。重新达成时复用原主键，不重复提醒。
func syncAwards(tx *sql.Tx, earned earnedAwards, legacy bool, now int64) error {
	rows, err := tx.Query("SELECT id,coalesce(record_id,0),code,active,earned_date,rule_version FROM habit_achievements")
	if err != nil {
		return err
	}
	defer rows.Close()
	var inactive []int64
	for rows.Next() {
		var key awardKey
		var active bool
		var id int64
		var date string
		var version int
		if err := rows.Scan(&id, &key.HabitID, &key.Code, &active, &date, &version); err != nil {
			return err
		}
		if v, ok := earned[key]; ok {
			if active && date == v.Date && version == awardRuleVersion {
				delete(earned, key)
			} else {
				v.ID = id
				earned[key] = v
			}
		} else if active {
			inactive = append(inactive, id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range inactive {
		if _, err := tx.Exec("UPDATE habit_achievements SET active=0,read_at=coalesce(read_at,?) WHERE id=?", now, id); err != nil {
			return err
		}
	}
	var readAt any
	if legacy {
		readAt = now
	}
	ordered := make([]habitAward, 0, len(earned))
	for _, a := range earned {
		ordered = append(ordered, a)
	}
	slices.SortFunc(ordered, func(a, b habitAward) int {
		return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.HabitID, b.HabitID), cmp.Compare(a.Code, b.Code))
	})
	for _, a := range ordered {
		if a.ID != 0 {
			_, err = tx.Exec(`UPDATE habit_achievements SET active=1,earned_date=?,rule_version=?,name=?,condition=? WHERE id=?`, a.Date, a.RuleVersion, a.Name, a.Condition, a.ID)
		} else {
			_, err = tx.Exec(`INSERT INTO habit_achievements(record_id,code,rule_version,name,condition,earned_date,created_at,read_at)
			 VALUES(nullif(?,0),?,?,?,?,?,?,?)`, a.HabitID, a.Code, a.RuleVersion, a.Name, a.Condition, a.Date, now, readAt)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
