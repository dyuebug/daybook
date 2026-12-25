package finance

import (
	"strings"
	"testing"
)

func TestSavedGoalsInsight(t *testing.T) {
	goal := SavingGoal{
		Name: "旅行", Start: "2026-02-01", Due: "2026-02-28", Status: "active",
		Target: "300.00", Saved: "100.00", Remaining: "200.00", Percent: 33.33,
		Days: 23, Daily: "8.34", Monthly: "200.00", EstimatedDate: "2026-02-13",
	}
	out := Insight{To: "2026-02-05"}
	savedGoalsProgress([]SavingGoal{goal}, &out)
	verify(t, out.Rows[0].Cells[5], "33.33%")
	verify(t, out.Metrics[2].Value, "8.34")
	verify(t, out.Metrics[3].Value, "200.00")
	if !strings.Contains(out.Summary, "估算") || !strings.Contains(out.Summary, goal.EstimatedDate) || !strings.Contains(out.Basis, "日均净存入") {
		t.Fatalf("预计日期缺少估算标记和依据 %+v", out)
	}
	for status, label := range map[string]string{"paused": "已暂停", "archived": "已归档"} {
		goal.Status = status
		out = Insight{To: "2026-02-05"}
		savedGoalsProgress([]SavingGoal{goal}, &out)
		verify(t, out.Rows[0].Cells[1], label)
		verify(t, len(out.Metrics), 2)
		if strings.Contains(out.Summary, goal.EstimatedDate) {
			t.Fatal("暂停或归档目标不应预测完成时间")
		}
	}
}
