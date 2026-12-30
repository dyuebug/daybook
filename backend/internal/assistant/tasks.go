package assistant

import (
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/records"
	"daybook/backend/internal/tasks"
)

func (a *Service) tasks() ([]records.Record, error) {
	items, err := records.List(a.DB, records.Filter{Kind: "task", Day: time.Now().Format(time.DateOnly)})
	items = items[:min(50, len(items))]
	for i := range items {
		items[i].Body, items[i].Tag = "", ""
	}
	return items, err
}

// 网页和聊天共用带生命周期检查的待办事务。
func (a *Service) setTaskDone(id int64, done bool) (string, error) {
	title, err := tasks.MarkByID(a.DB, id, done)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", errors.New("更新待办失败")
	}
	return title, err
}

// 仅转换待办使用的时钟，账本、笔记和会话仍沿用原时间。
func (a *Service) taskTime(now time.Time) (time.Time, error) {
	loc, err := tasks.Location(a.DB)
	if err != nil {
		return time.Time{}, err
	}
	return now.In(loc), nil
}

func checkTaskReminder(day, clock string, now time.Time) error {
	due, err := tasks.TimePoint(day, clock, now.Location())
	if err != nil {
		return err
	}
	if !due.After(now) {
		return errors.New("提醒时间已过")
	}
	return nil
}

func (a *Service) todayTasks(now time.Time) (string, error) {
	now, err := a.taskTime(now)
	if err != nil {
		return "", err
	}
	rows, err := a.DB.Query(`SELECT id,title,time FROM records WHERE kind='task' AND `+tasks.VisibleRecordsSQL+`
 AND date=? AND done=0 ORDER BY time='',time,id LIMIT 13`, now.Format(time.DateOnly))
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var reply strings.Builder
	for n := 0; rows.Next(); n++ {
		if n == 12 {
			reply.WriteString("还有更多待办，请在日序中查看。")
			break
		}
		var id int64
		var title, clock string
		if err := rows.Scan(&id, &title, &clock); err != nil {
			return "", err
		}
		if clock != "" {
			clock += " "
		}
		fmt.Fprintf(&reply, "#%d %s%.60s\n", id, clock, title)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if reply.Len() == 0 {
		return "今天没有未完成的待办。", nil
	}
	return "今日待办\n" + strings.TrimSpace(reply.String()), nil
}

var (
	datePattern     = regexp.MustCompile(`^(今天|明天|后天|[0-9]{4}-[0-9]+-[0-9]+)( |$)`)
	clockPattern    = regexp.MustCompile(`^[0-9]+[:：]`)
	reminderPattern = regexp.MustCompile(`^(今天|明天|后天)? *(早上|上午|中午|下午|晚上)? *([0-9]{1,2}|[零一二三四五六七八九两]|十[一二三四五六七八九]?|二十[一二三]?)(?:点(半|[0-9]{1,2}分?)?|[:：]([0-9]{2})) *提醒我 *([^?？\n]+)$`)
)

func parseHour(text string) int {
	if hour, err := strconv.Atoi(text); err == nil {
		return hour
	}
	digits := map[rune]int{'一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	hour := 0
	for _, digit := range text {
		if digit == '十' {
			hour = max(1, hour) * 10
		} else {
			hour += digits[digit]
		}
	}
	return hour
}

func (a *Service) createReminder(parts []string, now time.Time) (string, bool, error) {
	args, err := reminderArgs(parts, now)
	if err != nil {
		return "", true, err
	}
	return a.createTask(args, now)
}

func reminderArgs(parts []string, now time.Time) (string, error) {
	hour := parseHour(parts[3])
	minute, _ := strconv.Atoi(strings.TrimSuffix(parts[4]+parts[5], "分"))
	if parts[4] == "半" {
		minute = 30
	}
	if parts[2] != "" && (hour < 1 || hour > 12) {
		return "", errors.New("请检查时段与小时，或使用 24 小时制")
	}
	day := parts[1]
	switch {
	case parts[2] == "晚上" && hour == 12:
		// “明天晚上十二点”指明天结束时，日期需要再往后一天。
		hour = 0
		day = now.AddDate(0, 0, dayOffset[day]+1).Format(time.DateOnly)
	case parts[2] == "中午" && hour < 6:
		hour += 12
	case (parts[2] == "下午" || parts[2] == "晚上") && hour < 12:
		hour += 12
	}
	args := fmt.Sprintf("%s %02d:%02d %s", day, hour, minute, parts[6])
	return strings.TrimSpace(args), nil
}

var dayOffset = map[string]int{"今天": 0, "明天": 1, "后天": 2}

func (a *Service) createTask(args string, now time.Time) (string, bool, error) {
	r, err := parseTaskArgs(args, now)
	if err != nil {
		return "", true, err
	}
	return a.saveTask(r, now)
}

func parseTaskArgs(args string, now time.Time) (records.Record, error) {
	today := now.Format(time.DateOnly)
	r := records.Record{Kind: "task", Date: today}
	if day := datePattern.FindStringSubmatch(args); day != nil {
		args = strings.TrimSpace(args[len(day[0]):])
		if offset, ok := dayOffset[day[1]]; ok {
			r.Date = now.AddDate(0, 0, offset).Format(time.DateOnly)
		} else {
			r.Date = day[1]
		}
	}
	if clockPattern.MatchString(args) {
		clock, title, _ := strings.Cut(args, " ")
		t, err := time.Parse("15:04", strings.ReplaceAll(clock, "：", ":"))
		if err != nil {
			return r, errors.New("时间无效，请使用 HH:mm 格式")
		}
		r.Time, r.Remind, args = t.Format("15:04"), true, title
	}
	r.Title = strings.TrimSpace(args)
	return r, nil
}

// 指令解析和模型提取共用写入校验，结构化字段不再重新解释为指令。
func (a *Service) saveTask(r records.Record, now time.Time) (string, bool, error) {
	today := now.Format(time.DateOnly)
	if r.Title == "" {
		return "", true, errors.New("请填写待办标题，例如 /task 明天 09:00 复习英语")
	}
	if !records.ValidDate(r.Date) || r.Date < today {
		return "", true, errors.New("日期或时间无效，请选择未来的提醒时间")
	}
	if r.Remind {
		if err := checkTaskReminder(r.Date, r.Time, now); err != nil {
			return "", true, err
		}
	}
	if err := records.Save(a.DB, &r); err != nil {
		return "", true, err
	}
	when := strings.TrimSpace(r.Date + " " + r.Time)
	return fmt.Sprintf("已添加待办 #%d「%s」\n%s", r.ID, r.Title, when), true, nil
}
