package ical

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/calendar"
)

const FileLimit = 1 << 20
const lineLimit = 128 << 10
const basicDate = "20060102"

var dayNames = []string{"", "MO", "TU", "WE", "TH", "FR", "SA", "SU"}

func malformed(reason string) error { return fmt.Errorf("%w：%s", calendar.ErrInvalid, reason) }

type property struct{ name, params, value string }
type component map[string][]property

func (c component) first(name string) property {
	if len(c[name]) > 0 {
		return c[name][0]
	}
	return property{}
}

// 仅解析一个 VCALENDAR。嵌套组件和有潜在外部作用的属性整份拒绝。
func Parse(content string) ([]calendar.ExchangeGroup, error) {
	if len(content) > FileLimit || !validText(content) {
		return nil, malformed("文件应为不超过 1 MiB 的 UTF-8 文本")
	}
	content = strings.TrimPrefix(strings.ReplaceAll(content, "\r\n", "\n"), "\ufeff")
	if strings.Contains(content, "\r") || strings.Count(content, "\n") > 40000 {
		return nil, malformed("文件换行或行数无效")
	}
	lines := []string{}
	var unfolded strings.Builder
	for _, line := range strings.Split(strings.TrimSuffix(content, "\n"), "\n") {
		if line == "" {
			return nil, malformed("意外空行")
		}
		if line[0] == ' ' || line[0] == '\t' {
			if unfolded.Len() == 0 {
				return nil, malformed("折行无效")
			}
			unfolded.WriteString(line[1:])
		} else {
			if unfolded.Len() > 0 {
				lines = append(lines, unfolded.String())
				unfolded.Reset()
			}
			unfolded.WriteString(line)
		}
		if unfolded.Len() > lineLimit {
			return nil, malformed("展开后单行超过 128 KiB")
		}
	}
	lines = append(lines, unfolded.String())
	if len(lines) < 3 || !strings.EqualFold(lines[0], "BEGIN:VCALENDAR") || !strings.EqualFold(lines[len(lines)-1], "END:VCALENDAR") {
		return nil, malformed("缺少 VCALENDAR 边界")
	}
	var cur component
	byUID := map[string][]component{}
	order := []string{}
	count := 0
	version := false
	for _, line := range lines[1 : len(lines)-1] {
		head, value, ok := strings.Cut(line, ":")
		name, params, _ := strings.Cut(head, ";")
		name = strings.ToUpper(name)
		if !ok || name == "" {
			return nil, malformed("属性格式无效")
		}
		switch name {
		case "BEGIN":
			if cur != nil || params != "" || !strings.EqualFold(value, "VEVENT") {
				return nil, malformed("仅支持 VEVENT，不能包含闹钟、自定义时区或其他组件")
			}
			cur = component{}
		case "END":
			if cur == nil || params != "" || !strings.EqualFold(value, "VEVENT") {
				return nil, malformed("组件边界无效")
			}
			uid, err := textValue(cur.first("UID"))
			if err != nil || strings.TrimSpace(uid) == "" || len(cur["UID"]) != 1 || len(uid) > 512 {
				return nil, malformed("需要唯一、非空的 UID，最多 512 字节")
			}
			if _, seen := byUID[uid]; !seen {
				order = append(order, uid)
			}
			byUID[uid] = append(byUID[uid], cur)
			count++
			if count > 1000 || len(order) > 500 {
				return nil, malformed("最多导入 500 组、1000 个 VEVENT")
			}
			cur = nil
		case "ATTACH", "IMAGE", "SOURCE", "URL", "TZURL", "CONFERENCE":
			return nil, malformed("不支持附件或外部资源")
		default:
			if cur != nil {
				cur[name] = append(cur[name], property{name, params, value})
			} else if name == "VERSION" && value == "2.0" && !version {
				version = true
			} else if name != "PRODID" && !(name == "CALSCALE" && strings.EqualFold(value, "GREGORIAN")) && !strings.HasPrefix(name, "X-") {
				return nil, malformed("不支持的日历属性 " + name)
			}
		}
	}
	if !version || cur != nil || len(order) == 0 {
		return nil, malformed("需要完整的 iCalendar 2.0 日程")
	}
	groups := make([]calendar.ExchangeGroup, 0, len(order))
	for _, uid := range order {
		g := calendar.ExchangeGroup{UID: uid, Changes: map[string]*calendar.EventFields{}}
		if err := parseGroup(&g, byUID[uid]); err != nil {
			g.Problem = err.Error()
		}
		groups = append(groups, g)
	}
	return groups, nil
}

