package backend

import (
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

type linkedResult struct {
	ID       int64
	Version  int64
	Replayed bool
	Items    []struct {
		ID      int64
		Version int64
		Day     struct {
			Amount, Completion float64
			Done, Recorded     bool
		}
	}
}

const habits = "/api/tasks/habits"
const health = "/api/health"

func linkedRequest(t *testing.T, app *App) func(string, string, string, int) linkedResult {
	t.Helper()
	mux := app.routes()
	instance := storage.Pref(app.db, "tasks.instance")
	return func(path, key, fields string, code int) linkedResult {
		t.Helper()
		body := ""
		if key != "" {
			body = fmt.Sprintf(`{"instance":%q,"requestId":%q,%s}`, instance, key, fields)
		}
		resp := testutil.Request(t, mux, path, body, code)
		var v linkedResult
		if err := json.Unmarshal(resp.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func TestHabitHealthWaterGoalAccess(t *testing.T) {
	a := testApp(t)
	local := linkedRequest(t, a)
	remote := newApp(a.db, false).routes()
	fields := func(version int, goal string) string {
		return fmt.Sprintf(`"action":"metric","version":%d,"definition":{"code":"water","name":"饮水","unit":"mL","aggregation":"sum","trend":"higher","minimum":%s,"hidden":true}`, version, goal)
	}
	paired := func(key, payload string, status int) {
		t.Helper()
		body := fmt.Sprintf(`{"instance":%q,"requestId":%q,%s}`, storage.Pref(a.db, "tasks.instance"), key, payload)
		testutil.Request(t, remote, health, body, status, "Authorization", "Bearer "+storage.Pref(a.db, "pair"))
	}
	paired("blocked", fields(1, "2400"), 403)
	if storage.Pref(a.db, "goal") != "2000" {
		t.Fatal("配对端改写了本机饮水目标")
	}
	paired("hide", fields(1, "2000"), 200)
	paired("drink", `"action":"drink","amount":250,"date":"2024-01-02"`, 200)
	testutil.Request(t, a.routes(), "/api/settings", `{"action":"goal","goal":2300}`, 200)
	paired("stale", fields(2, "2000"), 409)
	for _, goal := range []string{"0", "1.1", "50001"} {
		local(health, "invalid", fields(3, goal), 400)
	}
	local(health, "goal", fields(3, "2200"), 200)
	if replay := local(health, "goal", fields(3, "2200"), 200); !replay.Replayed || replay.Version != 4 {
		t.Fatal(replay)
	}
	local(health, "goal", fields(3, "2100"), 409)
	if storage.Pref(a.db, "goal") != "2200" {
		t.Fatal("健康页与旧设置不同步")
	}
}

func TestHabitHealthExplicitZeroAndExists(t *testing.T) {
	request := linkedRequest(t, testApp(t))
	write := func(key, metric string, amount int) int64 {
		t.Helper()
		return request(health, key, fmt.Sprintf(`"action":"create","metric":%q,"amount":%d,"date":"2024-03-01","time":"08:00"`, metric, amount), 200).ID
	}
	remove := func(key string, id int64) {
		t.Helper()
		request(health, key, fmt.Sprintf(`"action":"delete","id":%d,"version":1`, id), 200)
	}
	check := func(id int64, amount float64, recorded, done bool) {
		t.Helper()
		out := request(fmt.Sprintf("%s?view=day&id=%d&date=2024-03-01", habits, id), "", "", 200)
		if len(out.Items) != 1 {
			t.Fatal(out)
		}
		d := out.Items[0].Day
		if d.Amount != amount || d.Recorded != recorded || d.Done != done {
			t.Fatal(d, amount, recorded, done)
		}
	}
	zero := write("zero", "steps", 0)
	steps := request(habits, "create-step", `"action":"create","habit":{"name":"走路","startDate":"2024-02-29","goal":{"kind":"daily","recordType":"quantity","target":500,"unit":"步"}}`, 200).ID
	request(habits, "link-step", fmt.Sprintf(`"action":"link","id":%d,"version":1,"metric":"steps","mode":"sum","validFrom":"2024-02-29"`, steps), 200)
	check(steps, 0, true, false)
	walk := write("walk", "steps", 500)
	check(steps, 500, true, true)
	remove("undo-walk", walk)
	check(steps, 0, true, false)
	remove("undo-zero", zero)
	check(steps, 0, false, false)

	first := write("morning", "weight", 65)
	weight := request(habits, "create-weight", `"action":"create","habit":{"name":"称重","startDate":"2024-02-29","goal":{"kind":"daily","recordType":"boolean","target":1}}`, 200).ID
	request(habits, "link-weight", fmt.Sprintf(`"action":"link","id":%d,"version":1,"metric":"weight","mode":"exists","validFrom":"2024-02-29"`, weight), 200)
	check(weight, 1, true, true)
	second := write("evening", "weight", 66)
	check(weight, 1, true, true)
	remove("undo-first", first)
	check(weight, 1, true, true)
	remove("undo-second", second)
	check(weight, 0, false, false)
}

func TestHabitHealthHTTP(t *testing.T) {
	a := testApp(t)
	mux := a.routes()
	remote := newApp(a.db, false).routes()
	for _, p := range []string{health, habits} {
		testutil.Request(t, remote, p, "", 401)
		testutil.Request(t, remote, p, "{}", 403, "Origin", "https://other.invalid")
		testutil.Request(t, remote, p, "", 200, "Authorization", "Bearer "+storage.Pref(a.db, "pair"))
	}
	request := linkedRequest(t, a)
	create := request(habits, "water-create", `"action":"create","habit":{"name":"饮水","category":"健康","startDate":"2024-02-26","goal":{"kind":"daily","recordType":"quantity","target":2000,"unit":"ml"}}`, 200)
	id := create.ID
	request(habits, "water-link", fmt.Sprintf(`"action":"link","id":%d,"version":1,"metric":"water","mode":"sum","validFrom":"2024-02-26"`, id), 200)
	get := func(date string, want float64) int64 {
		t.Helper()
		out := request(fmt.Sprintf("%s?view=day&id=%d&date=%s", habits, id, date), "", "", 200)
		if len(out.Items) != 1 {
			t.Fatal(out)
		}
		d := out.Items[0].Day
		if d.Amount != want || d.Completion != min(1, want/2000) || d.Done != (want >= 2000) {
			t.Fatal(d, want)
		}
		return out.Items[0].Version
	}
	ver := get("2024-02-29", 0)
	request(habits, "double", fmt.Sprintf(`"action":"check","id":%d,"version":%d,"amount":250,"date":"2024-02-29"`, id, ver), 400)
	var first, last int64
	for i := 1; i <= 9; i++ {
		key := fmt.Sprintf("water-%d", i)
		body := `"action":"create","metric":"water","amount":250,"date":"2024-02-29","time":"12:00"`
		if i%2 == 1 {
			body += fmt.Sprintf(`,"habitId":%d,"habitVersion":%d`, id, ver)
		}
		x := request(health, key, body, 200)
		if i == 1 {
			first = x.ID
		}
		last = x.ID
		if replay := request(health, key, body, 200); !replay.Replayed || replay.ID != x.ID {
			t.Fatal(replay)
		}
		ver = get("2024-02-29", float64(i*250))
	}
	var events, raw int
	if err := a.db.QueryRow("SELECT (SELECT count(*) FROM habit_events),(SELECT count(*) FROM health_details)").Scan(&events, &raw); err != nil || events != 0 || raw != 9 {
		t.Fatal(err, events, raw)
	}
	request(health, "water-delete", fmt.Sprintf(`"action":"delete","id":%d,"version":1`, last), 200)
	get("2024-02-29", 2000)
	request(health, "water-edit", fmt.Sprintf(`"action":"update","id":%d,"version":1,"amount":100,"date":"2024-02-29","time":"12:05"`, first), 200)
	get("2024-02-29", 1850)
	request(health, "water-move", fmt.Sprintf(`"action":"update","id":%d,"version":2,"amount":100,"date":"2024-03-01","time":"12:05"`, first), 200)
	get("2024-02-29", 1750)
	ver = get("2024-03-01", 100)
	request(habits, "water-unlink", fmt.Sprintf(`"action":"unlink","id":%d,"version":%d`, id, ver), 200)
	get("2024-03-01", 100)
	testutil.Request(t, mux, "/api/delete", fmt.Sprintf(`{"id":%d}`, id), 200)
	trash := request(habits+"?view=trash", "", "", 200)
	if len(trash.Items) != 1 || trash.Items[0].ID != id {
		t.Fatal(trash)
	}
	request(habits, "water-recover", fmt.Sprintf(`"action":"undelete","id":%d,"version":%d`, id, trash.Items[0].Version), 200)
	get("2024-03-01", 100)
}

func TestHealthConcurrentRetry(t *testing.T) {
	a := testApp(t)
	mux := a.routes()
	body := fmt.Sprintf(`{"action":"drink","date":"2024-02-29","amount":250,"requestId":"one-cup","instance":%q}`, storage.Pref(a.db, "tasks.instance"))
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/health", strings.NewReader(body))
			r.Header.Set("X-Daybook", "1")
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			results <- w
		}()
	}
	var ids [2]linkedResult
	for i := range ids {
		w := <-results
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		if err := json.Unmarshal(w.Body.Bytes(), &ids[i]); err != nil {
			t.Fatal(err)
		}
	}
	if ids[0].ID == 0 || ids[0].ID != ids[1].ID || ids[0].Replayed == ids[1].Replayed {
		t.Fatal(ids)
	}
	var count int
	if err := a.db.QueryRow("SELECT count(*) FROM records WHERE kind='water'").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
