package tasks

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// 复盘仅输出聚合事实，不序列化统计页面的明细、名称或备注。
type reviewText struct {
	local    string
	external string
}

func aiReview(tx *sql.Tx, now time.Time, period string) (reviewText, error) {
	switch period {
	case "today", "yesterday", "week", "month":
	default:
		return reviewText{}, ErrInvalid
	}
	loc, err := Location(tx)
	if err != nil {
		return reviewText{}, err
	}
	w, err := insightPeriod(now.In(loc), period, "", "")
	if err != nil {
		return reviewText{}, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "统计区间 %s 至 %s（个人时区）\n", habitISO(w.Start), habitISO(w.End.Add(-time.Second)))
	if err = aiReviewTasks(tx, w, &b); err != nil {
		return reviewText{}, err
	}
	var sessions, seconds int64
	err = tx.QueryRow(insightFocusSpans+`SELECT count(DISTINCT sid), coalesce(sum(b-a),0) FROM parts`,
		w.Start.Unix(), min(w.Now.Unix(), w.End.Unix())).Scan(&sessions, &seconds)
	if err != nil {
		return reviewText{}, err
	}
	if sessions == 0 {
		b.WriteString("本期无有效专注记录，数据不足。\n")
	} else {
		fmt.Fprintf(&b, "本期有效专注 %d 次，共 %d 分 %d 秒。\n", sessions, seconds/60, seconds%60)
	}
	external := b.String()
	habits, err := habitInsights(tx, w, false)
	if err != nil {
		return reviewText{}, err
	}
	switch {
	case period == "today" && habits.TodayPlanned == 0:
		b.WriteString("今日没有可统计的习惯目标，数据不足。")
	case period == "today":
		fmt.Fprintf(&b, "今日活跃习惯目标达成 %d/%d，周目标按本周累计进度计算。", habits.TodayDone, habits.TodayPlanned)
	case habits.Planned == 0:
		b.WriteString("本期没有可统计的习惯目标，数据不足。")
	default:
		fmt.Fprintf(&b, "本期习惯目标达成 %d/%d，周目标按首个计划日归属。", habits.Done, habits.Planned)
	}
	return reviewText{local: b.String(), external: external}, nil
}

func aiReviewTasks(tx *sql.Tx, w insightWindow, b *strings.Builder) error {
	start, end := taskEventRange(w)
	threshold := habitISO(habitDate(habitISO(w.Today)).AddDate(0, 0, -30))
	var totals taskTotals
	var created, highDone, highOpen, longOverdue int
	err := tx.QueryRow(`SELECT
 count(*) FILTER(WHERE created_at>=?1 AND created_at<?2),
 count(*) FILTER(WHERE coalesce(created_at,0) NOT BETWEEN 1 AND ?3),
 count(*) FILTER(WHERE status='done' AND completed_at>=?1 AND completed_at<?2),
 count(*) FILTER(WHERE status='done' AND coalesce(completed_at,0) NOT BETWEEN 1 AND ?3),
 count(*) FILTER(WHERE priority=3 AND status='done' AND completed_at>=?1 AND completed_at<?2),
 count(*) FILTER(WHERE `+insightPending+`),
 count(*) FILTER(WHERE priority=3 AND `+insightPending+`)
 FROM task_meta m WHERE `+insightTaskBase, start, end, w.Now.Unix()).
		Scan(&created, &totals.UnknownCreated, &totals.Completed, &totals.UnknownCompleted, &highDone, &totals.Pending, &highOpen)
	if err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT due_date,due_time,count(*) FROM task_meta m WHERE `+insightTaskBase+` AND `+insightDue+` GROUP BY due_date,due_time`, habitISO(w.Today))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var day, clock string
		var n int
		if err = rows.Scan(&day, &clock, &n); err != nil {
			return err
		}
		if late, ok := taskDeadline(day, clock, w.Now); ok && late {
			totals.Overdue += n
			if day <= threshold {
				longOverdue += n
			}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	fmt.Fprintf(b, "本期新增 %d 项，完成 %d 项，其中高优先级完成 %d 项。\n", created, totals.Completed, highDone)
	if totals.UnknownCreated > 0 {
		b.WriteString("历史中有创建时间不明的任务，未计入本期新增数。\n")
	}
	if totals.UnknownCompleted > 0 {
		b.WriteString("历史中有完成时间不明的任务，未计入本期完成数。\n")
	}
	if created == 0 && totals.Completed == 0 {
		b.WriteString("本期任务活动数据不足。\n")
	}
	fmt.Fprintf(b, "当前未完成 %d 项，其中高优先级 %d 项。当前逾期 %d 项，其中截止日期距今至少 30 天的有 %d 项。\n",
		totals.Pending, highOpen, totals.Overdue, longOverdue)
	return nil
}
