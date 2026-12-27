package records

import (
	"database/sql"
	"errors"
	"math"
	"slices"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
)

type measurement struct {
	Record
	Metric     string     `json:"metric"`
	Unit       string     `json:"unit"`
	MeasuredAt *time.Time `json:"measuredAt"`
	EndAt      *time.Time `json:"endAt,omitempty"`
	Timezone   string     `json:"timezone"`
	Secondary  *float64   `json:"secondary,omitempty"`
	BMI        *float64   `json:"bmi,omitempty"`
}

func legacyHealthKind(kind string) bool {
	switch kind {
	case "med", "water", "sport", "weight":
		return true
	}
	return false
}

func unixSeconds(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.Unix()
}

// 旧记录的时区和测量时刻可能未知，保留原本的空值。BMI 仅用测量时已有的身高。
func measurements(tx *sql.Tx, where string, args ...any) ([]measurement, error) {
	return storage.Query(tx, `SELECT r.id,r.kind,r.title,r.date,r.time,r.body,r.tag,r.amount,r.distance,r.kcal,
 r.done,r.remind,r.updated,d.version,d.metric,m.unit,d.measured_at,d.timezone,d.end_at,d.secondary,
 CASE WHEN d.metric='weight' THEN (
   SELECT 10000.0*r.amount/(hr.amount*hr.amount) FROM health_details hd JOIN records hr ON hr.id=hd.record_id
   WHERE hd.metric='height' AND hd.measured_at<=d.measured_at AND hd.deleted_at IS NULL AND hr.amount>0
   ORDER BY hd.measured_at DESC,hd.record_id DESC LIMIT 1
 ) END
 FROM records r JOIN health_details d ON d.record_id=r.id JOIN health_metrics m ON m.code=d.metric
 WHERE d.deleted_at IS NULL AND `+where, func(rows *sql.Rows, x *measurement) error {
		var at, end *int64
		err := rows.Scan(&x.ID, &x.Kind, &x.Title, &x.Date, &x.Time, &x.Body, &x.Tag, &x.Amount, &x.Distance, &x.Kcal,
			&x.Done, &x.Remind, &x.Updated, &x.Version, &x.Metric, &x.Unit, &at, &x.Timezone, &end, &x.Secondary, &x.BMI)
		if at != nil {
			t := time.Unix(*at, 0).UTC()
			x.MeasuredAt = &t
		}
		if end != nil {
			t := time.Unix(*end, 0).UTC()
			x.EndAt = &t
		}
		if x.BMI != nil && (math.IsInf(*x.BMI, 0) || math.IsNaN(*x.BMI)) {
			x.BMI = nil
		}
		return err
	}, args...)
}

func measurementByID(tx *sql.Tx, id int64) (measurement, error) {
	rows, err := measurements(tx, "r.id=?", id)
	if err != nil {
		return measurement{}, err
	}
	if len(rows) == 0 {
		return measurement{}, tasks.ErrNotFound
	}
	return rows[0], nil
}

