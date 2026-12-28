package records

import (
	"database/sql"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
)

type healthToday struct {
	Amount    *float64 `json:"amount"`
	Secondary *float64 `json:"secondary"`
	Count     int      `json:"count"`
	Time      string   `json:"time"`
}

func filterMetric(code, where string, args []any) (string, []any) {
	if code == "distance" || code == "kcal" {
		// 旧版运动表单省略的距离、消耗都存成 0，不能算作一次测量。
		where += " AND r." + code + ">0"
		code = "sport"
	}
	return where + " AND d.metric=?", append(args, code)
}

// 统计页只需可见指标的趋势与心情曲线，不读取测量列表、备注或今日习惯详情。
func reportTrends(tx *sql.Tx, instance, from, to, code string) (any, error) {
	metrics, err := storage.Query(tx, `SELECT code,name,unit,aggregation,trend,sort_order,version,
		CASE WHEN code='water' THEN CAST((SELECT value FROM prefs WHERE key='goal') AS REAL) ELSE minimum END,maximum
		FROM health_metrics WHERE hidden=0 ORDER BY sort_order,code`, func(rows *sql.Rows, m *healthMetric) error {
		return rows.Scan(&m.Code, &m.Name, &m.Unit, &m.Aggregation, &m.Trend, &m.SortOrder, &m.Version, &m.Minimum, &m.Maximum)
	})
	if err != nil {
		return nil, err
	}
	var mood string
	if err = tx.QueryRow("SELECT " + storage.MoodMetricSQL).Scan(&mood); err != nil {
		return nil, err
	}
	out := map[string]any{"instance": instance, "from": from, "to": to, "metrics": metrics, "moodMetric": mood}
	var selected *healthMetric
	for i := range metrics {
		m := &metrics[i]
		if m.Code == mood {
			out["mood"], err = readHealthTrend(tx, mood, true, "r.date BETWEEN ? AND ? AND d.metric=?", []any{from, to, mood})
			if err != nil {
				return nil, err
			}
			continue
		}
		if m.Code == "water" {
			m.Trend = "higher"
		}
		if selected == nil || m.Code == code {
			selected = m
		}
	}
	if selected != nil {
		out["metric"] = selected.Code
		where, args := filterMetric(selected.Code, "r.date BETWEEN ? AND ?", []any{from, to})
		out["summary"], err = readHealthTrend(tx, selected.Code, selected.Aggregation == "measurement" || selected.Aggregation == "pair", where, args)
	}
	return out, err
}

type healthPoint struct {
	Date      string   `json:"date"`
	Amount    float64  `json:"amount"`
	Secondary *float64 `json:"secondary"`
	Count     int      `json:"count"`
}

type healthTrend struct {
	Latest           *float64      `json:"latest"`
	Change           *float64      `json:"change"`
	Average          *float64      `json:"average"`
	Minimum          *float64      `json:"minimum"`
	Maximum          *float64      `json:"maximum"`
	LatestSecondary  *float64      `json:"latestSecondary"`
	ChangeSecondary  *float64      `json:"changeSecondary"`
	AverageSecondary *float64      `json:"averageSecondary"`
	MinimumSecondary *float64      `json:"minimumSecondary"`
	MaximumSecondary *float64      `json:"maximumSecondary"`
	Count            int           `json:"count"`
	Days             int           `json:"days"`
	Points           []healthPoint `json:"points"`
}

func healthSummary(tx *sql.Tx, out map[string]any, metrics []healthMetric, code, where string, args []any, now time.Time) error {
	var waterGoal float64
	if err := tx.QueryRow("SELECT value FROM prefs WHERE key='goal'").Scan(&waterGoal); err != nil {
		return err
	}
	overview := make(map[string]*healthToday, len(metrics))
	measured := make(map[string]bool, len(metrics))
	for i := range metrics {
		m := &metrics[i]
		if m.Code == "water" {
			m.Trend, m.Minimum, m.Maximum = "higher", &waterGoal, nil
		}
		overview[m.Code] = &healthToday{}
		measured[m.Code] = m.Aggregation == "measurement" || m.Aggregation == "pair"
	}
	if overview[code] == nil {
		return tasks.ErrInvalid
	}
	if err := readHealthToday(tx, now.Format(time.DateOnly), overview, measured); err != nil {
		return err
	}
	trend, err := readHealthTrend(tx, code, measured[code], where, args)
	if err != nil {
		return err
	}
	links, err := tasks.HealthProgress(tx, code, now.Format(time.DateOnly))
	if err != nil {
		return err
	}
	out["linkedHabits"] = links
	out["metric"] = code
	out["overview"], out["summary"] = overview, trend
	return nil
}

