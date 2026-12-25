package finance

import (
	"fmt"
	"strconv"
)

func savedGoalsProgress(goals []SavingGoal, out *Insight) {
	out.Signal = "goals"
	out.Title = "已保存的储蓄目标"
	out.Basis = "按各目标实际分配的资金计算，含初始金额、存入和转入，扣除取出。各目标分别计算缺口，超额部分不会自动分给其他目标。"
	out.Columns = []string{"目标", "状态", "已存", "目标金额", "还差", "进度", "截止日期"}
	out.MoneyColumns = []int{2, 3, 4}
	var saved, gap int64
	var done int
	for _, g := range goals {
		status := "进行中"
		if g.Completed {
			done++
			status = "已完成"
		} else if g.Start > out.To {
			status = "未开始"
		} else if g.Due < out.To {
			status = "已逾期"
		}
		switch g.Status {
		case "paused":
			status = "已暂停"
		case "archived":
			status = "已归档"
		}
		if g.Status != "active" && g.Completed {
			status += " · 已完成"
		}
		saved += cents(g.Saved)
		gap += cents(g.Remaining)
		percent := strconv.FormatFloat(g.Percent, 'f', -1, 64) + "%"
		out.Rows = append(out.Rows, InsightRow{Cells: []string{g.Name, status, g.Saved, g.Target, g.Remaining, percent, g.Due}})
	}
	out.Summary = fmt.Sprintf("共 %d 个目标，已完成 %d 个。统计包含暂停和归档目标。", len(goals), done)
	out.Metrics = []InsightValue{{"实际已存", Money(saved), true, nil}, {"距目标还差", Money(gap), true, nil}}
	if len(goals) != 1 {
		return
	}
	g := goals[0]
	out.Summary = g.Name + " · " + out.Rows[0].Cells[1]
	if g.Completed || g.Status != "active" {
		return
	}
	if g.Due >= out.To {
		out.Summary += fmt.Sprintf("，距截止日还有 %d 天", g.Days)
	}
	if g.Daily != "" && g.Monthly != "" {
		out.Metrics = append(out.Metrics, InsightValue{"平均每天需存", g.Daily, true, nil}, InsightValue{"平均每月需存", g.Monthly, true, nil})
	}
	if g.EstimatedDate != "" {
		out.Summary += "。按历史净存入速度估算，预计 " + g.EstimatedDate + " 完成。"
		out.Basis += "预计日期按开始至今的日均净存入估算，初始金额不计入速度。"
	} else {
		out.Notice = "尚无法根据历史净存入速度估算完成日期。"
	}
}
