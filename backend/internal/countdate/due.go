// Package countdate 按无时区的公历日期匹配倒数日提醒。
package countdate

import "time"

// Due 检查提醒日期加上提前天数后是否正好是某次事件，允许提前量超过重复周期。
// 服务器时区只决定调用者传入的 day，纯日期运算不经过本地午夜。
func Due(anchor, day, repeat string, interval, advance int64) bool {
	start, err := time.Parse(time.DateOnly, anchor)
	if err != nil || advance < 0 || advance > 3650 {
		return false
	}
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return false
	}
	target := d.AddDate(0, 0, int(advance))
	if target.Before(start) || target.Year() > 9998 {
		return false
	}
	switch repeat {
	case "none":
		return start.Equal(target)
	case "yearly", "monthly":
		if repeat == "yearly" && target.Month() != start.Month() {
			return false
		}
		last := time.Date(target.Year(), target.Month()+1, 0, 0, 0, 0, 0, time.UTC)
		return target.Day() == min(start.Day(), last.Day())
	case "weekly", "interval":
		if repeat == "weekly" {
			interval = 7
		}
		// UTC 公历日序，避免 time.Duration 在跨数百年时溢出。
		return interval > 0 && (target.Unix()/86400-start.Unix()/86400)%interval == 0
	case "lunar":
		return lunarMatch(anchor, target.Format(time.DateOnly))
	}
	return false
}