// 今日卡片与历史筛选相互独立。测量取最后一笔，累计取当天合计，用药只数已服次数。
func readHealthToday(tx *sql.Tx, today string, overview map[string]*healthToday, measured map[string]bool) error {
	rows, err := tx.Query(`SELECT d.metric,r.time,CASE d.metric WHEN 'med' THEN r.done ELSE r.amount END,
		d.secondary,r.distance,r.kcal FROM records r JOIN health_details d ON d.record_id=r.id
		WHERE r.date=? AND d.deleted_at IS NULL ORDER BY `+storage.HealthOrderTimeSQL+`,r.time,r.id`, today)
	if err != nil {
		return err
	}
	defer rows.Close()
	add := func(code, clock string, value float64, secondary *float64) {
		card := overview[code]
		if !measured[code] && card.Amount != nil {
			value += *card.Amount
		}
		card.Amount, card.Secondary, card.Time = &value, secondary, clock
		card.Count++
	}
	for rows.Next() {
		var metric, clock string
		var value, distance, kcal float64
		var secondary *float64
		if err = rows.Scan(&metric, &clock, &value, &secondary, &distance, &kcal); err != nil {
			return err
		}
		add(metric, clock, value, secondary)
		if metric == "sport" {
			if distance > 0 {
				add("distance", clock, distance, nil)
			}
			if kcal > 0 {
				add("kcal", clock, kcal, nil)
			}
		}
	}
	return rows.Err()
}

type healthSeries struct {
	latest, change, minimum, maximum, sum float64
	count                                 int
}

func (s *healthSeries) add(value float64) {
	if s.count == 0 || value < s.minimum {
		s.minimum = value
	}
	if s.count == 0 || value > s.maximum {
		s.maximum = value
	}
	s.change, s.latest = value-s.latest, value
	s.sum += value
	s.count++
}

func (s *healthSeries) values() (latest, change, average, minimum, maximum *float64) {
	if s.count == 0 {
		return
	}
	if s.count > 1 {
		change = &s.change
	}
	mean := s.sum / float64(s.count)
	return &s.latest, change, &mean, &s.minimum, &s.maximum
}

// 日趋势只返回有数据的日期。测量类按原始读数统计，图上同日取均值；
// 累计类按有记录日统计，显式零计入分母。避免只用当前页 50 条记录推算。
func readHealthTrend(tx *sql.Tx, code string, measured bool, where string, args []any) (healthTrend, error) {
	out := healthTrend{Points: []healthPoint{}}
	query := `SELECT r.date,CASE ? WHEN 'distance' THEN r.distance WHEN 'kcal' THEN r.kcal
		WHEN 'med' THEN r.done ELSE r.amount END,d.secondary FROM records r
		JOIN health_details d ON d.record_id=r.id WHERE d.deleted_at IS NULL AND ` + where +
		` ORDER BY r.date,` + storage.HealthOrderTimeSQL + `,r.time,r.id`
	rows, err := tx.Query(query, append([]any{code}, args...)...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var primary, secondary healthSeries
	for rows.Next() {
		var day string
		var value float64
		var second *float64
		if err := rows.Scan(&day, &value, &second); err != nil {
			return out, err
		}
		if out.Days == 0 || out.Points[out.Days-1].Date != day {
			out.Points = append(out.Points, healthPoint{Date: day})
			out.Days++
		}
		point := &out.Points[out.Days-1]
		point.Count++
		out.Count++
		point.Amount += value
		if measured {
			primary.add(value)
		}
		if second != nil {
			secondary.add(*second)
			if point.Secondary == nil {
				point.Secondary = new(float64)
			}
			*point.Secondary += *second
		}
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	for i := range out.Points {
		p := &out.Points[i]
		if measured {
			p.Amount /= float64(p.Count)
			if p.Secondary != nil {
				*p.Secondary /= float64(p.Count)
			}
		} else {
			primary.add(p.Amount)
		}
	}
	out.Latest, out.Change, out.Average, out.Minimum, out.Maximum = primary.values()
	out.LatestSecondary, out.ChangeSecondary, out.AverageSecondary, out.MinimumSecondary, out.MaximumSecondary = secondary.values()
	return out, nil
}
