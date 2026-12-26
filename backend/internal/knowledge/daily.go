package knowledge

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	_ "time/tzdata"
)

const dailyTemplate = `# {{date}} {{weekday}}

## 今日计划

- [ ]

## 工作记录

## 学习内容

## 临时想法

## 遇到的问题

## 今日总结

## 明日计划
`

var (
	errDailyHidden = errors.New("当天笔记或所在知识库已删除，请先从回收站恢复")
	errDailyZone   = errors.New("时区无效，请使用 Asia/Shanghai 等时区名")
	errDailyBook   = errors.New("请先创建知识库或在每日笔记设置中选择可用的知识库")
)

type dailySettings struct {
	BookID   string `json:"bookId"`
	Timezone string `json:"timezone"`
	Template string `json:"template"`
	Revision int64  `json:"revision"`
}
type dailyInput struct {
	Date string `json:"date"`
	Zone string `json:"zone"`
}
type dailyEntry struct {
	ID     string `json:"id"`
	BookID string `json:"bookId"`
	Date   string `json:"date"`
}

func dailyRoute(w http.ResponseWriter, r *http.Request) (operation, error) {
	switch r.Method + " " + r.URL.Path {
	case "GET /api/knowledge/daily/month":
		return func(tx *sql.Tx) (any, error) {
			month := r.URL.Query().Get("month")
			if _, err := time.Parse("2006-01", month); err != nil {
				return nil, errInput
			}
			rows, err := tx.Query(`SELECT a.day,v.title FROM kb_daily_notes a JOIN kb_visible_edits v ON v.id=a.node_id
			 WHERE a.day BETWEEN ? AND ? ORDER BY a.day`, month+"-01", month+"-31")
			if err != nil {
				return nil, err
			}
			return collect(rows, func(row scanner) (map[string]string, error) {
				var date, title string
				err := row.Scan(&date, &title)
				return map[string]string{"date": date, "title": title}, err
			})
		}, nil
	case "POST /api/knowledge/daily/open":
		return post(w, r, openDaily)
	case "POST /api/knowledge/daily/settings":
		return post(w, r, saveDailySettings)
	case "GET /api/knowledge/daily":
		return func(tx *sql.Tx) (any, error) {
			s, err := readDailySettings(tx)
			if err != nil {
				return nil, err
			}
			today, err := dailyToday(time.Now(), s.Timezone, r.URL.Query().Get("zone"))
			return map[string]any{"settings": s, "today": today, "defaultTemplate": dailyTemplate}, err
		}, nil
	}
	return nil, sql.ErrNoRows
}

func dailyToday(now time.Time, configured, device string) (string, error) {
	zone := configured
	if zone == "" {
		zone = device
	}
	if zone == "" {
		zone = "Local"
	}
	if len(zone) > 96 {
		return "", errDailyZone
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return "", errDailyZone
	}
	return now.In(loc).Format(time.DateOnly), nil
}

func readDailySettings(tx *sql.Tx) (dailySettings, error) {
	var s dailySettings
	err := tx.QueryRow(`SELECT coalesce(book_id,(SELECT id FROM kb_books WHERE deleted_at IS NULL ORDER BY sort_order,id LIMIT 1),''),
 timezone,coalesce(template,?),revision FROM kb_daily_settings WHERE id=1`, dailyTemplate).Scan(&s.BookID, &s.Timezone, &s.Template, &s.Revision)
	return s, err
}

func saveDailySettings(tx *sql.Tx, s dailySettings) (dailySettings, error) {
	if _, err := book(tx, s.BookID, false); err != nil {
		return dailySettings{}, errDailyBook
	}
	s.Timezone = strings.TrimSpace(s.Timezone)
	if _, err := dailyToday(time.Now(), s.Timezone, ""); err != nil {
		return dailySettings{}, err
	}
	if len(s.Template) > 16<<10 || strings.ContainsRune(s.Template, 0) || s.Revision < 1 {
		return dailySettings{}, errInput
	}
	err := changed(tx.Exec(`UPDATE kb_daily_settings SET book_id=?,timezone=?,template=?,revision=revision+1
 WHERE id=1 AND revision=?`, s.BookID, s.Timezone, s.Template, s.Revision))
	if err != nil {
		return dailySettings{}, err
	}
	return readDailySettings(tx)
}

func dailyFolder(tx *sql.Tx, bookID, parent, title string) (string, error) {
	var id string
	err := tx.QueryRow(`SELECT id FROM kb_nodes WHERE book_id=? AND parent_id IS nullif(?,'')
 AND title=? AND kind='folder' AND deleted_at IS NULL ORDER BY sort_order,id LIMIT 1`, bookID, parent, title).Scan(&id)
	if err != sql.ErrNoRows {
		return id, err
	}
	folder, err := createFolder(tx, createInput{bookID, parent, title})
	return folder.ID, err
}

func openDaily(tx *sql.Tx, p dailyInput) (dailyEntry, error) {
	var entry dailyEntry
	// 先获得写锁，使查询、按需建目录、创建正文和日期绑定成为同一个串行事务。
	if _, err := tx.Exec("UPDATE kb_daily_settings SET revision=revision WHERE id=1"); err != nil {
		return entry, err
	}
	s, err := readDailySettings(tx)
	if err != nil {
		return entry, err
	}
	if p.Date == "" {
		p.Date, err = dailyToday(time.Now(), s.Timezone, p.Zone)
		if err != nil {
			return entry, err
		}
	}
	day, err := time.Parse(time.DateOnly, p.Date)
	if err != nil || day.Year() < 1 {
		return entry, errInput
	}
	entry.Date = p.Date
	var hidden bool
	err = tx.QueryRow(`SELECT n.id,n.book_id,n.deleted_at IS NOT NULL OR b.deleted_at IS NOT NULL
 FROM kb_daily_notes a JOIN kb_nodes n ON n.id=a.node_id JOIN kb_books b ON b.id=n.book_id WHERE a.day=?`, p.Date).Scan(&entry.ID, &entry.BookID, &hidden)
	if hidden {
		return dailyEntry{}, errDailyHidden
	}
	if err != sql.ErrNoRows {
		return entry, err
	}
	if _, err = book(tx, s.BookID, false); err != nil {
		return dailyEntry{}, errDailyBook
	}
	parent := ""
	for _, title := range []string{"每日笔记", p.Date[:4], p.Date[5:7]} {
		parent, err = dailyFolder(tx, s.BookID, parent, title)
		if err != nil {
			return dailyEntry{}, err
		}
	}
	weekday := "星期" + string([]rune("日一二三四五六")[day.Weekday()])
	body := strings.NewReplacer("{{date}}", p.Date, "{{weekday}}", weekday).Replace(s.Template)
	doc, err := createDocument(tx, createDocumentInput{createInput: createInput{s.BookID, parent, p.Date}, Body: body})
	if err != nil {
		return dailyEntry{}, err
	}
	entry.ID, entry.BookID = doc.ID, doc.BookID
	_, err = tx.Exec("INSERT INTO kb_daily_notes(day,node_id) VALUES(?,?)", entry.Date, entry.ID)
	return entry, err
}
