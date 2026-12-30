package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"daybook/backend/internal/modelapi"
	"daybook/backend/internal/storage"
)

func routeMock(status int, text string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(text))}, nil
}

func routedModels(t *testing.T) (*Service, string, string) {
	t.Helper()
	a := testApp(t)
	id := modelsState(t, a, addProfile).DefaultID
	b := strings.NewReplacer(`"revision":0`, `"revision":1`, "qwen", "other").Replace(addProfile)
	alt := modelsState(t, a, b).Models[1].ID
	body := fmt.Sprintf(`{"action":"routes","revision":2,"instance":"%s","routes":{"agent":{"modelId":"%s","fallbackId":"%s"}}}`, storage.Pref(a.DB, "tasks.instance"), id, alt)
	modelsHTTP(t, a, strings.Replace(body, "agent", "bogus", 1), 400)
	modelsHTTP(t, a, strings.Replace(body, alt, id, 1), 400)
	modelsHTTP(t, a, strings.Replace(body, "instance", "unrelated", 1), 400)
	modelsHTTP(t, a, body, 200)
	modelsHTTP(t, a, body, 409)
	modelsHTTP(t, a, `{"action":"delete","revision":3,"id":"`+id+`"}`, 400)
	return a, id, alt
}

func TestAgentModelRouteFallbackAndIsolation(t *testing.T) {
	a, id, alt := routedModels(t)
	calls := []string{}
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		var in struct {
			Model    string
			Messages []modelLine
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Messages) != 1 || in.Messages[0].Content != "孤立消息" {
			t.Fatal("发送边界异常")
		}
		calls = append(calls, in.Model)
		if in.Model == "qwen" {
			return routeMock(503, "private-key")
		}
		return routeMock(200, `{"done":true,"message":{"content":"{}"},"prompt_eval_count":6,"eval_count":1}`)
	})
	ctx := context.Background()
	for _, tc := range []struct {
		id       string
		revision int64
	}{{"", 2}, {alt, 2}, {"stale", 3}} {
		if _, err := a.PlanAgent(ctx, tc.id, "孤立消息", tc.revision); !errors.Is(err, errModelsChanged) {
			t.Fatal(err)
		}
	}
	if got, err := a.PlanAgent(ctx, "", "孤立消息", 3); err != nil || got != "{}" {
		t.Fatal(got, err)
	}
	if _, err := a.PlanAgent(ctx, id, "孤立消息", 3); err == nil || strings.Contains(err.Error(), "private-key") {
		t.Fatal("显式选择触发了额外调用或未脱敏")
	}
	if strings.Join(calls, ",") != "qwen,other,qwen" {
		t.Fatal(calls)
	}
	usage, err := (&Service{DB: a.DB}).modelUsage()
	if err != nil || usage[id]["agent"].Failed != 2 || usage[alt]["agent"].Total != 7 || usage[alt]["agent"].Reported != 1 {
		t.Fatal(err, usage)
	}
	if strings.Contains(modelsHTTP(t, a, "", 200), "孤立消息") {
		t.Fatal("统计包含原文")
	}
	set, err := readModels(a.DB, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*modelProfile){
		func(m *modelProfile) { m.BaseURL = "https://remote.invalid" },
		func(m *modelProfile) { m.BaseURL = "http://127.0.0.1:9123" },
		func(m *modelProfile) { m.Model = "cloud-model" },
		func(m *modelProfile) { m.Provider = "openai" },
		func(m *modelProfile) { m.APIKey = "other" },
	} {
		second := set.find(alt)
		original := *second
		mutate(second)
		if set.validateRoutes(true) == nil {
			t.Fatal("扩大备用目标")
		}
		*second = original
	}
}

