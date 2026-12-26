package countdate

import (
	"os"
	"regexp"
	"strconv"
	"testing"
)

func TestDue(t *testing.T) {
	for _, tt := range []struct {
		anchor, day, repeat string
		interval, advance   int64
		want                bool
	}{
		{"2024-01-01", "2023-12-31", "none", 1, 1, true},
		{"2024-01-01", "2024-01-01", "none", 1, 1, false},
		{"2024-01-31", "2023-12-31", "monthly", 1, 0, false},
		{"2024-01-31", "2024-02-29", "monthly", 1, 0, true},
		{"2024-01-31", "2025-02-28", "monthly", 1, 0, true},
		{"2024-01-31", "2025-03-28", "monthly", 1, 0, false},
		{"2024-01-31", "2025-03-31", "monthly", 1, 0, true},
		{"1996-02-29", "2025-02-25", "yearly", 1, 3, true},
		{"1996-02-29", "2028-02-28", "yearly", 1, 0, false},
		{"1996-02-29", "2028-02-29", "yearly", 1, 0, true},
		{"2024-01-01", "2026-12-27", "weekly", 1, 8, true},
		{"1900-01-01", "9998-12-31", "interval", 1, 0, true},
		{"2024-01-01", "2024-01-31", "interval", 5, 0, true},
		{"2024-01-01", "2024-01-31", "interval", 0, 0, false},
		{"2024-01-01", "2024-01-31", "interval", 7, 0, false},
		{"2024-02-10", "2025-01-29", "lunar", 1, 0, true},
		{"2024-02-10", "2026-02-10", "lunar", 1, 7, true},
		{"2024-02-09", "2025-01-28", "lunar", 1, 0, true},
		{"2025-06-25", "2025-07-25", "lunar", 1, 0, false},
		{"2025-07-25", "2025-07-25", "lunar", 1, 0, true},
		{"2025-07-25", "2026-07-14", "lunar", 1, 0, true},
		{"2025-07-25", "2036-07-14", "lunar", 1, 0, false},
		{"2023-12-13", "2023-12-13", "lunar", 1, 0, false},
		{"2024-02-30", "2024-02-29", "monthly", 1, 0, false},
		{"2024-01-01", "2024-01-01", "none", 1, -1, false},
	} {
		if got := Due(tt.anchor, tt.day, tt.repeat, tt.interval, tt.advance); got != tt.want {
			t.Errorf("Due(%+v) = %t", tt, got)
		}
	}
}

func TestCalendarParity(t *testing.T) {
	src, err := os.ReadFile("../../../frontend/pages/calendar/calendar-data.js")
	if err != nil {
		t.Fatal(err)
	}
	rows := regexp.MustCompile(`\['([0-9-]+)', (-?[0-9]+)\]`).FindAllStringSubmatch(string(src), -1)
	if len(rows) != len(starts) {
		t.Fatalf("日历月初表长度已变更，前端 %d，后端 %d", len(rows), len(starts))
	}
	for i, row := range rows {
		if starts[i].day != row[1] || strconv.Itoa(starts[i].month) != row[2] {
			t.Fatalf("第 %d 个农历月不匹配前端 %v", i, row)
		}
	}
}
