package records

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
)

const visibleRecords = "(kind!='task' OR " + tasks.VisibleRecordsSQL + `) AND kind!='health'
 AND (kind!='habit' OR NOT EXISTS(SELECT 1 FROM habit_meta hm WHERE hm.record_id=records.id AND hm.deleted_at IS NOT NULL))
 AND (kind NOT IN ('water','weight','med','sport') OR NOT EXISTS(SELECT 1 FROM health_details hd WHERE hd.record_id=records.id AND hd.deleted_at IS NOT NULL))`

// 共用投影让旧首页和搜索读取新账库。手续费、利息和退款只按其收支影响展示。
func recordSource(db *sql.DB) string {
	if !finance.Ready(db) {
		return "(SELECT *,0 AS financeID,CAST(round(amount*100) AS INTEGER) AS minor FROM records WHERE " + visibleRecords + ")"
	}
	return `(SELECT *,0 AS financeID,0 AS minor FROM records WHERE kind NOT IN ('expense','income') AND ` + visibleRecords + `
 UNION ALL SELECT ` + strconv.FormatInt(finance.RecordOffset, 10) + `+t.id,
 CASE WHEN t.kind IN ('income','collect') THEN 'income' ELSE 'expense' END,
 json_extract(t.info,'$.title'),t.day,t.clock,json_extract(t.info,'$.note'),
 coalesce(c.name,CASE WHEN t.kind='transfer' THEN '手续费' ELSE '利息' END),
 CASE t.kind WHEN 'refund' THEN -t.amount WHEN 'transfer' THEN t.fee WHEN 'repay' THEN t.interest WHEN 'collect' THEN t.interest ELSE t.amount END/100.0,
 0,0,0,0,t.updated,t.id,
 CASE t.kind WHEN 'refund' THEN -t.amount WHEN 'transfer' THEN t.fee WHEN 'repay' THEN t.interest WHEN 'collect' THEN t.interest ELSE t.amount END
 FROM finance_transactions t LEFT JOIN finance_categories c ON c.id=t.category
 WHERE t.book=1 AND t.deleted=0 AND (t.stats OR t.fee>0 OR t.interest>0))`
}

type Filter struct {
	Day, Kind, Search string
	Offset            int
	FolderID          *int64
}

// List 按天查询返回全部记录，分类与搜索多读一条供页面判断是否还有下一页。
func List(db *sql.DB, f Filter) ([]Record, error) {
	return list(db, f, "", "")
}

func list(db *sql.DB, f Filter, direction, tag string) ([]Record, error) {
	if !ValidDate(f.Day) || f.Offset < 0 || f.Kind != "" && kinds[f.Kind] == "" && f.Kind != "all" && f.Kind != "ledger" {
		return nil, errors.New("筛选条件无效")
	}
	source := "(SELECT *,0 AS financeID FROM records)"
	if f.Kind != "note" {
		source = recordSource(db)
	}
	withHabits := f.Kind == "" || f.Kind == "habit" || f.Kind == "all"
	return listRecords(db, f, direction, tag, source, withHabits)
}

// CalendarDay 只为已启用的可编辑来源读取原记录，不读财务、提醒和倒数日正文。
func CalendarDay(tx *sql.Tx, date string, sources []string) ([]Record, error) {
	if !ValidDate(date) {
		return nil, errors.New("日期无效")
	}
	var selected []string
	withHabits := false
	for _, name := range sources {
		switch name {
		case "task":
			selected = append(selected, "'task'")
		case "habit":
			selected = append(selected, "'habit'")
			withHabits = true
		case "note":
			selected = append(selected, "'note'")
		case "health":
			selected = append(selected, "'water','weight','med','sport'")
		}
	}
	if len(selected) == 0 {
		return []Record{}, nil
	}
	source := "(SELECT *,0 AS financeID FROM records WHERE kind IN (" + strings.Join(selected, ",") + ") AND " + visibleRecords + ")"
	return listRecords(tx, Filter{Day: date}, "", "", source, withHabits)
}

type recordReader interface {
	storage.Queryer
	QueryRow(string, ...any) *sql.Row
}