// 新接口必须提供真实测量时刻。回拨小时内日期+时分不唯一，改用带偏移的时间。
func (x *measurement) resolveTime(tx *sql.Tx, now time.Time, legacy bool) error {
	loc := now.Location()
	localStart := x.MeasuredAt == nil
	if localStart {
		if legacy && x.Time == "" {
			return nil
		}
		t, err := tasks.TimePoint(x.Date, x.Time, loc)
		if err != nil {
			return err
		}
		// TimePoint 统一取第一次出现的时刻，只需检查下一次回拨。
		if _, next := t.ZoneBounds(); !legacy && !next.IsZero() {
			_, before := t.Zone()
			_, after := next.Zone()
			if before > after && !t.Add(time.Duration(before-after)*time.Second).Before(next) {
				return errors.New("该时刻重复，请提供带时区偏移的 measuredAt")
			}
		}
		x.MeasuredAt = &t
	}
	at := x.MeasuredAt.In(loc)
	if !ValidDate(at.Format(time.DateOnly)) || at.Nanosecond() != 0 {
		return tasks.ErrInvalid
	}
	if x.Metric == "sleep" {
		if x.EndAt == nil || !x.EndAt.After(at) || x.EndAt.Nanosecond() != 0 ||
			x.EndAt.Unix()-at.Unix() > 1e6*60 || (x.EndAt.Unix()-at.Unix())%60 != 0 {
			return errors.New("睡眠结束必须晚于开始，时长按整分钟记录")
		}
		var overlap bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM health_details
            WHERE metric='sleep' AND deleted_at IS NULL AND record_id!=? AND measured_at<? AND end_at>?)`,
			x.ID, x.EndAt.Unix(), at.Unix()).Scan(&overlap); err != nil {
			return err
		}
		if overlap {
			return errors.New("睡眠时段与已有记录重叠")
		}
		x.Amount = x.EndAt.Sub(at).Minutes()
		at = x.EndAt.In(loc)
	} else if x.EndAt != nil {
		return tasks.ErrInvalid
	}
	date, clock := at.Format(time.DateOnly), at.Format("15:04")
	// 缺少 measuredAt 时，日期和时分已作为起点解析。睡眠的归属日和显示时间取终点。
	if !localStart && (x.Date != "" && x.Date != date || x.Time != "" && x.Time != clock) {
		return errors.New("日期、时分与个人时区下的测量时刻不符")
	}
	if !legacy && x.Metric != "med" && at.After(now) {
		return errors.New("不能记录未来测量")
	}
	x.Date, x.Time, x.Timezone = date, clock, loc.String()
	return nil
}

// 修改数值时保留原时区和未知精度，避免跨区编辑重写历史所属日。
func (x *measurement) sameTime(old measurement, legacy bool) bool {
	if old.ID == 0 {
		return false
	}
	if legacy {
		return x.Date == old.Date && x.Time == old.Time
	}
	if x.MeasuredAt != nil && (old.MeasuredAt == nil || !x.MeasuredAt.Equal(*old.MeasuredAt)) {
		return false
	}
	if x.EndAt != nil && (old.EndAt == nil || !x.EndAt.Equal(*old.EndAt)) {
		return false
	}
	return (x.Date == "" || x.Date == old.Date) && (x.Time == "" || x.Time == old.Time)
}

func (x *measurement) validateMeasurement(tx *sql.Tx, old measurement, now time.Time, legacy bool) error {
	var name, aggregation string
	err := tx.QueryRow("SELECT name,unit,aggregation FROM health_metrics WHERE code=?", x.Metric).Scan(&name, &x.Unit, &aggregation)
	if err == sql.ErrNoRows {
		return tasks.ErrInvalid
	}
	if err != nil {
		return err
	}
	if x.Metric == "distance" || x.Metric == "kcal" {
		return errors.New("距离和能量请在同一笔运动记录中填写")
	}
	if x.Title == "" && !legacy && x.Metric != "med" {
		x.Title = name
	}
	x.Kind = "health"
	if legacyHealthKind(x.Metric) {
		x.Kind = x.Metric
	}
	if x.Metric == "med" && x.Done && x.Remind {
		return errors.New("已服用的记录请先取消提醒")
	}
	if !legacy && x.Metric != "med" && (x.Remind || x.Done) {
		return tasks.ErrInvalid
	}
	if !legacy && x.Metric != "sport" && (x.Distance != 0 || x.Kcal != 0) {
		return tasks.ErrInvalid
	}
	if aggregation == "pair" {
		if x.Amount <= 0 || x.Secondary == nil || *x.Secondary <= 0 || *x.Secondary > 1e6 {
			return errors.New("请同时提供收缩压和舒张压")
		}
	} else if x.Secondary != nil {
		return tasks.ErrInvalid
	}
	if (aggregation == "measurement" && x.Amount <= 0) || x.Metric == "steps" && math.Trunc(x.Amount) != x.Amount {
		return tasks.ErrInvalid
	}
	loc := now.Location()
	if x.sameTime(old, legacy) {
		x.Date, x.Time, x.Timezone = old.Date, old.Time, old.Timezone
		x.MeasuredAt, x.EndAt = old.MeasuredAt, old.EndAt
		if x.Metric == "sleep" {
			x.Amount = old.Amount
		}
		loc = time.UTC // 原时刻只校验格式，不能用新时区的夏令时规则判断
	} else if err := x.resolveTime(tx, now, legacy); err != nil {
		return err
	}
	// 复用通用字段校验，不把 health 注册成旧版可直接写入的类别。
	r := x.Record
	if err := r.validateFields(x.Date, loc, true); err != nil {
		return err
	}
	x.Title, x.Done = r.Title, r.Done
	return nil
}

func refreshMeasurements(tx *sql.Tx, metric, previous, date string, now time.Time) ([]int64, error) {
	ids, err := tasks.RefreshHealthHabits(tx, metric, date, now)
	if err != nil || previous == "" || previous == date {
		return ids, err
	}
	other, err := tasks.RefreshHealthHabits(tx, metric, previous, now)
	ids = append(ids, other...)
	slices.Sort(ids)
	return slices.Compact(ids), err
}

// records 保留原始数值。health_details 仅补充该笔的测量信息与版本。
func storeMeasurement(tx *sql.Tx, x *measurement, old measurement, now time.Time) ([]int64, error) {
	x.Updated = now.Unix()
	if err := writeRecord(tx, &x.Record); err != nil {
		return nil, err
	}
	err := tx.QueryRow(`INSERT INTO health_details(record_id,metric,measured_at,timezone,end_at,secondary)
        VALUES(?,?,?,?,?,?) ON CONFLICT(record_id) DO UPDATE SET measured_at=excluded.measured_at,timezone=excluded.timezone,
        end_at=excluded.end_at,secondary=excluded.secondary,version=version+1
        WHERE metric=excluded.metric AND version=? AND deleted_at IS NULL RETURNING version`,
		x.ID, x.Metric, unixSeconds(x.MeasuredAt), x.Timezone, unixSeconds(x.EndAt), x.Secondary, old.Version).Scan(&x.Version)
	if err == sql.ErrNoRows {
		return nil, tasks.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return refreshMeasurements(tx, x.Metric, old.Date, x.Date, now)
}

func removeMeasurement(tx *sql.Tx, old measurement, now time.Time) ([]int64, error) {
	var version int64
	err := tx.QueryRow(`UPDATE health_details SET deleted_at=?,version=version+1 WHERE record_id=? AND version=? AND deleted_at IS NULL RETURNING version`, now.Unix(), old.ID, old.Version).Scan(&version)
	if err == sql.ErrNoRows {
		return nil, tasks.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	return refreshMeasurements(tx, old.Metric, "", old.Date, now)
}

// 快捷喝水按选择日入账。历史补录只知道日期，不能用服务器此刻伪造测量时间。
func (q healthRequest) quickWater(tx *sql.Tx, now time.Time, out *healthResult) error {
	today := now.Format(time.DateOnly)
	if q != (healthRequest{Action: "drink", Instance: q.Instance, RequestID: q.RequestID, Amount: q.Amount, Date: q.Date}) || q.Amount == nil || !ValidDate(q.Date) || q.Date > today {
		return tasks.ErrInvalid
	}
	x := measurement{Record: Record{Title: "喝水", Date: q.Date, Amount: *q.Amount}, Metric: "water", Timezone: now.Location().String()}
	if q.Date == today {
		at := now.Truncate(time.Second)
		x.MeasuredAt = &at
	}
	if err := x.validateMeasurement(tx, measurement{}, now, q.Date != today); err != nil {
		return err
	}
	var err error
	out.AffectedDates = []string{x.Date}
	out.AffectedHabits, err = storeMeasurement(tx, &x, measurement{}, now)
	out.ID, out.Version = x.ID, x.Version
	return err
}