func textValue(p property) (string, error) {
	if p.params != "" && !strings.EqualFold(p.params, "VALUE=TEXT") {
		return "", errors.New("不支持文本参数 " + p.name)
	}
	var result strings.Builder
	for i := 0; i < len(p.value); i++ {
		ch := p.value[i]
		if ch == '\\' {
			i++
			if i >= len(p.value) {
				return "", errors.New("转义不完整")
			}
			ch = p.value[i]
			switch ch {
			case 'n', 'N':
				ch = '\n'
			case '\\', ';', ',':
			default:
				return "", errors.New("文本转义无效")
			}
		}
		result.WriteByte(ch)
	}
	return result.String(), nil
}

type wall struct{ date, clock, zone string }

func dateValue(p property) (wall, error) {
	var w wall
	value := ""
	if p.params != "" {
		for _, pair := range strings.Split(p.params, ";") {
			k, v, _ := strings.Cut(pair, "=")
			switch strings.ToUpper(k) {
			case "TZID":
				if w.zone != "" || v == "" || strings.EqualFold(v, "Local") {
					return w, errors.New("TZID 无效")
				}
				w.zone = v
			case "VALUE":
				if value != "" || v == "" {
					return w, errors.New("日期类型无效")
				}
				value = strings.ToUpper(v)
			default:
				return w, errors.New("不支持参数 " + k)
			}
		}
	}
	layout := "20060102T150405"
	switch {
	case value == "DATE" && w.zone == "":
		layout = basicDate
	case value != "" && value != "DATE-TIME":
		return w, errors.New("日期类型与时区不匹配")
	case strings.HasSuffix(p.value, "Z") && w.zone == "":
		layout = stamp
		w.zone = "UTC"
	case w.zone == "":
		return w, errors.New("定时时刻需要 UTC 或 IANA TZID")
	}
	t, err := time.Parse(layout, p.value)
	if err != nil || t.Second() != 0 || t.Format(layout) != p.value {
		return w, errors.New("日期无效或不是整分钟 " + p.name)
	}
	w.date = t.Format(time.DateOnly)
	if w.zone != "" {
		w.clock = t.Format("15:04")
	}
	return w, nil
}

func parseRule(p property, t calendar.Timing) (calendar.Rule, error) {
	var r calendar.Rule
	if p.name == "" {
		return r, nil
	}
	if p.params != "" {
		return r, errors.New("不支持 RRULE 参数")
	}
	seen := map[string]bool{}
	for _, pair := range strings.Split(strings.ToUpper(p.value), ";") {
		key, v, _ := strings.Cut(pair, "=")
		if seen[key] || v == "" {
			return r, errors.New("重复或空的 RRULE 参数")
		}
		seen[key] = true
		switch key {
		case "FREQ":
			r.Frequency = strings.ToLower(v)
		case "INTERVAL", "COUNT":
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return r, errors.New("间隔和次数需为正数")
			}
			if key == "COUNT" {
				r.Count = n
			} else {
				r.Interval = n
			}
		case "BYDAY":
			for _, day := range strings.Split(v, ",") {
				idx := slices.Index(dayNames, day)
				if idx < 1 {
					return r, errors.New("BYDAY 仅支持周重复星期")
				}
				r.Weekdays = append(r.Weekdays, idx)
			}
		case "UNTIL":
			layout := stamp
			if t.AllDay {
				layout = basicDate
			}
			u, err := time.Parse(layout, v)
			if err != nil || u.Format(layout) != v {
				return r, errors.New("UNTIL 需要与开始类型匹配的日期或 UTC 时刻")
			}
			if !t.AllDay {
				loc, err := calendar.Zone(t.Timezone)
				if err != nil {
					return r, err
				}
				u = u.In(loc)
				if u.Format("15:04") < t.StartTime {
					u = u.AddDate(0, 0, -1)
				}
			}
			r.Until = u.Format(time.DateOnly)
		default:
			return r, errors.New("不支持 RRULE 参数 " + key)
		}
	}
	if r.Frequency == "" || r.Frequency == "none" {
		return r, errors.New("RRULE 缺少有效频率")
	}
	return r, nil
}

