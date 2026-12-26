// Package ical 将日程导出为 RFC 5545 格式的只读日历。
package ical

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

type Event struct {
	ID, Title, Date, Time string
	Updated               time.Time
	Daily                 bool
	instant               time.Time // 已按个人时区解析的具体任务时刻
}

const stamp = "20060102T150405Z"

// Write 将 Date 和 Time 按 loc 解析。定时重复事件以 UTC 时刻为准。
// 写入出错时输出可能不完整，调用方需要原子响应时应先写入缓冲区。
func Write(w io.Writer, events []Event, loc *time.Location) error {
	return Stream(w, loc, func(emit func(Event) error) error {
		for _, event := range events {
			if err := emit(event); err != nil {
				return err
			}
		}
		return nil
	})
}

// Stream 将事件依次写入同一个日历，数据源出错时不发送结束标志。
func Stream(w io.Writer, loc *time.Location, source func(func(Event) error) error) error {
	if loc == nil {
		loc = time.Local
	}
	out := bufio.NewWriter(w)
	for _, line := range []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Daybook//Calendar//ZH"} {
		if err := writeLine(out, line); err != nil {
			return err
		}
	}
	if err := source(func(e Event) error { return e.write(out, loc) }); err != nil {
		return err
	}
	if err := writeLine(out, "END:VCALENDAR"); err != nil {
		return err
	}
	return out.Flush()
}

func (e Event) write(out *bufio.Writer, loc *time.Location) error {
	if strings.TrimSpace(e.ID) == "" || !validText(e.ID) || !validText(e.Title) {
		return fmt.Errorf("invalid ID or title")
	}
	start, err := e.start(loc)
	if err != nil {
		return err
	}
	updated := e.Updated
	if updated.IsZero() {
		updated = time.Unix(0, 0)
	}
	lines := []string{
		"BEGIN:VEVENT",
		"UID:" + escape.Replace(e.ID) + "@daybook.local",
		"DTSTAMP:" + updated.UTC().Format(stamp),
		start,
		"SUMMARY:" + escape.Replace(e.Title),
	}
	if e.Daily {
		lines = append(lines, "RRULE:FREQ=DAILY")
	}
	for _, line := range lines {
		if err := writeLine(out, line); err != nil {
			return err
		}
	}
	return writeLine(out, "END:VEVENT")
}

func (e Event) start(loc *time.Location) (string, error) {
	if !e.instant.IsZero() {
		return "DTSTART:" + e.instant.UTC().Format(stamp), nil
	}
	if e.Time == "" {
		date, err := time.Parse(time.DateOnly, e.Date)
		if err != nil {
			return "", err
		}
		return "DTSTART;VALUE=DATE:" + date.Format("20060102"), nil
	}
	const layout = "2006-01-02 15:04"
	value := e.Date + " " + e.Time
	t, err := time.ParseInLocation(layout, value, loc)
	if err != nil || t.Format(layout) != value {
		return "", fmt.Errorf("invalid local date or time")
	}
	return "DTSTART:" + t.UTC().Format(stamp), nil
}

func validText(s string) bool {
	for _, r := range s {
		if r == 127 || r < 32 && r != '\t' && r != '\r' && r != '\n' {
			return false
		}
	}
	return utf8.ValidString(s)
}

var escape = strings.NewReplacer(
	"\\", "\\\\", "\r\n", "\\n", "\r", "\\n", "\n", "\\n", ",", "\\,", ";", "\\;",
)

// RFC 5545 §3.1 的 75 字节限制包含续行空格，折行不能拆开 UTF-8 字符。
func writeLine(out *bufio.Writer, s string) error {
	for limit := 75; len(s) > limit; limit = 74 {
		at := limit
		for !utf8.RuneStart(s[at]) {
			at--
		}
		if _, err := out.WriteString(s[:at] + "\r\n "); err != nil {
			return err
		}
		s = s[at:]
	}
	_, err := out.WriteString(s + "\r\n")
	return err
}
