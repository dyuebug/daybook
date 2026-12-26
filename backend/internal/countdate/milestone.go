package countdate

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Milestone 只匹配给定自然日，天数和整周年重合时合并为一条提示。
func Milestone(anchor, day, mode string, days []int, annual bool) string {
	start, err := time.Parse(time.DateOnly, anchor)
	if err != nil || start.Year() < 1900 || (mode != "elapsed" && mode != "ordinal") {
		return ""
	}
	target, err := time.Parse(time.DateOnly, day)
	if err != nil || target.Before(start) || target.Year() > 9998 {
		return ""
	}
	// 两个日期都按 UTC 零点解析，用日序相减以支持跨越数百年的日期。
	n := int(target.Unix()/86400 - start.Unix()/86400)
	format := "已满 %d 天"
	if mode == "ordinal" {
		n++
		format = "第 %d 天"
	}
	var labels []string
	if n > 0 && slices.Contains(days, n) {
		labels = append(labels, fmt.Sprintf(format, n))
	}
	if years := target.Year() - start.Year(); annual && years > 0 && Due(anchor, day, "yearly", 1, 0) {
		labels = append(labels, fmt.Sprintf("第 %d 周年", years))
	}
	return strings.Join(labels, " · ")
}
