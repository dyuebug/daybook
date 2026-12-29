package ical

import (
	"bufio"
	"bytes"
	"fmt"
	"slices"
	"strings"
	"time"

	"daybook/backend/internal/calendar"
)

func recurrence(r calendar.Rule, allDay bool) string {
	s := fmt.Sprintf("RRULE:FREQ=%s;INTERVAL=%d", strings.ToUpper(r.Frequency), r.Interval)
	if len(r.Weekdays) > 0 {
		var days []string
		for _, d := range r.Weekdays {
			days = append(days, dayNames[d])
		}
		s += ";BYDAY=" + strings.Join(days, ",")
	}
	if r.Count != 0 {
		s += fmt.Sprintf(";COUNT=%d", r.Count)
	}
	if r.Until != "" {
		s += ";UNTIL=" + strings.ReplaceAll(r.Until, "-", "")
		if !allDay {
			s += "T235959Z"
		}
	}
	return s
}

func occurrenceKey(t calendar.Timing, key string) string {
	d := strings.ReplaceAll(key, "-", "")
	if t.AllDay {
		return ";VALUE=DATE:" + d
	}
	return ":" + d + "T" + strings.ReplaceAll(t.StartTime, ":", "") + "00Z"
}

// Encode 只输出原生字段，整份文件完成后才允许发送，避免截断系列。
func Encode(location, description bool, source func(func(calendar.ExchangeGroup) error) error) ([]byte, error) {
	var b bytes.Buffer
	out := bufio.NewWriter(&b)
	line := func(s string) error {
		if !validText(s) || strings.ContainsAny(s, "\r\n") || len(s) > lineLimit {
			return malformed("导出字段包含无效字符或过长")
		}
		if err := writeLine(out, s); err != nil {
			return err
		}
		if b.Len()+out.Buffered() > FileLimit {
			return malformed("导出超过 1 MiB，请减少所选日历")
		}
		return nil
	}
	for _, s := range []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Daybook//Native Calendar//ZH"} {
		if err := line(s); err != nil {
			return nil, err
		}
	}
	now := time.Now().UTC().Format(stamp)
	n := 0
	err := source(func(g calendar.ExchangeGroup) error {
		f := g.Master
		if err := f.Timing.Validate(); err != nil {
			return malformed(err.Error())
		}
		repeat := f.Rule.Frequency != "none"
		if repeat && !f.AllDay && f.Timezone != "UTC" && f.Timezone != "Etc/UTC" {
			return malformed("暂不支持导出非 UTC 时区的定时重复系列，无法保证完整时区规则")
		}
		var keys []string
		for k := range g.Changes {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		component := func(v calendar.EventFields, key string) error {
			n++
			if n > 1000 {
				return malformed("最多导出 1000 个 VEVENT")
			}
			if err := v.Timing.Validate(); err != nil {
				return malformed(err.Error())
			}
			lines := []string{"BEGIN:VEVENT", "UID:" + escape.Replace(g.UID), "DTSTAMP:" + now, "SUMMARY:" + escape.Replace(v.Title)}
			if v.AllDay {
				lines = append(lines, "DTSTART"+occurrenceKey(v.Timing, v.StartDate), "DTEND"+occurrenceKey(v.Timing, v.EndDate))
			} else {
				if *v.StartAt%60 != 0 || *v.EndAt%60 != 0 {
					return malformed("历史时区偏移无法按整分钟导出")
				}
				lines = append(lines, "DTSTART:"+time.Unix(*v.StartAt, 0).UTC().Format(stamp), "DTEND:"+time.Unix(*v.EndAt, 0).UTC().Format(stamp))
			}
			if v.Busy {
				lines = append(lines, "TRANSP:OPAQUE")
			} else {
				lines = append(lines, "TRANSP:TRANSPARENT")
			}
			if description && v.Description != "" {
				lines = append(lines, "DESCRIPTION:"+escape.Replace(v.Description))
			}
			if location && v.Location != "" {
				lines = append(lines, "LOCATION:"+escape.Replace(v.Location))
			}
			if key != "" {
				lines = append(lines, "RECURRENCE-ID"+occurrenceKey(f.Timing, key))
			} else if repeat {
				lines = append(lines, recurrence(f.Rule, f.AllDay))
				for _, k := range keys {
					if g.Changes[k] == nil {
						lines = append(lines, "EXDATE"+occurrenceKey(f.Timing, k))
					}
				}
			}
			for _, s := range lines {
				if err := line(s); err != nil {
					return err
				}
			}
			return line("END:VEVENT")
		}
		if err := component(f, ""); err != nil {
			return err
		}
		for _, k := range keys {
			if v := g.Changes[k]; v != nil {
				if err := component(*v, k); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err = line("END:VCALENDAR"); err != nil {
		return nil, err
	}
	if err = out.Flush(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
