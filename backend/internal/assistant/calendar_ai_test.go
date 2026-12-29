package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"daybook/backend/internal/credentials"
	"daybook/backend/internal/modelapi"
)

func TestCalendarIntentFields(t *testing.T) {
	for _, want := range []CalendarIntent{
		{Kind: "event", Title: "读书", AllDay: true},
		{Kind: "event", Title: "读书", Time: "09:00", Frequency: "weekly", Weekdays: []int{1, 3}, Count: 6},
		{Kind: "task", Title: "读书", DueDate: "2028-02-29", Priority: "3", Duration: 30},
		{Kind: "agenda", Date: "2027-01-01", Until: "2027-01-03", After: "10:00", Before: "11:00"},
		{Kind: "conflicts", After: "10:00", Duration: 30},
		{Kind: "schedule", Preference: "读书", After: "09:00", Duration: 40},
		{Kind: "free", Duration: 15}, {Kind: "today"}, {Kind: "tomorrow", Before: "16:30"},
		{Kind: "review", Date: "2027-01-04"},
	} {
		b, _ := json.Marshal(want)
		got, err := decodeCalendarIntent(string(b), "读书")
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, err %v", b, got, err)
		}
	}
	for _, raw := range []string{
		"{}", "null", "[]", "无结果", `{"kind":"agenda"}{}`, `{"kind":"agenda","time":null}`,
		`{"kind":"agenda","kind":"free"}`, `{"kind":"agenda","Kind":"free"}`, `{"kind":"agenda","extra":true}`,
		`{"kind":"event","title":"读书","requestId":"inject"}`, `{"kind":"task","title":"读书","confirm":true}`,
		`{"kind":"delete"}`, `{"kind":"agenda","date":"2026-02-29"}`, `{"kind":"free","after":"8:00"}`,
		`{"kind":"free","before":"24:00"}`, `{"kind":"free","after":"16:00","before":"10:00"}`,
		`{"kind":"event","title":"模型编造"}`, `{"kind":"schedule","preference":"模型编造"}`,
		`{"kind":"event","title":"读书","time":"12:00","allDay":true}`,
		`{"kind":"event","title":"读书","frequency":"weekly","weekdays":[0]}`,
		`{"kind":"event","title":"读书","frequency":"weekly","weekdays":[1,1]}`,
		`{"kind":"event","title":"读书","frequency":"weekly","weekdays":[1],"date":"2026-12-29"}`,
		`{"kind":"event","title":"读书","frequency":"daily","weekdays":[1]}`,
		`{"kind":"event","title":"读书","frequency":"daily","count":2,"until":"2027-01-01"}`,
		`{"kind":"event","title":"读书","frequency":"daily","interval":1000}`,
		`{"kind":"event","title":"读书","frequency":"monthly","count":1001}`,
		`{"kind":"event","title":"读书","frequency":"monthly","count":0}`,
		`{"kind":"event","title":"读书","frequency":"monthly","interval":0}`,
		`{"kind":"free","duration":0}`,
		`{"kind":"event","title":"读书","priority":"3"}`, `{"kind":"task","title":"读书","priority":"4"}`,
		`{"kind":"task","title":"读书","frequency":"weekly"}`, `{"kind":"task","title":"读书","date":"2027-01-01"}`,
		`{"kind":"agenda","title":"读书"}`, `{"kind":"schedule","taskId":1}`, `{"kind":"event","title":"读书","duration":-2}`,
	} {
		if got, err := decodeCalendarIntent(raw, "读书"); !errors.Is(err, ErrCalendarIntent) || got.Kind != "" {
			t.Errorf("accepted untrusted intent %q: %+v", raw, got)
		}
	}
}

func TestCalendarIntentDateEvidence(t *testing.T) {
	for _, tc := range []struct {
		text   string
		intent CalendarIntent
		want   bool
	}{
		{"明天下午两点开会", CalendarIntent{Kind: "event", Title: "开会", Date: "2027-01-01"}, true},
		{"明天下午两点开会", CalendarIntent{Kind: "event", Title: "开会", Date: "2026-12-31"}, false},
		{"不要明天开会", CalendarIntent{Kind: "event", Title: "开会", Date: "2027-01-01"}, false},
		{"下周三学习两小时", CalendarIntent{Kind: "event", Title: "学习", Date: "2027-01-06"}, true},
		{"每周一和每周三学习", CalendarIntent{Kind: "event", Title: "学习", Frequency: "weekly", Weekdays: []int{1, 3}}, true},
		{"每周一九点学习", CalendarIntent{Kind: "event", Title: "学习", Frequency: "weekly", Weekdays: []int{3}}, false},
		{"明天之前的日程", CalendarIntent{Kind: "agenda", Until: "2027-01-01"}, true},
		{"今天到明天的日程", CalendarIntent{Kind: "agenda", Date: "2026-12-31", Until: "2027-01-01"}, true},
		{"安排明天的任务", CalendarIntent{Kind: "tomorrow"}, true},
		{"安排明天的任务", CalendarIntent{Kind: "today"}, false},
		{"截止后天添加待办读书", CalendarIntent{Kind: "task", Title: "读书", DueDate: "2027-01-02"}, true},
		{"添加待办读明天的书", CalendarIntent{Kind: "task", Title: "读明天的书"}, true},
	} {
		if got := tc.intent.matchesCalendarRequest(tc.text, "2026-12-31", 1); got != tc.want {
			t.Errorf("%s: %+v, got %v", tc.text, tc.intent, got)
		}
	}
}

