// Package records 定义各入口共用的记录校验、读写和统计规则。
package records

import (
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

type Record struct {
	FinanceID    int64   `json:"financeId,omitempty"`
	ID           int64   `json:"id"`
	Kind         string  `json:"kind"`
	Title        string  `json:"title"`
	Date         string  `json:"date"`
	Time         string  `json:"time"`
	Body         string  `json:"body"`
	Tag          string  `json:"tag"`
	Amount       float64 `json:"amount"`
	Distance     float64 `json:"distance"`
	Kcal         float64 `json:"kcal"`
	Done         bool    `json:"done"`
	Remind       bool    `json:"remind"`
	Updated      int64   `json:"updated"`
	Created      int64   `json:"created,omitempty"`
	Version      int64   `json:"version,omitempty"`
	TaskVersion  int64   `json:"taskVersion,omitempty"`
	HabitManaged bool    `json:"habitManaged,omitempty"`
	HabitVersion int64   `json:"habitVersion,omitempty"`
	// 旧客户端省略这两项时保留原值，显式 false / 0 才会取消置顶或移出文件夹。
	Pinned    *bool  `json:"pinned,omitempty"`
	FolderID  *int64 `json:"folderId,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

var kinds = map[string]string{"task": "待办", "habit": "习惯", "med": "用药", "water": "喝水", "weight": "体重", "sport": "运动", "count": "倒数日", "note": "记事", "expense": "支出", "income": "收入"}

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

func (r *Record) validateAt(clockDay string, location *time.Location) error {
	return r.validateFields(clockDay, location, false)
}

func (r *Record) validateFields(clockDay string, location *time.Location, extendedHealth bool) error {
	r.Title = strings.TrimSpace(r.Title)
	undatedTask := r.Kind == "task" && r.Date == "" && r.Time == "" && !r.Remind
	if (kinds[r.Kind] == "" && !(extendedHealth && r.Kind == "health")) || (!undatedTask && !ValidDate(r.Date)) {
		return errors.New("类别或日期无效")
	}
	// 任务在 SaveLegacy 事务中读取个人时区并验证时刻，避免受电脑时区的夏令时影响。
	if r.Time != "" && r.Kind != "task" {
		t, e := time.ParseInLocation("2006-01-02 15:04", clockDay+" "+r.Time, location)
		if e != nil || t.Format("2006-01-02 15:04") != clockDay+" "+r.Time {
			return errors.New("时间无效")
		}
	}
	if r.Remind && r.Time == "" {
		return errors.New("开启提醒需要选择时间")
	}
	if r.Kind != "note" && (r.Created != 0 || r.Version != 0 || r.Pinned != nil || r.FolderID != nil || r.RequestID != "") {
		return errors.New("仅备忘录支持这些字段")
	}
	if r.Title == "" && r.Kind != "note" || utf8.RuneCountInString(r.Title) > 120 ||
		len(r.Body) > 60000 || len(r.Tag) > 160 ||
		strings.IndexFunc(r.Title, func(c rune) bool { return c < 32 || c == 127 }) >= 0 {
		if r.Kind == "note" {
			return errors.New("标题最多 120 字且不能含控制符，正文最多 60000 字节，请检查标签长度")
		}
		return errors.New("请填写 1–120 字的名称，并检查备注长度")
	}
	if r.Kind == "expense" || r.Kind == "income" {
		if !(r.Amount > 0 && r.Amount <= 1e9) || math.Round(r.Amount*100)/100 != r.Amount {
			return errors.New("金额须在 0.01 至 10 亿元之间，最多两位小数")
		}
		if r.Remind || r.Done || r.Kcal != 0 || r.Distance != 0 {
			return errors.New("账目不支持提醒、打卡或运动数据")
		}
		r.Tag = strings.TrimSpace(r.Tag)
		if r.Tag == "" {
			r.Tag = "其他"
		}
		if strings.IndexFunc(r.Tag, func(c rune) bool { return c < 32 || c == 127 }) >= 0 {
			return errors.New("请检查账目分类")
		}
		return nil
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
