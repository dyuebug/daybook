package records

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"daybook/backend/internal/countdate"
	"daybook/backend/internal/storage"
)

var (
	countdownColor      = regexp.MustCompile("^#[a-fA-F0-9]{6}$")
	errCountdownMissing = errors.New("倒数日、分类或背景图片不存在")
	errCountdownOrder   = errors.New("列表已变化，请刷新后再排序")
	errCategoryName     = errors.New("已有同名分类")
)

type countdown struct {
	ID              int64  `json:"id"`
	Kind            string `json:"kind"`
	Title           string `json:"title"`
	Date            string `json:"date"`
	Body            string `json:"body"`
	Tag             string `json:"tag"`
	Time            string `json:"time"`
	Remind          bool   `json:"remind"`
	Created         int64  `json:"created"`
	Updated         int64  `json:"updated"`
	Pinned          bool   `json:"pinned"`
	Archived        bool   `json:"archived"`
	SortOrder       int64  `json:"sortOrder"`
	CategoryID      int64  `json:"categoryId"`
	EventType       string `json:"eventType"`
	Icon            string `json:"icon"`
	Color           string `json:"color"`
	Background      string `json:"background"`
	StartDate       string `json:"startDate"`
	ShowProgress    bool   `json:"showProgress"`
	IncludeStartDay bool   `json:"includeStartDay"`
	RepeatType      string `json:"repeatType"`
	RepeatInterval  int    `json:"repeatInterval"`
	ReminderDays    int    `json:"reminderDays"`
	HasImage        bool   `json:"hasImage"`
	ImageFrom       int64  `json:"imageFrom,omitempty"`

	Milestones *MilestoneOptions `json:"milestones,omitempty"`
	Counting   *countingOptions  `json:"counting,omitempty"`
}

type countdownCategory struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	SortOrder int64  `json:"sortOrder"`
}

func countdowns(db *sql.DB) (any, error) {
	events, err := storage.Query(db, `SELECT r.id,r.kind,r.title,r.date,r.body,r.tag,r.time,r.remind,m.created,r.updated,
		m.pinned,m.archived,m.sort_order,coalesce(m.category_id,0),m.event_type,m.icon,m.color,m.background,
		m.start_date,m.show_progress,m.include_start_day,m.repeat_type,m.repeat_interval,m.reminder_days,
		EXISTS(SELECT 1 FROM countdown_images i WHERE i.record_id=r.id),p.value,w.value
		FROM countdown_meta m JOIN records r ON m.record_id=r.id
		LEFT JOIN prefs p ON p.key=?||r.id LEFT JOIN prefs w ON w.key=?||r.id
		WHERE r.kind='count' ORDER BY m.sort_order,r.id`,
		func(rows *sql.Rows, e *countdown) error {
			var config, counting []byte
			err := rows.Scan(&e.ID, &e.Kind, &e.Title, &e.Date, &e.Body, &e.Tag, &e.Time, &e.Remind, &e.Created, &e.Updated,
				&e.Pinned, &e.Archived, &e.SortOrder, &e.CategoryID, &e.EventType, &e.Icon, &e.Color, &e.Background,
				&e.StartDate, &e.ShowProgress, &e.IncludeStartDay, &e.RepeatType, &e.RepeatInterval, &e.ReminderDays, &e.HasImage, &config, &counting)
			if err != nil {
				return err
			}
			if config != nil {
				// 单个偏好损坏时停用该事件的里程碑，不阻碍其他倒数日使用。
				if json.Unmarshal(config, &e.Milestones) != nil || e.Milestones.Validate() != nil {
					e.Milestones = &MilestoneOptions{Mode: "elapsed", Days: []int{}}
				}
			}
			var opts countingOptions
			if counting != nil && json.Unmarshal(counting, &opts) == nil && opts.validate() == nil {
				e.Counting = &opts
			}
			return nil
		}, MilestonePrefix, countingPrefix)
	if err != nil {
		return nil, err
	}
	categories, err := storage.Query(db, "SELECT id,name,color,sort_order FROM countdown_categories ORDER BY sort_order,id",
		func(rows *sql.Rows, c *countdownCategory) error {
			return rows.Scan(&c.ID, &c.Name, &c.Color, &c.SortOrder)
		})
	if err != nil {
		return nil, err
	}
	var enabled bool
	var calendar []byte
	err = db.QueryRow(`SELECT coalesce((SELECT value FROM prefs WHERE key=?),'1')='1',
		(SELECT value FROM prefs WHERE key=?)`, MilestoneSwitch, workCalendarKey).Scan(&enabled, &calendar)
	return map[string]any{"events": events, "categories": categories, "milestonesEnabled": enabled, "workCalendar": readWorkCalendar(calendar)}, err
}

