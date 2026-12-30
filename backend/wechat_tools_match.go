package backend

import (
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"daybook/backend/internal/agent"
	"daybook/backend/internal/countdate"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
)

type wechatCandidate struct {
	id, version   int64
	title, detail string
}

func wechatMatch(tx *sql.Tx, s *agent.PlanStep) error {
	p := &s.Args
	if p.Title == "" && p.ID == 0 {
		return agent.ErrInput
	}
	query := `SELECT r.id,r.title,r.date,0 FROM records r JOIN countdown_meta m ON r.id=m.record_id
   WHERE r.kind='count' AND m.archived=0 AND instr(r.title,?)>0 AND (?=0 OR r.id=?)`
	if s.Tool == "habit.check" {
		query = `SELECT r.id,r.title,m.category,m.version FROM records r JOIN habit_meta m ON r.id=m.record_id
   WHERE r.kind='habit' AND m.archived_at IS NULL AND m.deleted_at IS NULL AND instr(r.title,?)>0 AND (?=0 OR r.id=?)`
	}
	items, err := storage.Query(tx, query+" ORDER BY r.title=? DESC,r.id LIMIT 10", func(rows *sql.Rows, c *wechatCandidate) error {
		return rows.Scan(&c.id, &c.title, &c.detail, &c.version)
	}, p.Title, p.ID, p.ID, p.Title)
	if err != nil {
		return err
	}
	// 真实习惯匹配优先。别名仅选择已有目标，确认时仍按原件 ID 和版本复核。
	if len(items) == 0 && s.Tool == "habit.check" && p.ID == 0 {
		prefs, err := readPersonal(tx)
		if err != nil {
			return err
		}
		if item := prefs.Items["habit:"+p.Title]; item.Enabled {
			id, err := strconv.ParseInt(item.Value, 10, 64)
			if err != nil || id <= 0 {
				return agent.ErrInput
			}
			p.ID, p.Title = id, ""
			return wechatMatch(tx, s)
		}
	}
	if len(items) == 0 {
		return agent.ErrInput
	}
	if len(items) > 1 {
		choices := &agent.ChoicesError{}
		for _, c := range items {
			option := *s
			option.Args.ID, option.Args.Title = c.id, c.title
			option.Args.Version = c.version
			option.Preview = fmt.Sprintf("#%d「%s」 %s", c.id, c.title, c.detail)
			choices.Options = append(choices.Options, option)
		}
		return choices
	}
	c := items[0]
	p.ID, p.Title = c.id, c.title
	if s.Tool == "countdown.query" {
		s.Preview = fmt.Sprintf("查询倒数日 #%d「%s」 · %s", c.id, c.title, c.detail)
		return nil
	}
	if p.Minutes == 0 {
		return prepareAgentHabit(tx, s)
	}
	name, version, _, unit, err := tasks.AgentHabit(tx, p.ID, p.Date)
	if err != nil {
		return err
	}
	if unit != "分钟" && unit != "分" && unit != "min" {
		return agent.ErrInput
	}
	if p.Version != 0 && p.Version != version {
		return agent.ErrConflict
	}
	p.Version = version
	s.Preview = fmt.Sprintf("%s · 打卡 #%d「%s」· 增加 %d 分钟", p.Date, p.ID, name, p.Minutes)
	return nil
}

func wechatCountdown(tx *sql.Tx, p agent.Args) (string, error) {
	var anchor, repeat string
	var interval int64
	err := tx.QueryRow(`SELECT r.date,m.repeat_type,m.repeat_interval FROM records r JOIN countdown_meta m ON r.id=m.record_id
 WHERE r.id=? AND r.kind='count' AND m.archived=0`, p.ID).Scan(&anchor, &repeat, &interval)
	if err != nil {
		return "", err
	}
	start, err := time.Parse(time.DateOnly, anchor)
	if err != nil {
		return "", err
	}
	today, err := time.Parse(time.DateOnly, p.Date)
	if err != nil {
		return "", err
	}
	days := (start.Unix() - today.Unix()) / 86400
	if repeat != "none" && days < 0 {
		// 复用提醒的月末、闰年与农历算法，不按本地时区 24 小时推算。
		days = 0
		for days <= 3650 && !countdate.Due(anchor, p.Date, repeat, interval, days) {
			days++
		}
		if days > 3650 {
			return "", agent.ErrInput
		}
	}
	if days < 0 {
		return fmt.Sprintf("「%s」已过 %d 天（%s）", p.Title, -days, anchor), nil
	}
	return fmt.Sprintf("距离「%s」还有 %d 个自然日（%s）", p.Title, days, today.AddDate(0, 0, int(days)).Format(time.DateOnly)), nil
}
