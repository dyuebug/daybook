package tasks

import (
	"strings"
	"testing"

	"daybook/backend/internal/storage"
)

func TestHabitHealthWeeklyExistsLimit(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	const date = "2024-03-04"
	now := habitDate(date)
	d := habitDef{Name: "称重", StartDate: date, Goal: habitGoal{Kind: "weekly", Target: 7}}
	h := newHabit(t, db, now, d)
	link := habitRequest{Action: "link", ID: h.ID, Version: h.Version, RequestID: "link-weight", ValidFrom: date, Metric: "weight", Mode: "exists"}
	h = habitCall(t, db, now, link, nil).Items[0]
	d.Goal.Target = 8
	change := habitRequest{Action: "update", ID: h.ID, Version: h.Version, RequestID: "raise", Habit: &d}
	habitCall(t, db, now, change, ErrInvalid)
	if got := habitGet(t, db, now, h.ID).Items[0]; got.Version != h.Version || got.Goal.Target != 7 {
		t.Fatal(got)
	}
	// 拒绝后同一个请求号可以改正并重试。
	d.Goal.Target = 6
	habitCall(t, db, now, change, nil)
}

func TestHabitHealthLegacyWeeklyExists(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	const date = "2024-03-04"
	now := habitDate(date)
	d := habitDef{Name: "称重", StartDate: date, Goal: habitGoal{Kind: "weekly", Target: 8}}
	h := newHabit(t, db, now, d)
	link := habitRequest{Action: "link", ID: h.ID, Version: h.Version, RequestID: "link-weight", ValidFrom: date, Metric: "weight", Mode: "exists"}
	habitCall(t, db, now, link, ErrInvalid)
	// 模拟旧版本已接受的关联。改名、解除仍须可用，不能改写过去的目标。
	_, err := db.Exec("INSERT INTO habit_health_links(record_id,valid_from,metric,mode) VALUES(?,?,'weight','exists')", h.ID, date)
	alertCheck(t, err)
	d.Name = "测体重"
	h = habitCall(t, db, now, habitRequest{Action: "update", ID: h.ID, Version: h.Version, RequestID: "rename", Habit: &d}, nil).Items[0]
	h = habitCall(t, db, now, habitRequest{Action: "unlink", ID: h.ID, Version: h.Version, RequestID: "unlink"}, nil).Items[0]
	h = habitHit(t, db, now.AddDate(0, 0, 7), h, "2024-03-11", 8)
	if !h.Day.Done || h.Day.Amount != 8 || h.goalAt(date).Target != 8 {
		t.Fatal(h.Day)
	}
	now = now.AddDate(0, 0, 7)
	d.Goal.Target = 7
	h = habitCall(t, db, now, habitRequest{Action: "update", ID: h.ID, Version: h.Version, RequestID: "lower", Habit: &d}, nil).Items[0]
	link.Version, link.ValidFrom = h.Version, "2024-03-18"
	h = habitCall(t, db, now, link, nil).Items[0]
	// 取消排定的下调会让新关联重新落入每周八次，须连同目标删除一起回滚。
	d.Goal.Target = 8
	habitCall(t, db, now, habitRequest{Action: "update", ID: h.ID, Version: h.Version, RequestID: "cancel-lower", Habit: &d}, ErrInvalid)
	got := habitGet(t, db, now, h.ID).Items[0]
	if got.Version != h.Version || got.goalAt(date).Target != 8 || got.goalAt(link.ValidFrom).Target != 7 {
		t.Fatal(got.goals)
	}
}

func TestHabitHealthWeeklyPendingGoal(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	const date = "2024-03-04"
	now := habitDate(date)
	d := habitDef{Name: "称重", StartDate: date, Goal: habitGoal{Kind: "weekly", Target: 7}}
	h := newHabit(t, db, now, d)
	d.Goal.Target = 8
	h = habitCall(t, db, now, habitRequest{Action: "update", ID: h.ID, Version: h.Version, RequestID: "next-week", Habit: &d}, nil).Items[0]
	// 本周可达，但下周已排定的目标不可达，不能建立跨两周的开放关联。
	habitCall(t, db, now, habitRequest{Action: "link", ID: h.ID, Version: h.Version, RequestID: "link-now", ValidFrom: date, Metric: "weight", Mode: "exists"}, ErrInvalid)
	h = habitHit(t, db, now, h, date, 7)
	if !h.Day.Done || h.goalAt("2024-03-11").Target != 8 {
		t.Fatal(h.Day)
	}
}

