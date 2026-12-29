package records

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/webapi"
)

type healthMetric struct {
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Unit        string   `json:"unit"`
	Aggregation string   `json:"aggregation"`
	Trend       string   `json:"trend"`
	SortOrder   int      `json:"sortOrder"`
	Hidden      bool     `json:"hidden"`
	Minimum     *float64 `json:"minimum"`
	Maximum     *float64 `json:"maximum"`
	Version     int64    `json:"version"`
}
type healthRequest struct {
	Instance     string        `json:"instance"`
	RequestID    string        `json:"requestId"`
	Action       string        `json:"action"`
	ID           int64         `json:"id"`
	Version      int64         `json:"version"`
	HabitID      int64         `json:"habitId"`
	HabitVersion int64         `json:"habitVersion"`
	Definition   *healthMetric `json:"definition"`
	Metric       string        `json:"metric"`
	Amount       *float64      `json:"amount"`
	Secondary    *float64      `json:"secondary"`
	MeasuredAt   *time.Time    `json:"measuredAt"`
	EndAt        *time.Time    `json:"endAt"`
	// 省略新字段时保持旧请求的幂等指纹。
	EndDate  *string `json:"endDate,omitempty"`
	EndTime  *string `json:"endTime,omitempty"`
	Date     string  `json:"date"`
	Time     string  `json:"time"`
	Title    string  `json:"title"`
	Body     string  `json:"body"`
	Tag      string  `json:"tag"`
	Done     bool    `json:"done"`
	Remind   bool    `json:"remind"`
	Distance float64 `json:"distance"`
	Kcal     float64 `json:"kcal"`
	BodyOnly bool    `json:"bodyOnly,omitempty"`
}
type healthEffects struct {
	AffectedHabits []int64  `json:"affectedHabits"`
	AffectedDates  []string `json:"affectedDates"`
}

type healthResult struct {
	healthEffects
	Instance string       `json:"instance"`
	ID       int64        `json:"id"`
	Version  int64        `json:"version"`
	Item     *measurement `json:"item,omitempty"`

	Replayed bool `json:"replayed"`
}

