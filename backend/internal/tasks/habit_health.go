package tasks

import (
	"database/sql"
	"strings"
	"time"
)

type habitLink struct {
	Metric string `json:"metric"`
	Mode   string `json:"mode"`
	From   string `json:"validFrom"`
	Until  string `json:"validUntil,omitempty"`
}

// habit_entries 只允许正数，零步等原始测量直接按日读取。已有正数汇总优先。
// 旧饮水、运动均要求正数，运动的距离和能量为可选字段，零值表示未填写。
// 从关联出发按类别、日期索引查找，避免为无关联习惯扫描全部测量。
const linkedZeroDays = `(SELECT l.record_id,r.date FROM habit_health_links l
 CROSS JOIN records r INDEXED BY health_zero_date ON r.kind='health' AND r.amount=0
 AND r.date>=l.valid_from AND r.date<coalesce(l.valid_until,'9999-12-31')
 CROSS JOIN health_details d ON d.record_id=r.id AND d.metric=l.metric AND d.deleted_at IS NULL
 WHERE l.mode='sum' AND l.metric NOT IN ('water','sport','distance','kcal','sleep'))`

func activeHealthLink(tx *sql.Tx, id int64, date string) (*habitLink, error) {
	var l habitLink
	err := tx.QueryRow(`SELECT metric,mode,valid_from,coalesce(valid_until,'') FROM habit_health_links
 WHERE record_id=? AND valid_from<=? AND (valid_until IS NULL OR valid_until>?)`, id, date, date).Scan(&l.Metric, &l.Mode, &l.From, &l.Until)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &l, err
}

// 校验所有与关联期重叠的目标版本，避免把体重当成累计进度、把分钟当成小时。
func validateLinkedGoals(tx *sql.Tx, id int64, changedFrom string) error {
	rows, err := tx.Query(`SELECT l.mode,m.aggregation,m.unit,g.record_type,g.unit,g.kind,g.target,
 max(l.valid_from,g.effective) FROM habit_health_links l
 JOIN health_metrics m ON m.code=l.metric JOIN habit_goals g ON g.record_id=l.record_id
 WHERE l.record_id=? AND (l.valid_until IS NULL OR g.effective<l.valid_until)
 AND NOT EXISTS(SELECT 1 FROM habit_goals n WHERE n.record_id=g.record_id AND n.effective>g.effective AND n.effective<=l.valid_from)`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var mode, agg, unit, typ, goalUnit, kind, since string
		var target int64
		if err := rows.Scan(&mode, &agg, &unit, &typ, &goalUnit, &kind, &target, &since); err != nil {
			return err
		}
		if typ == "limit" || typ == "quit" || agg == "med" {
			return habitInvalid("此类目标或指标不支持自动联动")
		}
		if mode == "exists" {
			// 每天最多贡献一次。只约束新生效的组合，允许旧关联改名、降低目标及解除。
			if kind == "weekly" && target > 7000 && since >= changedFrom {
				return habitInvalid("存在性关联每天最多计一次，每周目标不能超过七次")
			}
			if kind != "weekly" && target != 1000 {
				return habitInvalid("存在性目标须为一次")
			}
		} else if (agg != "sum" && agg != "sleep") || !strings.EqualFold(unit, goalUnit) || typ == "boolean" || kind == "weekly" {
			return habitInvalid("仅可关联同单位累计指标，测量类请选择存在性达标")
		}
	}
	return rows.Err()
}

