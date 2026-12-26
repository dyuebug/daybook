package records

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
)

const (
	workCalendarKey = "countdown.workCalendar"
	countingPrefix  = "countdown.counting."
)

// 每个事件仅保存计算方式和自定义星期，休息日与补班日由所有事件共享。
type countingOptions struct {
	Mode     string `json:"mode"`
	Weekdays []int  `json:"weekdays,omitempty"`
}

type workCalendar struct {
	Weekdays []int    `json:"weekdays"`
	RestDays []string `json:"restDays"`
	WorkDays []string `json:"workDays"`
}

func validateWeekdays(days []int, required bool) error {
	if required && len(days) == 0 {
		return errors.New("请至少选择一个工作日")
	}
	var seen [8]bool
	for _, d := range days {
		if d < 1 || d > 7 || seen[d] {
			return errors.New("星期须为 1–7 之间不重复的整数")
		}
		seen[d] = true
	}
	return nil
}

func (o *countingOptions) validate() error {
	if o.Mode != "natural" && o.Mode != "workday" && o.Mode != "custom" {
		return errors.New("倒数日计算方式无效")
	}
	return validateWeekdays(o.Weekdays, o.Mode == "custom")
}

func (c *workCalendar) validate() error {
	if err := validateWeekdays(c.Weekdays, true); err != nil {
		return err
	}
	if len(c.RestDays) > 1000 || len(c.WorkDays) > 1000 {
		return errors.New("特殊休息日和调休工作日各最多设置 1000 个")
	}
	seen := make(map[string]bool, len(c.RestDays)+len(c.WorkDays))
	for _, days := range [][]string{c.RestDays, c.WorkDays} {
		for _, day := range days {
			if !ValidDate(day) {
				return errors.New("请填写 1900–9998 年之间的有效日期")
			}
			if seen[day] {
				return errors.New("特殊休息日和调休工作日不能重复或冲突")
			}
			seen[day] = true
		}
	}
	if c.RestDays == nil {
		c.RestDays = []string{}
	}
	if c.WorkDays == nil {
		c.WorkDays = []string{}
	}
	return nil
}

func readWorkCalendar(raw []byte) workCalendar {
	var c workCalendar
	if raw == nil || json.Unmarshal(raw, &c) != nil || c.validate() != nil {
		return workCalendar{Weekdays: []int{1, 2, 3, 4, 5}, RestDays: []string{}, WorkDays: []string{}}
	}
	return c
}

func saveWorkCalendar(db *sql.DB, c *workCalendar) error {
	if err := c.validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = db.Exec("INSERT OR REPLACE INTO prefs(key,value) VALUES(?,?)", workCalendarKey, string(raw))
	return err
}

func saveCounting(tx *sql.Tx, id int64, o *countingOptions) error {
	if err := o.validate(); err != nil {
		return err
	}
	key := countingPrefix + strconv.FormatInt(id, 10)
	// 省略整个配置时保留旧值。显式切回默认值后无需继续存储。
	if o.Mode == "natural" && len(o.Weekdays) == 0 {
		_, err := tx.Exec("DELETE FROM prefs WHERE key=?", key)
		return err
	}
	raw, err := json.Marshal(o)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT OR REPLACE INTO prefs(key,value) VALUES(?,?)", key, string(raw))
	return err
}
