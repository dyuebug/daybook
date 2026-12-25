package records

import (
	"database/sql"
	"errors"
	"time"

	"daybook/backend/internal/storage"
)

type Filter struct {
	Day, Kind, Search string
	Offset            int
}

// List 按天查询返回全部记录，分类与搜索多读一条供页面判断是否还有下一页。
func List(db *sql.DB, f Filter) ([]Record, error) {
	return list(db, f, "", "")
}

func list(db *sql.DB, f Filter, direction, tag string) ([]Record, error) {
	if !ValidDate(f.Day) || f.Offset < 0 || f.Kind != "" && kinds[f.Kind] == "" && f.Kind != "all" && f.Kind != "ledger" {
		return nil, errors.New("筛选条件无效")
	}
	q := `SELECT id,kind,title,date,time,body,tag,amount,distance,kcal,
 CASE WHEN kind='habit' THEN EXISTS(SELECT 1 FROM checks WHERE record=id AND date=?) ELSE done END,remind,updated FROM records WHERE `
	args := []any{f.Day}
	switch f.Kind {
	case "":
		q += "(date=? OR (kind='habit' AND date<=?))"
		args = append(args, f.Day, f.Day)
	case "all":
		q += "1"
	case "ledger":
		if direction != "" && direction != "expense" && direction != "income" {
			return nil, errors.New("收支类型无效")
		}
		month, _ := parseDate(f.Day[:7] + "-01")
		q += "kind IN ('expense','income') AND date BETWEEN ? AND ?"
		args = append(args, month.Format(time.DateOnly), month.AddDate(0, 1, -1).Format(time.DateOnly))
		if direction != "" {
			q += " AND kind=?"
			args = append(args, direction)
		}
		if tag != "" {
			q += " AND tag=?"
			args = append(args, tag)
		}
	default:
		q += "kind=?"
		args = append(args, f.Kind)
	}
	if f.Search != "" {
		q += " AND (instr(lower(title),lower(?)) OR instr(lower(body),lower(?)) OR instr(lower(tag),lower(?)))"
		args = append(args, f.Search, f.Search, f.Search)
	}
	switch f.Kind {
	case "":
		q += " ORDER BY time='',time,id"
	case "task", "med":
		q += " ORDER BY done,CASE WHEN done THEN date END DESC,date,time='',time,id"
	case "count":
		q += " ORDER BY date<?,CASE WHEN date<? THEN date END DESC,date,id"
		args = append(args, f.Day, f.Day)
	default:
		q += " ORDER BY date DESC,time DESC,id DESC"
	}
	if f.Kind != "" {
		q += " LIMIT 51 OFFSET ?"
		args = append(args, f.Offset)
	}
	return storage.Query(db, q, func(rows *sql.Rows, r *Record) error {
		return rows.Scan(&r.ID, &r.Kind, &r.Title, &r.Date, &r.Time, &r.Body, &r.Tag, &r.Amount,
			&r.Distance, &r.Kcal, &r.Done, &r.Remind, &r.Updated)
	}, args...)
}

type Metric struct {
	Date     string  `json:"date"`
	Kind     string  `json:"kind"`
	N        int     `json:"n"`
	Done     int     `json:"done"`
	Amount   float64 `json:"amount"`
	Distance float64 `json:"distance"`
	Kcal     float64 `json:"kcal"`
}

// 只返回每天的摘要。习惯的应打卡次数从开始日期展开，实际次数来自 checks。
func Metrics(db *sql.DB, from, to string) ([]Metric, error) {
	start, startOK := parseDate(from)
	end, endOK := parseDate(to)
	if !startOK || !endOK || end.Before(start) || end.Sub(start) > 366*24*time.Hour {
		return nil, errors.New("范围须在 367 天内")
	}
	const query = `WITH RECURSIVE days(d) AS (SELECT ?1 UNION ALL SELECT date(d,'+1 day') FROM days WHERE d<?2)
 SELECT date,kind,count(*),sum(done),
 CASE WHEN kind IN ('expense','income') THEN sum(CAST(round(amount*100) AS INTEGER))/100.0 ELSE sum(amount) END,
 sum(distance),sum(kcal) FROM records WHERE date BETWEEN ?1 AND ?2 AND kind!='habit' GROUP BY date,kind
 UNION ALL SELECT d,'habit',count(*),(SELECT count(*) FROM checks WHERE date=d),0,0,0 FROM days JOIN records ON kind='habit' AND date<=d GROUP BY d`
	return storage.Query(db, query, func(rows *sql.Rows, m *Metric) error {
		return rows.Scan(&m.Date, &m.Kind, &m.N, &m.Done, &m.Amount, &m.Distance, &m.Kcal)
	}, from, to)
}
