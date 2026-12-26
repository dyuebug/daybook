package countdate

import "testing"

func TestMilestone(t *testing.T) {
	for _, tt := range []struct {
		anchor, day, mode string
		days              []int
		annual            bool
		want              string
	}{
		{"2026-01-01", "2025-12-31", "ordinal", []int{1}, true, ""},
		{"2026-01-01", "2026-01-01", "ordinal", []int{1}, true, "第 1 天"},
		{"2026-01-01", "2026-01-01", "elapsed", []int{1}, true, ""},
		{"2026-01-01", "2026-04-10", "ordinal", []int{100}, true, "第 100 天"},
		{"2026-01-01", "2026-04-11", "elapsed", []int{100}, true, "已满 100 天"},
		{"2026-01-01", "2026-04-11", "ordinal", []int{100}, true, ""},
		{"2026-01-01", "2027-01-01", "ordinal", []int{365, 366}, true, "第 366 天 · 第 1 周年"},
		{"2024-02-29", "2025-02-28", "elapsed", []int{365}, true, "已满 365 天 · 第 1 周年"},
		{"2024-02-29", "2028-02-28", "elapsed", nil, true, ""},
		{"2024-02-29", "2028-02-29", "elapsed", nil, true, "第 4 周年"},
		{"2024-02-29", "2028-02-29", "elapsed", nil, false, ""},
		{"1900-01-01", "9998-12-31", "elapsed", []int{2958098}, true, "已满 2958098 天"},
		{"2024-02-30", "2025-02-28", "elapsed", []int{365}, true, ""},
		{"2024-02-29", "2025-02-29", "elapsed", []int{366}, true, ""},
		{"2024-02-29", "2025-02-28", "unknown", nil, true, ""},
	} {
		if got := Milestone(tt.anchor, tt.day, tt.mode, tt.days, tt.annual); got != tt.want {
			t.Errorf("Milestone(%+v) = %q", tt, got)
		}
	}
}