func TestCalendarIntentConsentAndPrivacy(t *testing.T) {
	a := testApp(t)
	if _, err := CurrentCalendarModel(a.DB); !errors.Is(err, ErrCalendarModel) {
		t.Fatal("未配置模型")
	}
	const text = "每周一九点读书"
	const userKey = "private-key"
	var calls atomic.Int32
	var changed string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Messages []modelLine
			Max      int `json:"max_tokens"`
		}
		if r.URL.Path != "/secret-path/chat/completions" || r.Header.Get("Authorization") != "Bearer "+userKey ||
			json.NewDecoder(r.Body).Decode(&p) != nil || p.Max != 1200 || !reflect.DeepEqual(p.Messages, []modelLine{
			{Role: "system", Content: fmt.Sprintf(calendarPrompt, "2026-12-29", "Asia/Shanghai", 1)},
			{Role: "user", Content: text},
		}) {
			t.Error("模型发送范围不符")
		}
		switch calls.Add(1) {
		case 2:
			http.Error(w, userKey, 401)
			return
		case 3:
			// 旧凭据被同版本替换，主机名和标识不变。
			if _, err := a.DB.Exec("UPDATE prefs SET value=? WHERE key='assistant.model-service'", changed); err != nil {
				t.Error(err)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{
			"message": modelLine{Content: `{"kind":"event","title":"读书","time":"09:00","frequency":"weekly","weekdays":[1]}`},
		}}})
	}))
	defer server.Close()
	c := modelServiceConfig{Provider: "openai", BaseURL: server.URL + "/secret-path", APIKey: userKey, Model: "mock"}
	if err := a.saveModelService(c); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(`UPDATE prefs SET value=json_set(value,'$.welcome','private-history') WHERE key='assistant'`); err != nil {
		t.Fatal(err)
	}
	model, err := CurrentCalendarModel(a.DB)
	b, _ := json.Marshal(model)
	if err != nil || model.Fingerprint == "" || strings.Contains(string(b), model.Fingerprint) ||
		model.Label != "openai · mock · "+server.URL+" · v1" {
		t.Fatal("模型标识有误或泄露配置")
	}
	set, err := readModels(a.DB, "")
	if err != nil {
		t.Fatal(err)
	}
	set.BaseURL = server.URL + "/new-path"
	changed, err = credentials.Encode(set)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := a.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE prefs SET value=? WHERE key='assistant.model-service'", changed); err != nil {
		t.Fatal(err)
	}
	inside, err := CurrentCalendarModel(tx)
	if err != nil || inside.Label != model.Label || inside == model {
		t.Fatal("事务内未检测到地址变化")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	parse := func(expected CalendarModel) (CalendarIntent, CalendarModel, error) {
		return ParseCalendarIntent(context.Background(), a.DB, text, "2026-12-29", "Asia/Shanghai", 1, expected)
	}
	if _, _, err := parse(inside); !errors.Is(err, ErrCalendarModelChanged) || calls.Load() != 0 {
		t.Fatal("不应向未经同意的目标发送")
	}
	changes := func() int {
		var n int
		if err := a.DB.QueryRow("SELECT total_changes()").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := changes()
	i, used, err := parse(model)
	if err != nil || used != model || i.Kind != "event" || i.Date != "" || i.Frequency != "weekly" ||
		!reflect.DeepEqual(i.Weekdays, []int{1}) || changes() != before {
		t.Fatal(i, err)
	}
	var upstream *modelapi.Error
	if _, _, err := parse(model); !errors.As(err, &upstream) || upstream.Code != "MODEL_AUTH" || strings.Contains(err.Error(), userKey) {
		t.Fatal("上游错误未安全映射")
	}
	if i, _, err := parse(model); !errors.Is(err, ErrCalendarModelChanged) || i.Kind != "" || calls.Load() != 3 {
		t.Fatal("调用期间配置变化后仍产生草稿", err)
	}
	modelsState(t, a, `{"revision":1,"action":"enable","enabled":false}`)
	if _, _, err := parse(model); !errors.Is(err, ErrCalendarModel) || calls.Load() != 3 {
		t.Fatal("忽略了统一模型开关")
	}
}

func TestCalendarLegacyAndCancellation(t *testing.T) {
	a := testApp(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Error(r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"message": modelLine{Content: `{"kind":"today"}`}, "done": true})
	}))
	defer server.Close()
	raw, err := credentials.Encode(modelapi.Connection{Provider: "ollama", BaseURL: server.URL, Model: "mock"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec("INSERT INTO prefs VALUES('assistant.model-service',?)", raw); err != nil {
		t.Fatal(err)
	}
	parse := func(ctx context.Context) (CalendarIntent, CalendarModel, error) {
		return ParseCalendarIntent(ctx, a.DB, "今天怎么安排", "2026-12-29", "UTC", 1)
	}
	got, model, err := parse(context.Background())
	if err != nil || got.Kind != "today" || !strings.HasSuffix(model.Label, "v0") {
		t.Fatal(got, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	expired, end := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer end()
	for code, c := range map[string]context.Context{"MODEL_CANCELED": ctx, "MODEL_TIMEOUT": expired} {
		i, _, err := parse(c)
		var e *modelapi.Error
		if i.Kind != "" || !errors.As(err, &e) || e.Code != code {
			t.Fatalf("%s: %v", code, err)
		}
	}
}
