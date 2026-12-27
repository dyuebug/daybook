package tasks

import (
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// 保存的筛选条件和即时搜索使用同一白名单；分页、排序及生命周期不写入筛选器。
func parseCriteria(values map[string]string) (Filter, error) {
	var f Filter
	for key, v := range values {
		switch key {
		case "q":
			if len(v) > 1024 || !utf8.ValidString(v) {
				return f, ErrInvalid
			}
			f.Search = strings.TrimSpace(v)
		case "status":
			if v != "" && !validStatus(v) {
				return f, ErrInvalid
			}
			f.Status = v
		case "listId", "tagId":
			if v == "" {
				continue
			}
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n <= 0 || strconv.FormatInt(n, 10) != v {
				return f, ErrInvalid
			}
			if key == "listId" {
				f.ListID = n
			} else {
				f.TagID = n
			}
		case "priority":
			if v == "" {
				continue
			}
			if len(v) != 1 || v < "0" || v > "3" {
				return f, ErrInvalid
			}
			n := int(v[0] - '0')
			f.Priority = &n
		case "includeDone", "dated", "children", "overdue":
			if v == "" {
				continue
			}
			if v != "0" && v != "1" {
				return f, ErrInvalid
			}
			b := v == "1"
			switch key {
			case "includeDone":
				f.ExcludeDone = !b
			case "dated":
				f.Dated = &b
			case "children":
				f.Children = &b
			case "overdue":
				f.Overdue = &b
			}
		case "dueFrom", "dueTo", "startFrom", "startTo":
			if v != "" && !ValidDate(v) {
				return f, ErrInvalid
			}
		default:
			return f, ErrInvalid
		}
	}
	if f.Status == Done && f.ExcludeDone {
		return f, ErrInvalid
	}
	// 界面包含结束日。转成左闭右开区间时只做公历运算，不经过本地午夜。
	f.StartFrom, f.StartUntil = values["startFrom"], dayAfter(values["startTo"])
	f.DueFrom, f.DueUntil = values["dueFrom"], dayAfter(values["dueTo"])
	if f.StartUntil != "" && f.StartFrom >= f.StartUntil || f.DueUntil != "" && f.DueFrom >= f.DueUntil {
		return f, ErrInvalid
	}
	return f, nil
}

func dayAfter(value string) string {
	if value == "" {
		return ""
	}
	day, _ := time.Parse(time.DateOnly, value) // 调用前已通过 ValidDate 检查。
	return day.AddDate(0, 0, 1).Format(time.DateOnly)
}

func parseQuery(raw string) (Filter, bool, error) {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return Filter{}, false, ErrInvalid
	}
	criteria := make(map[string]string)
	for k, values := range q {
		if len(values) != 1 {
			return Filter{}, false, ErrInvalid
		}
		switch k {
		case "limit", "offset", "scope", "sort", "direction", "compact", "sync":
			if values[0] == "" {
				return Filter{}, false, ErrInvalid
			}
		default:
			criteria[k] = values[0]
		}
	}
	f, err := parseCriteria(criteria)
	if err != nil {
		return f, false, err
	}
	f.syncToken = q.Get("sync")
	if f.syncToken != "" && (len(f.syncToken) > 100 || len(criteria) != 0 || q.Has("sort") || q.Has("direction")) {
		return f, false, ErrInvalid
	}
	f.Scope, f.Sort = q.Get("scope"), q.Get("sort")
	if f.syncToken != "" && f.Scope != "active" && f.Scope != "archived" && f.Scope != "trash" {
		return f, false, ErrInvalid
	}
	if d := q.Get("direction"); d != "" && d != "asc" && d != "desc" {
		return f, false, ErrInvalid
	}
	if c := q.Get("compact"); c != "" && c != "0" && c != "1" {
		return f, false, ErrInvalid
	}
	f.Desc = q.Get("direction") == "desc"
	f.Limit = 50
	if q.Has("limit") {
		f.Limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || f.Limit < 1 || f.Limit > 200 {
			return f, false, ErrInvalid
		}
	}
	if q.Has("offset") {
		f.Offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil {
			return f, false, ErrInvalid
		}
	}
	return f, q.Get("compact") == "1", nil
}
