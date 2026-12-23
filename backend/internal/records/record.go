// Package records 定义各入口共用的记录校验、读写和统计规则。
package records

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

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

// PublicTitle 仅允许待办、习惯和倒数日在外部提醒及订阅中展示原始标题。
func PublicTitle(kind, title, suffix string) string {
	switch kind {
	case "task", "habit", "count":
		return kinds[kind] + " · " + title
	}
	return kinds[kind] + suffix
}

func parseDate(s string) (time.Time, bool) {
	t, err := time.Parse(time.DateOnly, s)
	return t, err == nil && t.Year() >= 1900 && t.Year() <= 9998
}

func ValidDate(s string) bool {
	_, ok := parseDate(s)
	return ok
}

func (r *Record) validate() error {
	r.Title = strings.TrimSpace(r.Title)
	if kinds[r.Kind] == "" || !ValidDate(r.Date) {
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
	if r.Title == "" || utf8.RuneCountInString(r.Title) > 120 ||
		len(r.Body) > 60000 || len(r.Tag) > 160 ||
		strings.IndexFunc(r.Title, func(c rune) bool { return c < 32 || c == 127 }) >= 0 {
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
