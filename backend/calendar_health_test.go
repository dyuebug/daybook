package backend

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"daybook/backend/internal/records"
	"daybook/backend/internal/testutil"
)

func TestCalendarHealthProjection(t *testing.T) {
	a := testApp(t)
	local, paired := calendarClients(t, a)
	const date = "2024-02-29"
	h := testutil.Save(t, a.db, records.Record{Kind: "habit", Title: "日饮水", Date: date})
	if _, err := a.db.Exec(`UPDATE habit_goals SET kind='quantity',unit='mL',target=600000 WHERE record_id=?;
		INSERT INTO habit_health_links(record_id,valid_from,metric,mode) VALUES(?,'2024-02-29','water','sum')`, h.ID, h.ID); err != nil {
		t.Fatal(err)
	}
	post := func(key, fields string) calendarJSON {
		t.Helper()
		w := testutil.Request(t, paired.handler, "/api/health", fmt.Sprintf(`{"requestId":%q,"instance":%q,%s}`, key, local.instance, fields), 200, paired.headers...)
		var data calendarJSON
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	glass := post("glass", `"action":"drink","amount":250,"date":"2024-02-29"`)
	post("mug", `"action":"drink","amount":350,"date":"2024-02-29"`)
	morning := post("taken", `"action":"create","metric":"med","title":"私密药名","body":"私密内容","date":"2024-02-29","time":"08:00","done":true`)
	evening := post("due", `"action":"create","metric":"med","title":"私密药名","date":"2024-02-29","time":"20:00"`)
	post("hidden", `"action":"create","metric":"weight","amount":72,"date":"2024-02-29","time":"09:00"`)
	if _, err := a.db.Exec("UPDATE health_metrics SET hidden=1 WHERE code='weight'"); err != nil {
		t.Fatal(err)
	}
	const path = "range?from=2024-02-29&until=2024-03-01&zone=Pacific%2FHonolulu"
	const query = path + "&sources=health,habit"
	const density = "density?year=2024&sources=health"
	calendarRows(t, local.request(path, nil, 200), "items", 0)
	testutil.Request(t, paired.handler, "/api/calendar/"+query, "", 401)
	testutil.Request(t, paired.handler, "/api/calendar/"+density, "", 401)
	paired.request(query+"&instance=old", nil, 409)
	changes := func() int64 {
		t.Helper()
		var total int64
		if err := a.db.QueryRow("SELECT total_changes()").Scan(&total); err != nil {
			t.Fatal(err)
		}
		return total
	}
	read := func(value, count float64) {
		t.Helper()
		before := changes()
		search := calendarJSON{"from": date, "until": "2024-03-01", "sources": "health"}
		hits := paired.request("search", search, 200)
		calendarRows(t, hits, "results", 3)
		rawHits, _ := json.Marshal(hits)
		for _, secret := range []string{"私密", "体重", "weight", "measuredAt", "mL"} {
			if strings.Contains(string(rawHits), secret) {
				t.Fatal("健康搜索暴露详情", secret)
			}
		}
		search["keyword"] = "私密"
		calendarRows(t, local.request("search", search, 200), "results", 0)
		page := paired.request(query, nil, 200)
		days := local.request(density, nil, 200)["days"].(calendarJSON)
		if len(days) != 1 || days[date] != 3.0 || changes() != before {
			t.Fatal("年密度与范围不一致或读取有副作用", days)
		}
		raw, _ := json.Marshal(page)
		for _, forbidden := range []string{"私密", "weight", "体重", "measuredAt", "body"} {
			if strings.Contains(string(raw), forbidden) {
				t.Fatal(forbidden, string(raw))
			}
		}
		items := map[string]calendarJSON{}
		for _, r := range calendarRows(t, page, "items", 4) {
			checkCalendarFields(t, r, calendarJSON{"allDay": true, "startDate": date})
			checkCalendarFields(t, r["capabilities"].(calendarJSON), calendarJSON{"view": true, "openSource": true, "move": false, "resize": false, "edit": false})
			items[r["key"].(string)] = r
		}
		water := items["health:water:"+date]
		checkCalendarFields(t, water, calendarJSON{"sourceId": "water", "timeKind": "summary", "title": "饮水"})
		checkCalendarFields(t, water["health"].(calendarJSON), calendarJSON{"metric": "water", "aggregation": "sum", "count": count, "unit": "mL", "value": value})
		goal := items[fmt.Sprintf("habit:%d:%s", h.ID, date)]["habit"].(calendarJSON)
		checkCalendarFields(t, goal["day"].(calendarJSON), calendarJSON{"daily": value, "done": value >= 600})
		for id, state := range map[string]string{fmt.Sprint(morning["id"]): "done", fmt.Sprint(evening["id"]): "pending"} {
			med := items["health:"+id+":business"]
			checkCalendarFields(t, med, calendarJSON{"status": state, "timeKind": "business", "title": "用药", "version": 1.0})
			if med["health"].(calendarJSON)["value"] != nil {
				t.Fatal(med)
			}
		}
	}
	read(600, 2)
	deleted := post("delete-water", fmt.Sprintf(`"action":"delete","id":%v,"version":1`, glass["id"]))
	read(350, 1)
	post("restore-water", fmt.Sprintf(`"action":"restore","id":%v,"version":%v`, glass["id"], deleted["version"]))
	read(600, 2)
}