func fields(c component) (calendar.EventFields, error) {
	var f calendar.EventFields
	for key, values := range c {
		if len(values) > 1 && key != "EXDATE" {
			return f, errors.New("重复属性 " + key)
		}
		switch key {
		case "UID", "DTSTAMP", "CREATED", "LAST-MODIFIED", "SEQUENCE", "DTSTART", "DTEND", "SUMMARY", "DESCRIPTION", "LOCATION", "TRANSP", "RECURRENCE-ID", "RRULE", "EXDATE":
		default:
			return f, errors.New("不支持属性 " + key)
		}
	}
	for k, dst := range map[string]*string{"SUMMARY": &f.Title, "DESCRIPTION": &f.Description, "LOCATION": &f.Location} {
		v, err := textValue(c.first(k))
		if err != nil {
			return f, err
		}
		*dst = v
	}
	tr := c.first("TRANSP")
	f.Busy = !strings.EqualFold(tr.value, "TRANSPARENT")
	if tr.params != "" || tr.name != "" && f.Busy && !strings.EqualFold(tr.value, "OPAQUE") {
		return f, errors.New("忙闲状态无效")
	}
	a, err := dateValue(c.first("DTSTART"))
	if err != nil {
		return f, err
	}
	f.StartDate, f.StartTime, f.Timezone, f.AllDay = a.date, a.clock, a.zone, a.zone == ""
	if f.AllDay && len(c["DTEND"]) == 0 {
		day, _ := time.Parse(time.DateOnly, a.date)
		f.EndDate = day.AddDate(0, 0, 1).Format(time.DateOnly)
	} else {
		b, err := dateValue(c.first("DTEND"))
		if err != nil || b.zone != a.zone {
			return f, errors.New("需要同类型、同时区的结束时间")
		}
		f.EndDate, f.EndTime = b.date, b.clock
	}
	f.Rule, err = parseRule(c.first("RRULE"), f.Timing)
	if err != nil {
		return f, err
	}
	return f, f.Timing.Validate()
}

func parseGroup(g *calendar.ExchangeGroup, components []component) error {
	var master component
	for _, c := range components {
		if len(c["RECURRENCE-ID"]) == 0 {
			if master != nil {
				return errors.New("同一 UID 存在多个母项")
			}
			master = c
		}
	}
	if master == nil {
		return errors.New("孤立例外，缺少母项")
	}
	f, err := fields(master)
	g.Master = f
	if err != nil {
		return err
	}
	add := func(p property, v *calendar.EventFields) error {
		w, err := dateValue(p)
		if err != nil {
			return err
		}
		if w.zone != f.Timezone || w.clock != f.StartTime {
			return errors.New("例外必须使用母项原时区和开始时间")
		}
		if _, seen := g.Changes[w.date]; seen {
			return errors.New("同一实例重复或冲突 " + w.date)
		}
		if len(g.Changes) >= 1000 {
			return errors.New("单组例外超过 1000")
		}
		g.Changes[w.date] = v
		return nil
	}
	for _, p := range master["EXDATE"] {
		for _, value := range strings.Split(p.value, ",") {
			p.value = value
			if err := add(p, nil); err != nil {
				return err
			}
		}
	}
	for _, c := range components {
		if len(c["RECURRENCE-ID"]) == 0 {
			continue
		}
		v, err := fields(c)
		if err != nil {
			return err
		}
		if len(c["EXDATE"]) != 0 || len(c["RRULE"]) != 0 {
			return errors.New("单次例外不允许新的重复规则或排除")
		}
		if err := add(c.first("RECURRENCE-ID"), &v); err != nil {
			return err
		}
	}
	return nil
}