func listRecords(db recordReader, f Filter, direction, tag, source string, withHabits bool) ([]Record, error) {
	args := []any{f.Day}
	habitDone := "0"
	if withHabits {
		loc, err := tasks.Location(db)
		if err != nil {
			return nil, err
		}
		args = append(args, time.Now().In(loc).Format(time.DateOnly))
		habitDone = tasks.HabitMetUntilSQL("id", "?1", "?2")
	}
	q := `SELECT id,kind,title,date,time,body,tag,amount,distance,kcal,
 CASE WHEN kind='habit' THEN ` + habitDone + ` ELSE done END,remind,updated,financeID,
 coalesce(m.created,0),coalesce(m.version,0),m.pinned,CASE WHEN kind='note' THEN coalesce(m.folder_id,0) END,
 coalesce(tm.version,0),
 CASE WHEN kind='habit' THEN EXISTS(SELECT 1 FROM habit_goals g WHERE g.record_id=id
 AND (g.kind!='daily' OR g.target!=1000 OR g.record_type!='')) OR EXISTS(SELECT 1 FROM habit_health_links l WHERE l.record_id=id) OR EXISTS(SELECT 1 FROM habit_special_days d WHERE d.record_id=id AND d.date=?1) OR EXISTS(SELECT 1 FROM habit_entries h WHERE h.record_id=id
 AND h.date=?1 AND (h.amount!=1000 OR h.note!='')) ELSE 0 END,
 CASE WHEN kind='habit' THEN coalesce((SELECT version FROM habit_meta WHERE record_id=id),0) ELSE 0 END
 FROM ` + source + ` LEFT JOIN note_meta m ON m.record_id=id AND kind='note'
 LEFT JOIN task_meta tm ON tm.record_id=id AND kind='task' WHERE `
	switch f.Kind {
	case "":
		q += "((kind!='habit' AND date=?1) OR (kind='habit' AND date<=?1 AND " + tasks.HabitScheduledSQL("id", "?1") + "))"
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
	if f.Kind == "" || f.Kind == "all" || f.Kind == "count" {
		q += " AND (kind!='count' OR NOT EXISTS (SELECT 1 FROM countdown_meta c WHERE c.record_id=id AND c.archived=1))"
	}
	if withHabits {
		q += " AND (kind!='habit' OR NOT EXISTS(SELECT 1 FROM habit_meta h WHERE h.record_id=id AND h.archived_at IS NOT NULL))"
	}
	if f.FolderID != nil {
		if f.Kind != "note" || *f.FolderID < 0 {
			return nil, errors.New("文件夹筛选条件无效")
		}
		q += " AND coalesce(m.folder_id,0)=?"
		args = append(args, *f.FolderID)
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
	case "note":
		q += " ORDER BY m.pinned DESC,updated DESC,m.subsecond DESC,id DESC"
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
			&r.Distance, &r.Kcal, &r.Done, &r.Remind, &r.Updated, &r.FinanceID, &r.Created, &r.Version, &r.Pinned, &r.FolderID, &r.TaskVersion, &r.HabitManaged, &r.HabitVersion)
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
	query := `WITH RECURSIVE days(d) AS (SELECT ?1 UNION ALL SELECT date(d,'+1 day') FROM days WHERE d<?2)
 SELECT date,kind,count(*),sum(done),
 CASE WHEN kind IN ('expense','income') THEN sum(minor)/100.0 ELSE sum(amount) END,
 sum(distance),sum(kcal) FROM ` + recordSource(db) + ` WHERE date BETWEEN ?1 AND ?2 AND kind!='habit'
 AND (kind!='count' OR NOT EXISTS (SELECT 1 FROM countdown_meta c WHERE c.record_id=id AND c.archived=1)) GROUP BY date,kind
 UNION ALL SELECT d,'habit',count(*),sum(EXISTS(SELECT 1 FROM checks WHERE record=r.id AND date=d)),0,0,0
 FROM days JOIN records r ON kind='habit' AND r.date<=d AND ` + tasks.HabitScheduledSQL("r.id", "d") + ` GROUP BY d`
	return storage.Query(db, query, func(rows *sql.Rows, m *Metric) error {
		return rows.Scan(&m.Date, &m.Kind, &m.N, &m.Done, &m.Amount, &m.Distance, &m.Kcal)
	}, from, to)
}