func TestModelRouteScenesRemoteConsent(t *testing.T) {
	a, id, _ := routedModels(t)
	save := strings.NewReplacer(`"revision":0`, `"revision":3,"confirmRemote":true`, "qwen", "remote-chat", "http://127.0.0.1:11434", "https://example.invalid").Replace(addProfile)
	remote := modelsState(t, a, save).Models[2].ID
	body := fmt.Sprintf(`{"action":"routes","revision":4,"instance":"%s","routes":{"chat":{"modelId":"%s"},"image":{"modelId":"%s"}}}`, storage.Pref(a.DB, "tasks.instance"), remote, remote)
	modelsHTTP(t, a, body, 403)
	modelsHTTP(t, a, strings.Replace(body, `"revision":4`, `"revision":4,"confirmRemote":true`, 1), 200)
	var hosts []string
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		hosts = append(hosts, r.URL.Hostname())
		return routeMock(200, `{"done":true,"message":{"content":"ok"}}`)
	})
	if _, err := a.modelReply(context.Background(), state{Model: "qwen", Agent: "学习"}, "测试"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.askScene(context.Background(), "image", "", "qwen", nil, []modelLine{{Role: "user", Content: "测试"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.askModel(context.Background(), "qwen", []modelLine{{Role: "user", Content: "测试"}}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(hosts, ",") != "example.invalid,example.invalid,127.0.0.1" {
		t.Fatal(hosts)
	}
	usage, err := a.modelUsage()
	if err != nil || usage[id]["default"].Calls != 1 || usage[remote]["chat"].Calls != 1 || usage[remote]["image"].Calls != 1 {
		t.Fatal(usage, err)
	}
	modelsState(t, a, `{"action":"enable","revision":5,"enabled":false}`)
	modelsHTTP(t, a, `{"action":"enable","revision":6,"enabled":true}`, 403)
}

func TestAgentModelChangeDuringCall(t *testing.T) {
	for _, status := range []int{200, 503} {
		a, _, _ := routedModels(t)
		called := 0
		a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
			called++
			modelsState(t, a, `{"action":"enable","revision":3,"enabled":false}`)
			return routeMock(status, `{"done":true,"message":{"content":"{}"}}`)
		})
		if raw, err := a.PlanAgent(context.Background(), "", "样例", 3); !errors.Is(err, errModelsChanged) || raw != "" || called != 1 {
			t.Fatal(raw, err, called)
		}
	}
}

func TestAgentModelInterruptRecoveryAndProbe(t *testing.T) {
	a, id, _ := routedModels(t)
	calls := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		switch calls {
		case 1:
			return routeMock(200, `{"done":false,"message":{"content":"partial"}}`)
		case 2:
			<-r.Context().Done()
			return nil, r.Context().Err()
		case 3:
			return routeMock(200, `{"done":true,"message":{"content":"{\"daybook\":true}"}}`)
		}
		return routeMock(200, `{"done":true,"message":{"content":"{}"}}`)
	})
	ctx := context.Background()
	if _, err := a.PlanAgent(ctx, "", "示例", 3); err == nil || calls != 1 {
		t.Fatal("断流后不应自动重试")
	}
	timeout, cancel := context.WithTimeout(ctx, 120*time.Millisecond)
	defer cancel()
	var cause *modelapi.Error
	if _, err := a.PlanAgent(timeout, "", "示例", 3); !errors.As(err, &cause) || cause.Code != "MODEL_TIMEOUT" || calls != 2 {
		t.Fatal(err)
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := a.PlanAgent(stopped, "", "示例", 3); err == nil || calls != 2 {
		t.Fatal("已停止仍访问模型")
	}
	body := fmt.Sprintf(`{"action":"probe","revision":3,"instance":"%s","id":"%s"}`, storage.Pref(a.DB, "tasks.instance"), id)
	probe := modelsHTTP(t, a, body, 200)
	if !strings.Contains(probe, `"jsonResponse":true`) || !strings.Contains(probe, `"stream":true`) || !strings.Contains(probe, `"usageReported":false`) {
		t.Fatal(probe)
	}
	if got, err := a.PlanAgent(ctx, "", "示例", 3); err != nil || got != "{}" {
		t.Fatal(got, err)
	}
	modelsState(t, a, `{"action":"enable","revision":3,"enabled":false}`)
	if _, err := a.PlanAgent(ctx, id, "示例", 4); err == nil || calls != 4 {
		t.Fatal("已关闭后仍调用模型")
	}
	if _, err := testApp(t).PlanAgent(ctx, "", "示例", 0); err == nil {
		t.Fatal("未配置却返回成功")
	}
}

func TestAgentModelUsageParallelAndRedaction(t *testing.T) {
	if inputContainsSecret("testing 示例", "test") || !inputContainsSecret("密钥 test", "test") {
		t.Fatal("短密钥边界有误")
	}
	a := testApp(t)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.recordModelUsage("mock", "agent", &modelapi.Usage{PromptTokens: 5, CompletionTokens: 2, TotalTokens: 7}, nil)
		}()
	}
	wg.Wait()
	totals, err := a.modelUsage()
	if err != nil || totals["mock"]["agent"].Total != 84 || totals["mock"]["agent"].Calls != 12 {
		t.Fatal(err, totals)
	}
	if !containsCredential(`{"data":"private\u002dkey"}`, "private-key") {
		t.Fatal("转义回显密钥")
	}
	draft := `{"action":"save","revision":0,"model":{"name":"A","model":"chat","baseUrl":"http://127.0.0.1:8045","provider":"openai","apiKey":"private-key","maxTokens":20,"timeoutSeconds":10,"contextLimit":4000}}`
	saved := modelsState(t, a, draft)
	if found, err := a.ContainsModelSecret("误粘贴 private-key"); err != nil || !found {
		t.Fatal("未检测粘贴的凭据", err)
	}
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatal("不应发送凭据")
		return nil, nil
	})
	if _, err := a.PlanAgent(context.Background(), "", "误粘贴 private-key", 1); err == nil {
		t.Fatal("误发送凭据")
	}
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "GET" {
			return routeMock(200, `{"data":[{"id":"private-key"},{"id":"safe"}]}`)
		}
		return routeMock(200, `{"choices":[{"message":{"content":"private-key"}}]}`)
	})
	modelsHTTP(t, a, `{"action":"list","revision":1,"id":"`+saved.DefaultID+`"}`, 200)
	modelsHTTP(t, a, `{"action":"test","revision":1,"id":"`+saved.DefaultID+`"}`, 400)
	if text, err := a.PlanAgent(context.Background(), "", "消息", 1); err == nil || text != "" {
		t.Fatal("模型回显密钥")
	}
}
