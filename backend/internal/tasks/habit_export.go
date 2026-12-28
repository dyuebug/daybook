package tasks

import (
	"database/sql"
	"net/http"
	"net/url"

	"daybook/backend/internal/storage"
)

type exportOptions struct {
	events, notes bool
	metric        string
}

type reportExport struct {
	Events       []exportEntry `json:"events,omitempty"`
	Measurements []exportEntry `json:"measurements,omitempty"`
}

type exportEntry struct {
	Date      string   `json:"date"`
	Name      string   `json:"name"`
	Action    string   `json:"action"`
	Amount    float64  `json:"amount"`
	Unit      string   `json:"unit"`
	Secondary *float64 `json:"secondary,omitempty"`
	Time      string   `json:"time,omitempty"`
	At        *int64   `json:"at,omitempty"`
	End       *int64   `json:"end,omitempty"`
	Timezone  string   `json:"timezone,omitempty"`
	Note      string   `json:"note,omitempty"`
	HabitID   int64    `json:"habitId,omitempty"`
}

// 导出只接受当前实例的区间统计。明细及备注均需单独请求。
func parseExport(r *http.Request) (string, exportOptions, error) {
	var opts exportOptions
	p, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || p.Get("instance") == "" || p.Has("id") || p.Has("category") || p.Has("view") && p.Get("view") != "stats" {
		return "", opts, ErrInvalid
	}
	for _, key := range []string{"events", "notes", "metric"} {
		if p.Has(key) && (len(p[key]) != 1 || p.Get(key) == "" || key != "metric" && p.Get(key) != "1") {
			return "", opts, ErrInvalid
		}
	}
	opts = exportOptions{events: p.Has("events"), notes: p.Has("notes"), metric: p.Get("metric")}
	if opts.notes && !opts.events && opts.metric == "" {
		return "", opts, ErrInvalid
	}
	p.Del("events")
	p.Del("notes")
	p.Del("metric")
	return p.Encode(), opts, nil
}

// 超过明细上限时拒绝整个预览，避免用户下载到无提示截断的文件。
const exportLimit = 10000

func (out *habitReportData) loadExport(tx *sql.Tx, opts exportOptions) error {
	details := &reportExport{}
	out.Export = details
	var err error
	if opts.events {
		details.Events, err = storage.Query(tx, `SELECT e.record_id,e.date,r.title,e.action,e.amount/1000.0,
            (SELECT unit FROM habit_goals WHERE record_id=e.record_id AND effective<=e.date ORDER BY effective DESC LIMIT 1),
            e.occurred_at,e.timezone,CASE WHEN ? THEN e.note ELSE '' END
            FROM habit_meta h JOIN records r ON r.id=h.record_id JOIN habit_events e ON e.record_id=h.record_id
            WHERE h.deleted_at IS NULL AND e.revoked_at IS NULL AND e.date BETWEEN ? AND ?
            ORDER BY e.date,e.id LIMIT ?`, func(rows *sql.Rows, v *exportEntry) error {
			return rows.Scan(&v.HabitID, &v.Date, &v.Name, &v.Action, &v.Amount, &v.Unit, &v.At, &v.Timezone, &v.Note)
		}, opts.notes, out.From, out.To, exportLimit+1)
		if err != nil {
			return err
		}
		if len(details.Events) > exportLimit {
			return ErrInvalid
		}
	}
	if opts.metric == "" {
		return nil
	}
	var name, unit string
	err = tx.QueryRow("SELECT name,unit FROM health_metrics WHERE code=? AND hidden=0", opts.metric).Scan(&name, &unit)
	if err == sql.ErrNoRows {
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	source := opts.metric
	if source == "kcal" || source == "distance" {
		source = "sport"
	}
	details.Measurements, err = storage.Query(tx, `SELECT r.date,r.time,d.measured_at,d.end_at,d.timezone,
        CASE ?1 WHEN 'distance' THEN r.distance WHEN 'kcal' THEN r.kcal WHEN 'med' THEN r.done ELSE r.amount END,
        d.secondary,CASE WHEN ?2 THEN r.body ELSE '' END
        FROM records r JOIN health_details d ON d.record_id=r.id
        WHERE d.metric=?3 AND d.deleted_at IS NULL AND r.date BETWEEN ?4 AND ?5
        AND (?1!='distance' OR r.distance>0) AND (?1!='kcal' OR r.kcal>0)
        ORDER BY r.date,`+storage.HealthOrderTimeSQL+`,r.time,r.id LIMIT ?6`, func(rows *sql.Rows, v *exportEntry) error {
		v.Name, v.Unit, v.Action = name, unit, opts.metric
		return rows.Scan(&v.Date, &v.Time, &v.At, &v.End, &v.Timezone, &v.Amount, &v.Secondary, &v.Note)
	}, opts.metric, opts.notes, source, out.From, out.To, exportLimit+1-len(details.Events))
	if err != nil {
		return err
	}
	if len(details.Events)+len(details.Measurements) > exportLimit {
		return ErrInvalid
	}
	return nil
}
