package records

import (
	"context"
	"database/sql"

	"daybook/backend/internal/storage"
)

type CalendarHealth struct {
	Metric      string   `json:"metric"`
	Aggregation string   `json:"aggregation"`
	Unit        string   `json:"unit"`
	Count       int      `json:"count"`
	Value       *float64 `json:"value,omitempty"`
	Secondary   *float64 `json:"secondary,omitempty"`
}

type CalendarHealthRow struct {
	CalendarHealth
	Date, Clock, Name string
	ID, Version       int64
	Done              bool
}

// 只读健康原件。习惯的日进度是健康投影，运动的距离和消耗也是原件附属字段。
const calendarHealthFrom = ` FROM records r
 JOIN health_details d ON d.record_id=r.id
 JOIN health_metrics m ON m.code=d.metric
 WHERE r.date>=?1 AND r.date<?2 AND d.deleted_at IS NULL AND m.hidden=0`

// CalendarHealthDays 按投影键统计，不取数值、用药名称或备注。
func CalendarHealthDays(ctx context.Context, tx *sql.Tx, from, until string, days map[string]int) error {
	rows, err := tx.QueryContext(ctx, `SELECT r.date,
	 count(DISTINCT d.metric) FILTER (WHERE d.metric!='med') + count(*) FILTER (WHERE d.metric='med')`+
		calendarHealthFrom+` GROUP BY r.date`, from, until)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var date string
		var n int
		if err := rows.Scan(&date, &n); err != nil {
			return err
		}
		days[date] += n
	}
	return rows.Err()
}

// ReadCalendarHealth 按原业务日读取。睡眠归醒来日，运动时间不能推定为开始时间。
// 测量值按健康页相同的规则选取最后一笔，旧时分和夏令时回拨均保留原域顺序。
func ReadCalendarHealth(ctx context.Context, tx *sql.Tx, from, until string, visit func(CalendarHealthRow) error) error {
	const query = `WITH original AS (
	 SELECT r.date,r.time,r.id,r.done,r.amount,d.secondary,d.version,d.metric,m.name,m.unit,m.aggregation,
	  CASE WHEN d.metric='med' THEN r.id END AS medicine,` + storage.HealthOrderTimeSQL + ` AS at
	 ` + calendarHealthFrom + `
	), ranked AS (
	 SELECT *,count(*) OVER day_metric AS n,sum(amount) OVER day_metric AS total,
	  row_number() OVER (day_metric ORDER BY at DESC,time DESC,id DESC) AS position
	 FROM original WINDOW day_metric AS (PARTITION BY date,metric,medicine)
	)
	SELECT date,name,metric,unit,aggregation,n,
	 CASE WHEN aggregation IN ('measurement','pair') THEN amount WHEN metric!='med' THEN total END,
	 secondary,CASE WHEN aggregation IN ('measurement','pair','med') THEN time ELSE '' END,
	 coalesce(medicine,0),version,done
	FROM ranked WHERE position=1 LIMIT 10001`
	rows, err := tx.QueryContext(ctx, query, from, until)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var r CalendarHealthRow
		if err := rows.Scan(&r.Date, &r.Name, &r.Metric, &r.Unit, &r.Aggregation, &r.Count, &r.Value, &r.Secondary, &r.Clock, &r.ID, &r.Version, &r.Done); err != nil {
			return err
		}
		if err := visit(r); err != nil {
			return err
		}
	}
	return rows.Err()
}
