package tasks

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	localDuration = `(?:半小时|[0-9]+(?:分钟|小时))`
	localClock    = `(?:早上|上午|中午|下午|晚上|凌晨)?\s*(?:[0-9]+|[零一二两三四五六七八九十]{1,3})(?:点(?:半|[0-9]+分?)?|[:：][0-9]+)`
)

var (
	localNote     = regexp.MustCompile("(?:备注|描述)[:：]")
	localCatalog  = regexp.MustCompile(`(@|#|清单[:：]|标签[:：])([^\s，。；,;#@]+)`)
	localPriority = regexp.MustCompile("优先级[:： ]?([高中低])|([高中低])优先级")
	localAlert    = regexp.MustCompile("(?:提前(" + localDuration + "|一天)|到期时?|准时)提醒我?|提醒我")
	localEstimate = regexp.MustCompile("(?:预计|耗时)?(" + localDuration + ")")
	localDate     = regexp.MustCompile(`今天|明天|大后天|后天|(?:本|这|下|每)?(?:周|星期)[一二三四五六日天]|[0-9]{4}-[0-9]{1,2}-[0-9]{1,2}|(?:[0-9]{4}年)?[0-9]{1,2}月[0-9]{1,2}[日号]`)
	// 避免只匹配复合表达式中的一部分，例如把每周一、三、五识别成每周一。
	localComplex = regexp.MustCompile(`(?:上|下下)(?:周|星期)[一二三四五六日天]|` +
		`(?:周|星期)[一二三四五六日天]\s*[-、,，到至和或~]\s*[一二三四五六日天]|` +
		`点(?:[零一二两三四五六七八九十]+[分刻]|[0-9]+分钟|多)|(?:小时|分钟)\s*以?后`)
	localApprox = regexp.MustCompile("左右|大约|大概|前后")
	localRepeat = regexp.MustCompile("每(?:个工作日|工作日|天|日|周|月|年)")
	localSlot   = regexp.MustCompile("(" + localClock + ")(?: *(?:至|到|[-~—]) *(" + localClock + "))?")
	localTime   = regexp.MustCompile(`(早上|上午|中午|下午|晚上|凌晨)?\s*([0-9]+|[零一二两三四五六七八九十]{1,3})(点|:|：)(半|[0-9]*)`)
	localVague  = regexp.MustCompile("早上|上午|中午|下午|晚上|凌晨|今晚|明晚|明早|周末|本周|下周|月底|下月|稍后|下班|每隔|每星期|提前")
)

// 本地预览只识别明确的格式，未识别的内容保留在标题里。
func aiLocal(text string, now time.Time, lists []TaskList, tags []Tag) []aiItem {
	var items []aiItem
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune("\r\n；;", r) }) {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		item := aiItem{ListID: InboxID}
		parts := localNote.Split(line, 2)
		if len(parts) == 2 {
			item.Body = strings.TrimSpace(parts[1])
		}
		title := localLabels(&item, parts[0], lists, tags)
		title = localTiming(&item, title, now)
		item.Title = strings.Trim(strings.Join(strings.Fields(title), " "), " ，,。")
		if item.Title == "" {
			item.Title = strings.Join(strings.Fields(line), " ")
			localWarn(&item, "请补充任务标题")
		}
		if runes := []rune(item.Title); len(runes) > 120 {
			item.Body = strings.TrimSpace(item.Title + "\n" + item.Body)
			item.Title = string(runes[:120])
			localWarn(&item, "标题超长，完整内容已转到描述")
		}
		items = append(items, item)
	}
	return items
}

func localWarn(item *aiItem, s string) {
	if !strings.Contains(item.Warning, s) {
		item.Warning = strings.TrimPrefix(item.Warning+"，"+s, "，")
	}
}

