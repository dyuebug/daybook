package backend

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	_ "modernc.org/sqlite"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type App struct {
	db           *sql.DB
	local        bool
	testSender   sender
	bindQQ       qqBinder
	pendingTests sync.Map
}
type Record struct {
	ID       int64   `json:"id"`
	Kind     string  `json:"kind"`
	Title    string  `json:"title"`
	Date     string  `json:"date"`
	Time     string  `json:"time"`
	Body     string  `json:"body"`
	Tag      string  `json:"tag"`
	Amount   float64 `json:"amount"`
	Distance float64 `json:"distance"`
	Kcal     float64 `json:"kcal"`
	Done     bool    `json:"done"`
	Remind   bool    `json:"remind"`
	Updated  int64   `json:"updated"`
}

var kinds = map[string]string{"task": "待办", "habit": "习惯", "med": "用药", "water": "喝水", "weight": "体重", "sport": "运动", "count": "倒数日", "note": "记事"}

const schema = `
PRAGMA journal_mode=WAL;
PRAGMA busy_timeout=5000;
PRAGMA foreign_keys=ON;
PRAGMA cache_size=-2048;
CREATE TABLE IF NOT EXISTS records(
 id INTEGER PRIMARY KEY AUTOINCREMENT, kind TEXT NOT NULL, title TEXT NOT NULL, date TEXT NOT NULL, time TEXT NOT NULL,
 body TEXT NOT NULL, tag TEXT NOT NULL, amount REAL NOT NULL, distance REAL NOT NULL, kcal REAL NOT NULL,
 done INTEGER NOT NULL, remind INTEGER NOT NULL, updated INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS by_date ON records(date,time,id);
CREATE INDEX IF NOT EXISTS by_kind ON records(kind,date,time,id);
CREATE INDEX IF NOT EXISTS by_reminder ON records(time,date) WHERE remind=1;
CREATE TABLE IF NOT EXISTS checks(
 record INTEGER REFERENCES records(id) ON DELETE CASCADE, date TEXT NOT NULL, PRIMARY KEY(record,date)
);
CREATE INDEX IF NOT EXISTS check_date ON checks(date,record);
CREATE TABLE IF NOT EXISTS prefs(key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS channels(kind TEXT PRIMARY KEY,config TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS deliveries(
 record INTEGER REFERENCES records(id) ON DELETE CASCADE, date TEXT NOT NULL, time TEXT NOT NULL,
 channel TEXT NOT NULL, state TEXT NOT NULL, attempts INTEGER DEFAULT 0, next INTEGER DEFAULT 0,
 PRIMARY KEY(record,date,time,channel)
);
CREATE INDEX IF NOT EXISTS by_delivery ON deliveries(state,next);
`

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(schema); err == nil {
		_, err = db.Exec(`INSERT OR IGNORE INTO prefs VALUES ('feed',?),('pair',?),('goal','2000')`, rand.Text()+rand.Text(), rand.Text())
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
func (a *App) pref(key string) string {
	var s string
	if a.db.QueryRow("SELECT value FROM prefs WHERE key=?", key).Scan(&s) != nil {
		return ""
	}
	return s
}
func validDate(s string) bool {
	t, e := time.Parse(time.DateOnly, s)
	return e == nil && t.Year() >= 1900 && t.Year() <= 9998
}
func (r *Record) validate() error {
	r.Title = strings.TrimSpace(r.Title)
	if kinds[r.Kind] == "" || !validDate(r.Date) {
		return errors.New("类别或日期无效")
	}
	if r.Time != "" {
		t, e := time.ParseInLocation("2006-01-02 15:04", r.Date+" "+r.Time, time.Local)
		if e != nil || t.Format("2006-01-02 15:04") != r.Date+" "+r.Time {
			return errors.New("时间无效")
		}
	}
	if r.Remind && r.Time == "" {
		return errors.New("开启提醒需要选择时间")
	}
	if r.Title == "" || utf8.RuneCountInString(r.Title) > 120 || len(r.Body) > 60000 || len(r.Tag) > 160 || strings.ContainsAny(r.Title, "\r\n") || strings.IndexFunc(r.Title, func(c rune) bool { return c < 32 || c == 127 }) >= 0 {
		return errors.New("请填写 1–120 字的名称，并检查备注长度")
	}
	if r.Amount < 0 || r.Amount > 1e6 || r.Distance < 0 || r.Distance > 1e5 || r.Kcal < 0 || r.Kcal > 1e6 {
		return errors.New("数值超出范围")
	}
	if (r.Kind == "sport" || r.Kind == "weight" || r.Kind == "water") && r.Amount <= 0 {
		return errors.New("记录数值必须大于零")
	}
	if r.Kind != "task" && r.Kind != "med" {
		r.Done = false
	}
	return nil
}
func (a *App) save(r *Record) error {
	if e := r.validate(); e != nil {
		return e
	}
	r.Updated = time.Now().Unix()
	args := []any{r.Title, r.Date, r.Time, r.Body, r.Tag, r.Amount, r.Distance, r.Kcal, r.Done, r.Remind, r.Updated, r.Kind}
	if r.ID == 0 {
		result, e := a.db.Exec(`INSERT INTO records(title,date,time,body,tag,amount,distance,kcal,done,remind,updated,kind) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, args...)
		if e != nil {
			return e
		}
		r.ID, e = result.LastInsertId()
		return e
	}
	result, e := a.db.Exec(`UPDATE records SET title=?,date=?,time=?,body=?,tag=?,amount=?,distance=?,kcal=?,done=?,remind=?,updated=? WHERE kind=? AND id=? AND NOT EXISTS (SELECT 1 FROM checks WHERE record=? AND date<?)`, append(args, r.ID, r.ID, r.Date)...)
	if e != nil {
		return e
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return errors.New("记录不存在，或开始日期晚于已有打卡")
	}
	return nil
}
func (a *App) mark(id int64, date string, done bool) error {
	if !validDate(date) {
		return errors.New("日期无效")
	}
	tx, e := a.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var kind, start string
	if e = tx.QueryRow("SELECT kind,date FROM records WHERE id=?", id).Scan(&kind, &start); e != nil {
		return e
	}
	switch kind {
	case "habit":
		if date < start || date > time.Now().Format(time.DateOnly) {
			return errors.New("只能在开始日至今天之间打卡")
		}
		if done {
			_, e = tx.Exec("INSERT OR IGNORE INTO checks VALUES(?,?)", id, date)
		} else {
			_, e = tx.Exec("DELETE FROM checks WHERE record=? AND date=?", id, date)
		}
	case "task", "med":
		_, e = tx.Exec("UPDATE records SET done=?,updated=? WHERE id=?", done, time.Now().Unix(), id)
	default:
		return errors.New("该记录无需打卡")
	}
	if e != nil {
		return e
	}
	return tx.Commit()
}

type Filter struct {
	Day, Kind, Search string
	Offset            int
}

func (a *App) list(f Filter) ([]Record, error) {
	if !validDate(f.Day) || f.Offset < 0 || f.Kind != "" && kinds[f.Kind] == "" && f.Kind != "all" {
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
	rows, e := a.db.Query(q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Record{}
	for rows.Next() {
		var r Record
		if e = rows.Scan(&r.ID, &r.Kind, &r.Title, &r.Date, &r.Time, &r.Body, &r.Tag, &r.Amount, &r.Distance, &r.Kcal, &r.Done, &r.Remind, &r.Updated); e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	return out, rows.Err()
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
func (a *App) metrics(from, to string) ([]Metric, error) {
	start, _ := time.Parse(time.DateOnly, from)
	end, _ := time.Parse(time.DateOnly, to)
	if !validDate(from) || !validDate(to) || end.Before(start) || end.Sub(start) > 366*24*time.Hour {
		return nil, fmt.Errorf("范围须在 367 天内")
	}
	rows, e := a.db.Query(`WITH RECURSIVE days(d) AS (SELECT ?1 UNION ALL SELECT date(d,'+1 day') FROM days WHERE d<?2)
 SELECT date,kind,count(*),sum(done),sum(amount),sum(distance),sum(kcal) FROM records WHERE date BETWEEN ?1 AND ?2 AND kind!='habit' GROUP BY date,kind
 UNION ALL SELECT d,'habit',count(*),(SELECT count(*) FROM checks WHERE date=d),0,0,0 FROM days JOIN records ON kind='habit' AND date<=d GROUP BY d`, from, to)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Metric{}
	for rows.Next() {
		var m Metric
		if e = rows.Scan(&m.Date, &m.Kind, &m.N, &m.Done, &m.Amount, &m.Distance, &m.Kcal); e != nil {
			return nil, e
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