func TestHabitHealthRefreshPlan(t *testing.T) {
	for _, action := range []string{"resume", "restore", "update"} {
		t.Run(action, func(t *testing.T) {
			db := openAlertDB(t, ":memory:")
			date := "2024-02-29"
			now := habitDate(date)
			d := habitDef{Name: "散步", StartDate: "2024-02-28", Goal: habitGoal{Kind: "daily", RecordType: "quantity", Target: 100, Unit: "步"}}
			if action == "update" {
				d.Goal.Kind = "weekdays"
				d.Goal.Weekdays = []int{5}
			}
			h := newHabit(t, db, now, d)
			do := func(op string) {
				r := habitRequest{ID: h.ID, Version: h.Version, RequestID: "test-" + op, Action: op}
				switch op {
				case "link":
					r.Mode, r.Metric, r.ValidFrom = "sum", "steps", date
				case "update":
					d.Goal.Weekdays = []int{4, 5}
					r.Habit = &d
				}
				h = habitCall(t, db, now, r, nil).Items[0]
			}
			do("link")
			switch action {
			case "resume":
				do("pause")
			case "restore":
				do("archive")
			}
			tx, err := db.Begin()
			alertCheck(t, err)
			defer tx.Rollback()
			_, err = tx.Exec(`INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
 VALUES('health','步数',?,'','','',100,0,0,0,0,0)`, date)
			alertCheck(t, err)
			_, err = tx.Exec("INSERT INTO health_details(record_id,metric) VALUES(last_insert_rowid(),'steps')")
			alertCheck(t, err)
			_, err = RefreshHealthHabits(tx, "steps", date, now)
			alertCheck(t, err)
			alertCheck(t, tx.Commit())
			h = habitGet(t, db, now, h.ID).Items[0]
			if h.Day.Recorded || h.Day.Planned {
				t.Fatal(h.Day)
			}
			prev := h.Version
			do(action)
			if h.Day.Amount != 100 || !h.Day.Done || !h.Day.Recorded || h.Version != prev+1 {
				t.Fatal(h.Day, h.Version, prev)
			}
		})
	}
}

func TestHabitHealthUnlinkProtectsLaterManualDate(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	now := habitDate("2024-02-29")
	h := newHabit(t, db, now, habitDef{Name: "饮水", StartDate: "2024-02-28", Goal: habitGoal{Kind: "daily", Target: 100, Unit: "mL"}})
	h = habitHit(t, db, now, h, habitISO(now), 100)
	h = habitCall(t, db, now, habitRequest{Action: "link", ID: h.ID, Version: h.Version, RequestID: "future", Metric: "water", Mode: "sum"}, nil).Items[0]
	earlier := habitDate("2024-02-28")
	habitCall(t, db, earlier, habitRequest{Action: "unlink", ID: h.ID, Version: h.Version, RequestID: "unsafe"}, ErrInvalid)
	kept := habitGet(t, db, now, h.ID).Items[0]
	if kept.Day.Amount != 100 || !kept.Day.Done || kept.Version != h.Version {
		t.Fatal(kept)
	}
}

func TestHabitHealthZeroQueryPlan(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	for _, opt := range []habitRead{{entryDate: "2024-02-29"}, {compactDate: "2024-02-29", detailID: 1}, {periods: []habitEntryRange{{"2024-02-26", "2024-03-03"}}}, {}} {
		id := int64(0)
		if opt.entryDate != "" {
			id = 1
		}
		q, args := opt.entryRangeSQL(id, linkedZeroDays)
		plan, err := storage.Query(db, "EXPLAIN QUERY PLAN "+q, planStep, args...)
		alertCheck(t, err)
		steps := strings.Join(plan, " | ")
		t.Log(steps)
		if !strings.Contains(steps, "health_zero_date") || strings.Contains(steps, "SCAN r") || strings.Contains(steps, "SCAN d") {
			t.Fatal(steps)
		}
	}
}