func localLabels(item *aiItem, title string, lists []TaskList, tags []Tag) string {
	if p := localPriority.FindStringSubmatch(title); p != nil {
		item.Priority = map[string]int{"低": 1, "中": 2, "高": 3}[p[1]+p[2]]
		title = strings.Replace(title, p[0], " ", 1)
	}
	hasList := false
	return localCatalog.ReplaceAllStringFunc(title, func(token string) string {
		p := localCatalog.FindStringSubmatch(token)
		if p[1] == "#" || strings.HasPrefix(p[1], "标签") {
			for _, tag := range tags {
				if tag.Name == p[2] {
					if !slices.Contains(item.TagIDs, tag.ID) {
						item.TagIDs = append(item.TagIDs, tag.ID)
					}
					return " "
				}
			}
		} else if !hasList {
			var id int64
			for _, list := range lists {
				if list.Name != p[2] || list.ArchivedAt != nil {
					continue
				}
				if id != 0 {
					id = 0
					break
				}
				id = list.ID
			}
			if id != 0 {
				item.ListID = id
				hasList = true
				return " "
			}
		}
		localWarn(item, "请确认清单或标签")
		return token
	})
}

func localMinutes(s string) int {
	switch s {
	case "半小时":
		return 30
	case "一天":
		return 1440
	case "":
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSuffix(s, "分钟"), "小时"))
	if err != nil || n > 525600 {
		return -1
	}
	if strings.HasSuffix(s, "小时") {
		n *= 60
	}
	return n
}

func localTiming(item *aiItem, title string, now time.Time) string {
	original := title
	alert := localAlert.FindStringSubmatch(title)
	if alert != nil {
		title = strings.Replace(title, alert[0], " ", 1)
	}
	durations := localEstimate.FindAllStringSubmatch(title, 2)
	approx := localApprox.MatchString(original) && (localSlot.MatchString(original) || localDate.MatchString(original) || len(durations) > 0)
	if approx || localComplex.MatchString(title) || len(durations) > 1 ||
		strings.Count(original, "提醒") > 1 || strings.Contains(title, "提前") && len(durations) > 0 {
		localWarn(item, "时间、重复或提醒组合较复杂，请手动确认")
		return original
	}
	if len(durations) == 1 {
		d := durations[0]
		if n := localMinutes(d[1]); n > 0 && n <= 1440 {
			item.EstimateMinutes = n
			title = strings.Replace(title, d[0], " ", 1)
		} else {
			localWarn(item, "请确认预计时长")
		}
	}
	title = localSchedule(item, title, now)
	if localVague.MatchString(title) {
		localWarn(item, "请确认日期与具体时间")
	}
	if alert != nil {
		n := localMinutes(alert[1])
		ambiguous := localVague.MatchString(title) || localSlot.MatchString(title)
		if item.DueDate != "" && n >= 0 && n <= 525600 && !ambiguous {
			item.Reminder = &n
			if item.DueTime == "" {
				localWarn(item, "全天任务按 23:59 计算提醒")
			}
		} else {
			localWarn(item, "请确认提醒时间")
		}
	}
	return title
}