var healthCode = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,47}$`)
var healthRequestID = regexp.MustCompile(`^[a-zA-Z0-9_.:-]{1,128}$`)

var errLocalWaterGoal = errors.New("请在电脑端修改饮水目标")

func healthHTTP(db *sql.DB, local bool, w http.ResponseWriter, r *http.Request) (any, error) {
	var q healthRequest
	if r.Method == "POST" {
		// 不在单连接事务内等客户端上传请求体。
		if err := webapi.Decode(w, r, &q); err != nil {
			return nil, err
		}
		if q.Instance == "" || !healthRequestID.MatchString(q.RequestID) {
			return nil, tasks.ErrInvalid
		}
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var instance string
	if err = tx.QueryRow("SELECT value FROM prefs WHERE key='tasks.instance'").Scan(&instance); err != nil {
		return nil, err
	}
	loc, err := tasks.Location(tx)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(loc)
	if r.Method == "GET" {
		return healthGet(tx, r.URL.RawQuery, instance, now)
	}
	if q.Instance != instance {
		return nil, tasks.ErrConflict
	}
	out, err := q.save(tx, now, local)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

func healthGet(tx *sql.Tx, raw, instance string, now time.Time) (any, error) {
	p, err := url.ParseQuery(raw)
	if err != nil {
		return nil, tasks.ErrInvalid
	}
	for key, vals := range p {
		if len(vals) != 1 || vals[0] == "" {
			return nil, tasks.ErrInvalid
		}
		switch key {
		case "instance", "from", "to", "offset", "id", "metric", "view":
		default:
			return nil, tasks.ErrInvalid
		}
	}
	if p.Has("instance") && p.Get("instance") != instance {
		return nil, tasks.ErrConflict
	}
	summary := p.Get("view") == "summary"
	trends := p.Get("view") == "trends"
	if p.Has("view") && ((!summary && !trends) || p.Has("id")) {
		return nil, tasks.ErrInvalid
	}
	today := now.Format(time.DateOnly)
	from, to := p.Get("from"), p.Get("to")
	if from == "" {
		from = today
	}
	if to == "" {
		to = from
	}
	first, ok := parseDate(from)
	if !ok || !ValidDate(to) || to < from || to > first.AddDate(0, 0, 366).Format(time.DateOnly) {
		return nil, tasks.ErrInvalid
	}
	where, args := "r.date BETWEEN ? AND ?", []any{from, to}
	if p.Has("id") {
		id, e := strconv.ParseInt(p.Get("id"), 10, 64)
		if e != nil || id < 1 || p.Has("offset") || p.Has("from") || p.Has("to") {
			return nil, tasks.ErrInvalid
		}
		where, args = "r.id=?", []any{id}
	}
	code := p.Get("metric")
	if code != "" && !healthCode.MatchString(code) {
		return nil, tasks.ErrInvalid
	}
	if trends {
		if p.Has("offset") || to > today {
			return nil, tasks.ErrInvalid
		}
		return reportTrends(tx, instance, from, to, code)
	}
	if summary && code == "" {
		code = "water"
	}
	if code != "" {
		where, args = filterMetric(code, where, args)
	}
	var offset int
	if p.Has("offset") {
		offset, err = strconv.Atoi(p.Get("offset"))
		if err != nil || offset < 0 || offset > 10000000 {
			return nil, tasks.ErrInvalid
		}
	}
	items, err := measurements(tx, where+" ORDER BY r.date DESC,"+storage.HealthOrderTimeSQL+" DESC,r.time DESC,r.id DESC LIMIT 51 OFFSET ?", append(args, offset)...)
	if err != nil {
		return nil, err
	}
	if p.Has("id") && len(items) == 0 {
		return nil, tasks.ErrNotFound
	}
	metrics, err := storage.Query(tx, "SELECT code,name,unit,aggregation,trend,sort_order,hidden,minimum,maximum,version FROM health_metrics ORDER BY sort_order,code", func(rows *sql.Rows, m *healthMetric) error {
		return rows.Scan(&m.Code, &m.Name, &m.Unit, &m.Aggregation, &m.Trend, &m.SortOrder, &m.Hidden, &m.Minimum, &m.Maximum, &m.Version)
	})
	if err != nil {
		return nil, err
	}
	var moodMetric string
	if err = tx.QueryRow("SELECT " + storage.MoodMetricSQL).Scan(&moodMetric); err != nil {
		return nil, err
	}
	out := map[string]any{
		"instance": instance, "today": today, "clock": now.Format("15:04"), "timezone": now.Location().String(),
		"metrics": metrics, "moodMetric": moodMetric, "items": items[:min(50, len(items))], "more": len(items) > 50,
	}
	if summary {
		if err := healthSummary(tx, out, metrics, code, where, args, now); err != nil {
			return nil, err
		}
		out["from"], out["to"] = from, to
	}
	return out, nil
}

func (q healthRequest) save(tx *sql.Tx, now time.Time, local bool) (healthResult, error) {
	out := healthResult{Instance: q.Instance, healthEffects: healthEffects{AffectedHabits: []int64{}, AffectedDates: []string{}}}
	raw, err := json.Marshal(q)
	if err != nil {
		return out, err
	}
	hash := sha256.Sum256(append([]byte("health:"), raw...))
	var previous []byte
	var effects string
	err = tx.QueryRow("SELECT fingerprint,result_id,result_version,health_effects FROM task_requests WHERE request_id=?", q.RequestID).Scan(&previous, &out.ID, &out.Version, &effects)
	if err == nil {
		if !bytes.Equal(previous, hash[:]) {
			return out, tasks.ErrConflict
		}
		if effects != "" {
			if err = json.Unmarshal([]byte(effects), &out.healthEffects); err != nil {
				return out, err
			}
		}
		out.Replayed = true
	} else if err == sql.ErrNoRows {
		if err = q.apply(tx, now, local, &out); err != nil {
			return out, err
		}
		// 重放时关联可能已解除，跨日编辑的原日期也无法从新记录还原。
		if len(out.AffectedDates) > 0 {
			data, e := json.Marshal(out.healthEffects)
			if e != nil {
				return out, e
			}
			effects = string(data)
		}
		if _, err = tx.Exec("INSERT INTO task_requests(request_id,fingerprint,result_id,result_version,health_effects) VALUES(?,?,?,?,?)", q.RequestID, hash[:], out.ID, out.Version, effects); err != nil {
			return out, err
		}
	} else {
		return out, err
	}
	if out.ID != 0 && q.Action != "delete" && q.Action != "read" {
		item, err := measurementByID(tx, out.ID)
		if out.Replayed && errors.Is(err, tasks.ErrNotFound) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		out.Item = &item
		out.Version = item.Version
	}
	return out, nil
}

func (q healthRequest) apply(tx *sql.Tx, now time.Time, local bool, out *healthResult) error {
	// 只接受饮水备注更新。禁止把混入的数值、时刻等修改静默忽略。
	if q.BodyOnly && q != (healthRequest{Instance: q.Instance, RequestID: q.RequestID, Action: "update",
		ID: q.ID, Version: q.Version, Metric: "water", Body: q.Body, BodyOnly: true}) {
		return tasks.ErrInvalid
	}
	if q.EndDate != nil || q.EndTime != nil {
		if q.Action != "create" && q.Action != "update" || q.EndDate == nil || q.EndTime == nil || q.EndAt != nil ||
			q.MeasuredAt == nil && (q.Date == "" || q.Time == "") {
			return tasks.ErrInvalid
		}
		end, err := localMeasurementTime(*q.EndDate, *q.EndTime, now.Location(), "endAt")
		if err != nil {
			return err
		}
		q.EndAt = end
	}
	if q.Action == "metric" {
		if q.Definition == nil || q.ID != 0 || q.HabitID != 0 || q.HabitVersion != 0 || q.Version < 0 {
			return tasks.ErrInvalid
		}
		return q.Definition.save(tx, q.Version, local, &out.Version)
	}
	if q.Definition != nil || q.HabitID < 0 || q.HabitVersion < 0 || (q.HabitID == 0) != (q.HabitVersion == 0) {
		return tasks.ErrInvalid
	}
	var old measurement
	var err error
	today := now.Format(time.DateOnly)
	switch q.Action {
	case "restore":
		if q.ID <= 0 || q.Version <= 0 || q != (healthRequest{Action: "restore", Instance: q.Instance, RequestID: q.RequestID, ID: q.ID, Version: q.Version}) {
			return tasks.ErrInvalid
		}
		return restoreMeasurement(tx, q.ID, q.Version, now, out)
	case "drink":
		if q != (healthRequest{Action: "drink", Instance: q.Instance, RequestID: q.RequestID, Amount: q.Amount, Date: q.Date,
			HabitID: q.HabitID, HabitVersion: q.HabitVersion}) || !ValidDate(q.Date) || q.Date > today {
			return tasks.ErrInvalid
		}
		q.Metric, q.Title = "water", "喝水"
		if q.Date == today {
			at := now.Truncate(time.Second)
			q.MeasuredAt = &at
		}
	case "create":
		if q.ID != 0 || q.Version != 0 {
			return tasks.ErrInvalid
		}
		if q.HabitID != 0 && q.Date == today && q.Time == "" && q.MeasuredAt == nil {
			// 只为当天直接累计的卡片补时，不能把运动分钟误填给距离或能量关联。
			var quick bool
			err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM habit_health_links l JOIN health_metrics m ON m.code=l.metric
				WHERE l.record_id=? AND l.metric=? AND l.mode='sum' AND m.aggregation='sum'
				AND l.valid_from<=? AND (l.valid_until IS NULL OR l.valid_until>?))`, q.HabitID, q.Metric, today, today).Scan(&quick)
			if err != nil {
				return err
			}
			if !quick {
				return tasks.ErrInvalid
			}
			at := now.Truncate(time.Second)
			q.MeasuredAt = &at
		}
	case "update", "delete", "read":
		if q.ID <= 0 || q.Version <= 0 || q.HabitID != 0 {
			return tasks.ErrInvalid
		}
		old, err = measurementByID(tx, q.ID)
		if err != nil {
			return err
		}
		if old.Version != q.Version {
			return tasks.ErrConflict
		}
		if q.Metric != "" && q.Metric != old.Metric {
			return tasks.ErrInvalid
		}
		if q.BodyOnly {
			// 旧接口允许饮水带提醒等附加字段。只改正文，保留原始时刻、时区和扩展值。
			if len(q.Body) > 60000 {
				return tasks.ErrInvalid
			}
			x := old
			x.Body = q.Body
			out.AffectedDates = []string{x.Date}
			out.AffectedHabits, err = storeMeasurement(tx, &x, old, now)
			out.ID, out.Version = x.ID, x.Version
			return err
		}
		if q.Action == "read" {
			if old.Metric != "med" || q != (healthRequest{Action: "read", Instance: q.Instance, RequestID: q.RequestID, ID: q.ID, Version: q.Version}) {
				return tasks.ErrInvalid
			}
			if _, due := tasks.MedicineDue(old.Date, old.Time, old.Timezone, old.MeasuredAt, now); !due || !old.Remind || old.Done {
				return tasks.ErrConflict
			}
			out.ID, out.Version = old.ID, old.Version
			_, err = tx.Exec("UPDATE health_details SET notice_read_version=version WHERE record_id=? AND version=? AND metric='med' AND deleted_at IS NULL", old.ID, old.Version)
			return err
		}
		if q.Action == "delete" {
			out.AffectedDates = []string{old.Date}
			out.ID, out.Version = old.ID, old.Version+1
			out.AffectedHabits, err = removeMeasurement(tx, old, now)
			return err
		}
		q.Metric = old.Metric
	default:
		return tasks.ErrInvalid
	}
	x := measurement{Metric: q.Metric, MeasuredAt: q.MeasuredAt, EndAt: q.EndAt, Secondary: q.Secondary,
		Record: Record{ID: q.ID, Title: q.Title, Date: q.Date, Time: q.Time, Body: q.Body, Tag: q.Tag, Done: q.Done, Remind: q.Remind, Distance: q.Distance, Kcal: q.Kcal}}
	if q.Amount != nil {
		x.Amount = *q.Amount
	} else if x.Metric != "sleep" && x.Metric != "med" {
		return tasks.ErrInvalid
	}
	// 历史快捷饮水只知道日期，不伪造时刻，保留原接口的日期精度。
	dateOnly := q.Action == "drink" && q.Date != today
	if dateOnly {
		x.Timezone = now.Location().String()
	}
	if err = x.validateMeasurement(tx, old, now, dateOnly); err != nil {
		return err
	}
	if q.HabitID != 0 {
		if err = tasks.ValidateHealthHabit(tx, q.HabitID, q.HabitVersion, x.Metric, x.Date, x.Distance, x.Kcal); err != nil {
			return err
		}
	}
	out.AffectedDates = []string{x.Date}
	if old.Date != "" && x.Date != old.Date {
		out.AffectedDates = []string{old.Date, x.Date}
	}
	out.AffectedHabits, err = storeMeasurement(tx, &x, old, now)
	out.ID, out.Version = x.ID, x.Version
	return err
}

