package records_test

import (
	"strings"
	"testing"

	"daybook/backend/internal/records"
	"daybook/backend/internal/testutil"
)

func TestHabitWeeklyHomeAndArchive(t *testing.T) {
	db := testutil.Open(t)
	h := testutil.Save(t, db, records.Record{Kind: "habit", Date: "2024-02-26", Title: "运动"})
	if _, err := db.Exec("UPDATE habit_goals SET kind='weekly',target=2000 WHERE record_id=?", h.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO habit_entries(record_id,date,amount) VALUES(?,'2024-02-27',2000)", h.ID); err != nil {
		t.Fatal(err)
	}
	// 周二达标后回看周一，仍按这周的实际进度显示。
	for day, want := range map[string]bool{"2024-02-26": true, "2024-03-03": true, "2024-03-04": false} {
		list, err := records.List(db, records.Filter{Day: day})
		if err != nil || len(list) != 1 || !list[0].HabitManaged || list[0].Done != want {
			t.Fatalf("weekly %s: %+v %v", day, list, err)
		}
	}
	if _, err := db.Exec("UPDATE habit_meta SET archived_at=1 WHERE record_id=?", h.ID); err != nil {
		t.Fatal(err)
	}
	list, err := records.List(db, records.Filter{Day: "2024-03-03"})
	if err != nil || len(list) != 0 {
		t.Fatalf("archived habit: %+v %v", list, err)
	}
	metrics, err := records.Metrics(db, "2024-02-27", "2024-02-27")
	if err != nil || len(metrics) != 1 || metrics[0].N != 1 {
		t.Fatalf("lost history: %+v %v", metrics, err)
	}
}

func TestHabitAndMetrics(t *testing.T) {
	db := testutil.Open(t)
	const first = "2024-02-29"
	const second = "2024-03-01"
	h := testutil.Save(t, db, records.Record{Kind: "habit", Date: first, Title: "阅读"})
	if records.Mark(db, h.ID, "2024-02-28", true) == nil || records.Mark(db, h.ID, "9998-01-01", true) == nil {
		t.Fatal("accepted out-of-range check-in")
	}
	for _, day := range []string{first, first, second} {
		if err := records.Mark(db, h.ID, day, true); err != nil {
			t.Fatal(err)
		}
	}
	h.Date = second
	if err := records.Save(db, &h); err == nil {
		t.Fatal("start date moved past check-in")
	}
	if err := records.Mark(db, h.ID, second, false); err != nil {
		t.Fatal(err)
	}
	for day, want := range map[string]bool{first: true, second: false} {
		got, err := records.List(db, records.Filter{Day: day})
		if err != nil || len(got) != 1 || got[0].Done != want {
			t.Fatalf("habit %s: %+v %v", day, got, err)
		}
	}
	for _, r := range []records.Record{
		{Kind: "habit", Date: second, Title: "散步"},
		{Kind: "med", Date: second, Title: "用药", Done: true},
		{Kind: "water", Date: second, Title: "喝水", Amount: 250},
		{Kind: "water", Date: second, Title: "喝水", Amount: 300},
		{Kind: "sport", Date: second, Title: "骑行", Amount: 30, Distance: 12.5, Kcal: 200},
		{Kind: "sport", Date: second, Title: "跑步", Amount: 20, Distance: 3, Kcal: 160},
		{Kind: "note", Date: "2024-03-02", Title: "范围外"},
	} {
		testutil.Save(t, db, r)
	}
	got, err := records.Metrics(db, first, second)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]records.Metric{
		first + "habit":  {Date: first, Kind: "habit", N: 1, Done: 1},
		second + "habit": {Date: second, Kind: "habit", N: 2},
		second + "med":   {Date: second, Kind: "med", N: 1, Done: 1},
		second + "water": {Date: second, Kind: "water", N: 2, Amount: 550},
		second + "sport": {Date: second, Kind: "sport", N: 2, Amount: 50, Distance: 15.5, Kcal: 360},
	}
	for _, m := range got {
		key := m.Date + m.Kind
		if m != want[key] {
			t.Errorf("got %+v, want %+v", m, want[key])
		}
		delete(want, key)
	}
	if len(want) > 0 {
		t.Errorf("missing metrics %v", want)
	}
}

func TestValidation(t *testing.T) {
	db := testutil.Open(t)
	for _, r := range []records.Record{
		{Kind: "task", Date: "2023-02-29", Title: "日期"},
		{Kind: "task", Date: "2024-03-01", Time: "24:00", Title: "时间"},
		{Kind: "task", Date: "2024-03-01", Remind: true, Title: "无时间"},
		{Kind: "water", Date: "2024-03-01", Title: "喝水"},
		{Kind: "sport", Date: "2024-03-01", Title: "跑步", Amount: 10, Distance: -1},
		{Kind: "weight", Date: "2024-03-01", Title: "体重", Amount: -1},
		{Kind: "note", Date: "2024-03-01", Title: strings.Repeat("记", 121)},
		{Kind: "count", Date: "2024-03-01", Title: "\t "},
		{Kind: "task", Date: "2024-03-01", Title: "前\n后"},
		{Kind: "other", Date: "2024-03-01", Title: "未知类别"},
	} {
		if err := records.Save(db, &r); err == nil {
			t.Errorf("accepted invalid record %+v", r)
		}
	}
}

func TestListPageBoundary(t *testing.T) {
	db := testutil.Open(t)
	const day = "2026-01-01"
	for range 52 {
		testutil.Save(t, db, records.Record{Kind: "note", Date: day, Title: "读书"})
	}
	for _, tc := range []struct {
		kind                 string
		offset, count, first int
	}{
		{"", 0, 52, 1}, {"note", 0, 51, 52}, {"all", 50, 2, 2}, {"note", 100, 0, 0},
	} {
		items, err := records.List(db, records.Filter{Day: day, Kind: tc.kind, Offset: tc.offset, Search: "读书"})
		if err != nil || items == nil || len(items) != tc.count || (len(items) > 0 && items[0].ID != int64(tc.first)) {
			t.Fatalf("filter=%+v, count=%d, err=%v", tc, len(items), err)
		}
	}
}

func TestPublicTitle(t *testing.T) {
	for _, kind := range []string{"med", "note", "water", "weight", "sport", "unknown"} {
		if strings.Contains(records.PublicTitle(kind, "私密内容", "记录"), "私密内容") {
			t.Errorf("%s 标题泄露", kind)
		}
	}
	if got := records.PublicTitle("task", "阅读", "记录"); got != "待办 · 阅读" {
		t.Fatal(got)
	}
}