func localSchedule(item *aiItem, title string, now time.Time) string {
	dates := localDate.FindAllString(title, 2)
	slots := localSlot.FindAllStringSubmatch(title, 2)
	if len(dates) > 1 || len(slots) > 1 {
		localWarn(item, "识别到多组日期或时间，请拆行或手动确认")
		return title
	}
	today := naturalDate(now.Format(time.DateOnly))
	if len(dates) > 0 {
		item.DueDate = localDay(dates[0], today, item)
		if !ValidDate(item.DueDate) {
			item.DueDate = ""
			localWarn(item, "日期无效，请确认")
			return title
		}
		title = strings.Replace(title, dates[0], " ", 1)
	}
	if rep := localRepeat.FindString(title); rep != "" {
		item.Repeat = map[string]string{"每个工作日": "weekdays", "每工作日": "weekdays", "每天": "daily", "每日": "daily", "每周": "weekly", "每月": "monthly", "每年": "yearly"}[rep]
		if item.DueDate == "" {
			if item.Repeat == "weekdays" && habitWeekday(today) > 5 {
				today = today.AddDate(0, 0, 8-habitWeekday(today))
			}
			item.DueDate = today.Format(time.DateOnly)
			localWarn(item, "请确认首次重复日期")
		}
		title = strings.Replace(title, rep, " ", 1)
	}
	if item.DueDate == "" {
		if len(slots) > 0 {
			localWarn(item, "请补充时间对应的日期")
		}
		return title
	}
	item.AllDay = true
	title = strings.Replace(title, "之前", " ", 1)
	if len(slots) == 0 {
		return title
	}
	slot := slots[0]
	s := Schedule{DueDate: item.DueDate, DueTime: localWall(slot[1], "")}
	if slot[2] != "" {
		s.StartDate, s.StartTime = s.DueDate, s.DueTime
		s.DueTime = localWall(slot[2], localTime.FindStringSubmatch(slot[1])[1])
	}
	if s.Normalize(now.Location()) != nil {
		localWarn(item, "时刻无效或有歧义，请确认时间")
		return title
	}
	if item.Repeat != "" && s.DueDate == now.Format(time.DateOnly) && s.DueTime < now.Format("15:04") {
		localWarn(item, "首次重复时间已过，请确认日期")
	}
	before, after, _ := strings.Cut(title, slot[0])
	afterStart, start := strings.CutPrefix(strings.TrimSpace(after), "开始")
	if slot[2] == "" && item.Repeat == "" && start {
		item.Schedule = Schedule{StartDate: s.DueDate, StartTime: s.DueTime}
		return before + " " + afterStart
	}
	item.Schedule = s
	return strings.Replace(title, slot[0], " ", 1)
}

func localDay(s string, today time.Time, item *aiItem) string {
	if n, ok := map[string]int{"今天": 0, "明天": 1, "后天": 2, "大后天": 3}[s]; ok {
		return today.AddDate(0, 0, n).Format(time.DateOnly)
	}
	if strings.ContainsAny(s, "周期") {
		last := []rune(s)
		weekday := min(7, slices.Index([]rune("一二三四五六日天"), last[len(last)-1])+1)
		delta := weekday - habitWeekday(today)
		switch {
		case strings.HasPrefix(s, "下"):
			delta += 7
		case strings.HasPrefix(s, "每"):
			item.Repeat = "weekly"
			delta = (delta + 7) % 7
		case !strings.HasPrefix(s, "本") && !strings.HasPrefix(s, "这") && delta < 0:
			delta += 7
			localWarn(item, "请确认星期对应的日期")
		}
		return today.AddDate(0, 0, delta).Format(time.DateOnly)
	}
	if strings.Contains(s, "月") && !strings.Contains(s, "年") {
		s = strconv.Itoa(today.Year()) + "年" + s
		localWarn(item, "未指定年份，请确认日期")
	}
	date := strings.NewReplacer("年", "-", "月", "-", "日", "", "号", "").Replace(s)
	t, err := time.Parse("2006-1-2", date)
	if err != nil {
		return ""
	}
	return t.Format(time.DateOnly)
}

func localWall(clock, period string) string {
	p := localTime.FindStringSubmatch(clock)
	if p[3] != "点" && len(p[4]) != 2 {
		return "?"
	}
	if p[1] != "" {
		period = p[1]
	}
	hour, err := strconv.Atoi(p[2])
	if err != nil {
		if strings.ContainsAny(p[2], "0123456789") {
			return "?"
		}
		hour = 0
		for _, r := range p[2] {
			if r == '十' {
				hour = max(1, hour) * 10
			} else if r == '两' {
				hour += 2
			} else {
				hour += slices.Index([]rune("零一二三四五六七八九"), r)
			}
		}
	}
	minute, _ := strconv.Atoi(p[4])
	if p[4] == "半" {
		minute = 30
	}
	if period != "" && (hour > 12 || hour < 1 || hour == 12 && period == "晚上") || period == "" && p[3] == "点" && hour > 0 && hour < 12 {
		return "?"
	}
	if hour < 12 && (period == "下午" || period == "晚上" || period == "中午" && hour < 6) {
		hour += 12
	}
	if hour == 12 && period == "凌晨" {
		hour = 0
	}
	return fmt.Sprintf("%02d:%02d", hour, minute)
}