func (h *habit) changeLink(tx *sql.Tx, r habitRequest, now time.Time) error {
	today := habitISO(now)
	from := r.ValidFrom
	if from == "" {
		from = habitISO(now.AddDate(0, 0, 1))
		if h.goalAt(today).Kind == "weekly" {
			from = habitISO(habitMonday(now).AddDate(0, 0, 7))
		}
		from = max(from, h.StartDate)
	}
	if !ValidDate(from) || from < h.StartDate || h.EndDate != "" && from > h.EndDate && r.Action == "link" {
		return ErrInvalid
	}
	if h.goalAt(from).Kind == "weekly" && habitWeekday(habitDate(from)) != 1 && from != h.StartDate {
		return habitInvalid("周目标请在周一切换关联")
	}
	if r.Action == "unlink" {
		// 解除只影响尚未记录的今天及将来，绝不清理健康历史。
		if from < today {
			return ErrInvalid
		}
		for date := range h.entries {
			if date >= from {
				return habitInvalid("解除日期不能覆盖已有记录，请选择更晚的日期")
			}
		}
		res, err := tx.Exec(`UPDATE habit_health_links SET valid_until=? WHERE record_id=? AND valid_from<? AND valid_until IS NULL`, from, h.ID, from)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			if err = checkChange(tx.Exec("DELETE FROM habit_health_links WHERE record_id=? AND valid_from>=? AND valid_until IS NULL", h.ID, from)); err != nil {
				return err
			}
		}
		return finishHabitChange(tx, h.ID, now)
	}
	if r.Metric == "" || r.Mode != "sum" && r.Mode != "exists" {
		return ErrInvalid
	}
	var allowed bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM health_metrics WHERE code=?) AND
 NOT EXISTS(SELECT 1 FROM habit_events WHERE record_id=? AND date>=? AND revoked_at IS NULL) AND
 NOT EXISTS(SELECT 1 FROM habit_health_links WHERE record_id=? AND (valid_until IS NULL OR valid_until>?))`, r.Metric, h.ID, from, h.ID, from).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return habitInvalid("指标不存在，或关联日期与已有记录重叠")
	}
	if _, err = tx.Exec("INSERT INTO habit_health_links(record_id,valid_from,metric,mode) VALUES(?,?,?,?)", h.ID, from, r.Metric, r.Mode); err != nil {
		return err
	}
	if err = validateLinkedGoals(tx, h.ID, from); err != nil {
		return err
	}
	if err := h.projectHealthRange(tx, r.Metric, r.Mode, from, "9999-12-31", now); err != nil {
		return err
	}
	return finishHabitChange(tx, h.ID, now)
}

func (h *habit) projectHealthRange(tx *sql.Tx, metric, mode, from, to string, now time.Time) error {
	days, err := healthDays(tx, metric, from, to)
	if err != nil {
		return err
	}
	for date, v := range days {
		if err = h.projectHealthDay(tx, date, mode, v, now); err != nil {
			return err
		}
	}
	return nil
}

// 恢复或更改排期可能让已有测量首次落在计划日，不能依赖用户再次编辑测量。
// 调用方已更新习惯版本，这里只重建受影响区间的日汇总。
func refreshLinkedPlan(tx *sql.Tx, id int64, from string, now time.Time) error {
	rows, err := tx.Query(`SELECT metric,mode,valid_from,coalesce(valid_until,'')
 FROM habit_health_links WHERE record_id=? AND (valid_until IS NULL OR valid_until>?)`, id, from)
	if err != nil {
		return err
	}
	defer rows.Close()
	var links []habitLink
	for rows.Next() {
		var l habitLink
		if err = rows.Scan(&l.Metric, &l.Mode, &l.From, &l.Until); err != nil {
			return err
		}
		links = append(links, l)
	}
	if err = rows.Err(); err != nil || len(links) == 0 {
		return err
	}
	hs, err := readHabitData(tx, 0, habitRead{planIDs: []int64{id}})
	if err != nil {
		return err
	}
	if len(hs) != 1 {
		return ErrConflict
	}
	for _, l := range links {
		to := "9999-12-31"
		if l.Until != "" {
			to = habitISO(habitDate(l.Until).AddDate(0, 0, -1))
		}
		if err := hs[0].projectHealthRange(tx, l.Metric, l.Mode, max(from, l.From), to, now); err != nil {
			return err
		}
	}
	return nil
}

type healthDay struct {
	amount    int64
	present   bool
	imprecise bool
}

func healthSource(metric string) string {
	if metric == "distance" || metric == "kcal" {
		return "sport"
	}
	return metric
}

// 按一次测量取规范单位，先检查千分精度再相加。存在性目标不受测量精度影响。
func healthDays(tx *sql.Tx, metric, from, to string) (map[string]healthDay, error) {
	rows, err := tx.Query(`SELECT r.date,CASE ? WHEN 'distance' THEN r.distance WHEN 'kcal' THEN r.kcal ELSE r.amount END
 FROM records r CROSS JOIN health_details d ON d.record_id=r.id
 WHERE r.date BETWEEN ? AND ? AND d.metric=? AND d.deleted_at IS NULL`, metric, from, to, healthSource(metric))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	days := map[string]healthDay{}
	for rows.Next() {
		var date string
		var amount float64
		if err = rows.Scan(&date, &amount); err != nil {
			return nil, err
		}
		if amount == 0 && (metric == "distance" || metric == "kcal") {
			continue
		}
		v := days[date]
		v.present = true
		if !validHabitValue(amount, "quantity") || v.amount > 999999000-habitUnits(amount) {
			v.imprecise = true
		} else {
			v.amount += habitUnits(amount)
		}
		days[date] = v
	}
	return days, rows.Err()
}

func (h *habit) projectHealthDay(tx *sql.Tx, date, mode string, v healthDay, now time.Time) error {
	g := h.goalAt(date)
	if !h.planned(date, g) {
		v = healthDay{}
	}
	if mode == "exists" && v.present {
		v.amount = 1000
	} else if v.imprecise {
		return habitInvalid("关联数量超出范围或精度")
	}
	return saveHabitProjection(tx, h.ID, date, g, habitEntry{amount: v.amount}, v.present, now)
}

// ValidateHealthHabit 从习惯入口写入时，必须命中该日链接和当前版本。
func ValidateHealthHabit(tx *sql.Tx, id, version int64, metric, date string, distance, kcal float64) error {
	l, err := activeHealthLink(tx, id, date)
	if err != nil {
		return err
	}
	if l == nil || healthSource(l.Metric) != metric {
		return habitInvalid("所选日期或指标与习惯关联不符")
	}
	// 健康页的普通运动可省略补充数据，但从距离或消耗习惯提交时必须能贡献对应字段。
	if l.Metric == "distance" && distance <= 0 || l.Metric == "kcal" && kcal <= 0 {
		return habitInvalid("请填写关联习惯所需的运动距离或消耗")
	}
	hs, err := readHabitForWrite(tx, id, "check", date)
	if err != nil {
		return err
	}
	if len(hs) != 1 || hs[0].Deleted || hs[0].Archived || hs[0].Version != version {
		return ErrConflict
	}
	if !hs[0].planned(date, hs[0].goalAt(date)) {
		return habitInvalid("所选日期不在执行计划内")
	}
	return nil
}

// RefreshHealthHabits 必须在原始健康写入的同一事务中调用，包括跨日修改的原日期。
func RefreshHealthHabits(tx *sql.Tx, metric, date string, now time.Time) ([]int64, error) {
	rows, err := tx.Query(`SELECT record_id,metric,mode FROM habit_health_links
 WHERE (metric=? OR (?='sport' AND metric IN ('distance','kcal'))) AND valid_from<=? AND (valid_until IS NULL OR valid_until>?) ORDER BY record_id`, metric, metric, date, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	links := map[int64]habitLink{}
	for rows.Next() {
		var id int64
		var l habitLink
		if err = rows.Scan(&id, &l.Metric, &l.Mode); err != nil {
			return nil, err
		}
		ids = append(ids, id)
		links[id] = l
	}
	if err = rows.Err(); err != nil || len(ids) == 0 {
		return ids, err
	}
	hs, err := readHabitData(tx, 0, habitRead{planIDs: ids})
	if err != nil {
		return nil, err
	}
	if len(hs) != len(ids) {
		return nil, ErrConflict
	}
	cached := map[string]healthDay{}
	for _, h := range hs {
		l := links[h.ID]
		v, ok := cached[l.Metric]
		if !ok {
			days, err := healthDays(tx, l.Metric, date, date)
			if err != nil {
				return nil, err
			}
			v = days[date]
			cached[l.Metric] = v
		}
		if err = h.projectHealthDay(tx, date, l.Mode, v, now); err != nil {
			return nil, err
		}
		if err = finishHabitChange(tx, h.ID, now); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

type healthProgress struct {
	ID   int64    `json:"id"`
	Name string   `json:"name"`
	Mode string   `json:"mode"`
	Day  habitDay `json:"day"`
}

// HealthProgress 在健康汇总的同一事务中读取当天联动状态。周目标只需本周至今天，
// 不加载首页热图、备注或完整打卡历史。
func HealthProgress(tx *sql.Tx, metric, today string) ([]healthProgress, error) {
	out := []healthProgress{}
	rows, err := tx.Query(`SELECT record_id,mode FROM habit_health_links
        WHERE metric=? AND valid_from<=? AND (valid_until IS NULL OR valid_until>?)`, metric, today, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	modes := map[int64]string{}
	for rows.Next() {
		var id int64
		var mode string
		if err := rows.Scan(&id, &mode); err != nil {
			return nil, err
		}
		modes[id] = mode
	}
	if err := rows.Err(); err != nil || len(modes) == 0 {
		return out, err
	}
	first := habitISO(habitMonday(habitDate(today)))
	habits, err := readHabitData(tx, 0, habitRead{today: today, periods: []habitEntryRange{{first: first, last: today}}})
	if err != nil {
		return nil, err
	}
	for _, h := range habits {
		if mode, ok := modes[h.ID]; ok && !h.Archived {
			out = append(out, healthProgress{ID: h.ID, Name: h.Name, Mode: mode, Day: h.day(today)})
		}
	}
	return out, nil
}