func (m healthMetric) save(tx *sql.Tx, version int64, local bool, result *int64) error {
	switch m.Trend {
	case "":
		m.Trend = "observe"
	case "observe", "higher", "lower":
	case "range":
		if m.Minimum == nil || m.Maximum == nil {
			return tasks.ErrInvalid
		}
	default:
		return tasks.ErrInvalid
	}
	m.Name, m.Unit = strings.TrimSpace(m.Name), strings.TrimSpace(m.Unit)
	if !healthCode.MatchString(m.Code) || strings.EqualFold(m.Code, "bmi") || m.Name == "" || m.Unit == "" ||
		utf8.RuneCountInString(m.Name) > 60 || utf8.RuneCountInString(m.Unit) > 16 || strings.IndexFunc(m.Name+m.Unit, unicode.IsControl) >= 0 ||
		m.Minimum != nil && m.Maximum != nil && *m.Minimum > *m.Maximum {
		return tasks.ErrInvalid
	}
	var err error
	if version > 0 && (m.Minimum != nil || m.Maximum != nil) {
		var mood bool
		if err := tx.QueryRow("SELECT ?="+storage.MoodMetricSQL, m.Code).Scan(&mood); err != nil {
			return err
		}
		if mood && (m.Minimum != nil && (*m.Minimum < 1 || *m.Minimum > 5) ||
			m.Maximum != nil && (*m.Maximum < 1 || *m.Maximum > 5)) {
			return errors.New("心情参考范围应在 1 至 5 分之间")
		}
	}
	// 饮水显示目标与旧设置共享 prefs.goal。习惯目标及历史配置独立。
	var waterGoal int
	// 旧版隐藏、改名请求可以原样回传不带目标值的 observe 或 higher。
	if m.Code == "water" && (m.Maximum != nil || m.Trend != "higher" && (m.Trend != "observe" || m.Minimum != nil)) {
		return errors.New("饮水指标仅支持不低于每日目标")
	}
	if m.Code == "water" && m.Minimum != nil {
		goal := *m.Minimum
		if goal < 1 || goal > 50000 || goal != math.Trunc(goal) {
			return errors.New("饮水目标须为 1 至 50000 mL 的整数")
		}
		waterGoal = int(goal)
		m.Minimum = nil
	}
	if version == 0 {
		if m.Aggregation != "sum" && m.Aggregation != "measurement" {
			return tasks.ErrInvalid
		}
		err = tx.QueryRow(`INSERT INTO health_metrics(code,name,unit,aggregation,trend,sort_order,hidden,minimum,maximum)
           VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(code) DO NOTHING RETURNING version`,
			m.Code, m.Name, m.Unit, m.Aggregation, m.Trend, m.SortOrder, m.Hidden, m.Minimum, m.Maximum).Scan(result)
	} else {
		// 单位和统计方式不允许原地修改，否则会悄悄改变历史记录。
		err = tx.QueryRow(`UPDATE health_metrics SET name=?,trend=?,sort_order=?,hidden=?,minimum=?,maximum=?,version=version+1
            WHERE code=? AND version=? AND unit=? AND aggregation=? RETURNING version`,
			m.Name, m.Trend, m.SortOrder, m.Hidden, m.Minimum, m.Maximum, m.Code, version, m.Unit, m.Aggregation).Scan(result)
	}
	if err == sql.ErrNoRows {
		return tasks.ErrConflict
	}
	if err == nil && waterGoal != 0 {
		var current int
		if err := tx.QueryRow("SELECT value FROM prefs WHERE key='goal'").Scan(&current); err != nil {
			return err
		}
		if waterGoal != current {
			if !local {
				return errLocalWaterGoal
			}
			_, err = tx.Exec("UPDATE prefs SET value=? WHERE key='goal'", waterGoal)
		}
	}
	return err
}