func validateCountdownAnchor(date, start, repeat string) error {
	if start != "" && (!ValidDate(start) || start >= date) {
		return errors.New("起始日期必须早于目标日期")
	}
	if repeat == "lunar" && !countdate.ValidLunar(date) {
		return errors.New("农历日期超出可用资料范围")
	}
	return nil
}

func (e *countdown) validate() error {
	if e.ID < 0 || e.CategoryID < 0 || e.ImageFrom < 0 || e.Kind != "" && e.Kind != "count" {
		return errors.New("倒数日编号或类别无效")
	}
	e.Kind = "count"
	switch e.EventType {
	case "":
		e.EventType = "normal"
	case "normal", "birthday", "anniversary", "exam", "holiday", "travel", "goal", "custom":
	default:
		return errors.New("事件类型无效")
	}
	switch e.Background {
	case "":
		e.Background = "soft"
	case "soft", "solid", "landscape", "image":
	default:
		return errors.New("背景样式无效")
	}
	if e.Color == "" {
		e.Color = "#267665"
	}
	e.Icon = strings.TrimSpace(e.Icon)
	if !countdownColor.MatchString(e.Color) || utf8.RuneCountInString(e.Icon) > 24 || strings.IndexFunc(e.Icon, unicode.IsControl) >= 0 {
		return errors.New("请检查图标和主题颜色")
	}
	switch e.RepeatType {
	case "":
		e.RepeatType = "none"
		if e.EventType == "birthday" {
			e.RepeatType = "yearly"
		}
	case "none", "weekly", "monthly", "yearly", "interval", "lunar":
	default:
		return errors.New("重复周期无效")
	}
	if e.RepeatInterval == 0 && e.RepeatType != "interval" {
		e.RepeatInterval = 1
	}
	if e.RepeatInterval < 1 || e.RepeatInterval > 36500 {
		return errors.New("重复间隔须为 1–36500 天")
	}
	if e.ReminderDays < 0 || e.ReminderDays > 3650 {
		return errors.New("提前提醒须在 0–3650 天内")
	}
	if e.ShowProgress && e.StartDate == "" {
		return errors.New("显示时间进度需要起始日期")
	}
	return validateCountdownAnchor(e.Date, e.StartDate, e.RepeatType)
}

// 仅启用的单次提醒有确定的发送日。停用时保留原时刻，重复提醒也只校验时分格式。
func (r *Record) validateCountdown(repeat string, advance int) error {
	if !r.Remind || repeat != "none" {
		return r.validateAt(r.Date, time.UTC)
	}
	day := r.Date
	if advance > 0 {
		if anchor, ok := parseDate(r.Date); ok {
			day = anchor.AddDate(0, 0, -advance).Format(time.DateOnly)
		}
	}
	return r.validateAt(day, time.Local)
}

// 旧客户端只写通用字段，保留所有扩展信息，并阻止无效的新锚点。
func saveLegacyCountdown(db *sql.DB, r *Record, keepTag bool) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var start, repeat, tag string
	var advance int
	err = tx.QueryRow(`SELECT m.start_date,m.repeat_type,r.tag,m.reminder_days FROM countdown_meta m JOIN records r ON r.id=m.record_id WHERE r.id=? AND r.kind='count'`, r.ID).Scan(&start, &repeat, &tag, &advance)
	if err == sql.ErrNoRows {
		return errCountdownMissing
	}
	if err != nil {
		return err
	}
	if err = validateCountdownAnchor(r.Date, start, repeat); err != nil {
		return err
	}
	if keepTag {
		r.Tag = tag
	}
	if err = r.validateCountdown(repeat, advance); err != nil {
		return err
	}
	if err = writeRecord(tx, r); err != nil {
		return err
	}
	return tx.Commit()
}

func saveCountdown(db *sql.DB, e *countdown, pic *countdownImage) error {
	if err := e.validate(); err != nil {
		return err
	}
	r := Record{ID: e.ID, Kind: e.Kind, Title: e.Title, Date: e.Date, Body: e.Body, Tag: e.Tag, Time: e.Time, Remind: e.Remind, Updated: time.Now().Unix()}
	if err := r.validateCountdown(e.RepeatType, e.ReminderDays); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if e.CategoryID != 0 {
		var exists bool
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM countdown_categories WHERE id=?)", e.CategoryID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errors.New("分类不存在，请重新选择")
		}
	}
	if e.ID != 0 {
		// 只允许写入倒数日，且保留历史客户端写入的通用数值。
		err = tx.QueryRow("SELECT amount,distance,kcal FROM records WHERE id=? AND kind='count'", e.ID).Scan(&r.Amount, &r.Distance, &r.Kcal)
		if err != nil {
			return err
		}
	}
	if err = writeRecord(tx, &r); err != nil {
		return err
	}
	err = tx.QueryRow(`UPDATE countdown_meta SET category_id=nullif(?,0),event_type=?,icon=?,color=?,background=?,
		pinned=?,archived=?,start_date=?,show_progress=?,include_start_day=?,repeat_type=?,repeat_interval=?,reminder_days=?
		WHERE record_id=? RETURNING created,sort_order`,
		e.CategoryID, e.EventType, e.Icon, e.Color, e.Background, e.Pinned, e.Archived, e.StartDate, e.ShowProgress, e.IncludeStartDay, e.RepeatType, e.RepeatInterval, e.ReminderDays, r.ID).Scan(&e.Created, &e.SortOrder)
	if err != nil {
		return err
	}
	if err = storeCountdownImage(tx, r.ID, e, pic); err != nil {
		return err
	}
	if e.Milestones != nil {
		if err = saveMilestones(tx, r.ID, e.Milestones); err != nil {
			return err
		}
	}
	if e.Counting != nil {
		if err = saveCounting(tx, r.ID, e.Counting); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	e.ID, e.Updated, e.Title = r.ID, r.Updated, r.Title
	e.ImageFrom = 0
	e.HasImage = e.Background == "image"
	return nil
}

func saveCountdownCategory(db *sql.DB, c *countdownCategory) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.ID < 0 || c.Name == "" || c.Name == "全部" || c.Name == "置顶" || c.Name == "未分类" || utf8.RuneCountInString(c.Name) > 32 || strings.IndexFunc(c.Name, unicode.IsControl) >= 0 {
		return errors.New("请填写 1–32 字的分类名，不能使用全部、置顶或未分类")
	}
	if c.Color == "" {
		c.Color = "#267665"
	}
	if !countdownColor.MatchString(c.Color) {
		return errors.New("分类颜色无效")
	}
	if c.ID == 0 {
		err := db.QueryRow(`INSERT OR IGNORE INTO countdown_categories(name,color,sort_order)
			VALUES(?,?,coalesce((SELECT max(sort_order) FROM countdown_categories),0)+1) RETURNING id,sort_order`, c.Name, c.Color).Scan(&c.ID, &c.SortOrder)
		if err == sql.ErrNoRows {
			return errCategoryName
		}
		return err
	}
	err := db.QueryRow("UPDATE OR IGNORE countdown_categories SET name=?,color=? WHERE id=? RETURNING sort_order", c.Name, c.Color, c.ID).Scan(&c.SortOrder)
	if err != sql.ErrNoRows {
		return err
	}
	var exists bool
	if err = db.QueryRow("SELECT EXISTS(SELECT 1 FROM countdown_categories WHERE id=?)", c.ID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return errCountdownMissing
	}
	return errCategoryName
}

func deleteCountdown(db *sql.DB, id int64, category bool) error {
	if id <= 0 {
		return errors.New("编号无效")
	}
	stmt := "DELETE FROM records WHERE id=? AND kind='count'"
	if category {
		stmt = "DELETE FROM countdown_categories WHERE id=?"
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(stmt, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errCountdownMissing
	}
	if !category {
		if _, err = tx.Exec("DELETE FROM prefs WHERE key IN (?1||?3,?2||?3)", MilestonePrefix, countingPrefix, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// 要求完整排列。其他设备增删过记录或分类时回滚整个批次。
func reorderCountdowns(db *sql.DB, ids []int64, category bool) error {
	count := "SELECT count(*) FROM countdown_meta"
	update := "UPDATE countdown_meta SET sort_order=? WHERE record_id=?"
	if category {
		count = "SELECT count(*) FROM countdown_categories"
		update = "UPDATE countdown_categories SET sort_order=? WHERE id=?"
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var total int
	if err = tx.QueryRow(count).Scan(&total); err != nil {
		return err
	}
	if ids == nil {
		return errors.New("请提供排序编号列表")
	}
	if len(ids) != total {
		return errCountdownOrder
	}
	seen := make(map[int64]bool, total)
	stmt, err := tx.Prepare(update)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, id := range ids {
		if id <= 0 || seen[id] {
			return errors.New("排序编号无效或重复")
		}
		seen[id] = true
		res, err := stmt.Exec(i+1, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return errCountdownOrder
		}
	}
	return tx.Commit()
}
