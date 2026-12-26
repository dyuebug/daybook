package assistant

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"daybook/backend/internal/credentials"
	"daybook/backend/internal/modelapi"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

type modelsResult struct {
	Revision  int64
	DefaultID string
	Enabled   bool
	Models    []modelSummary
}

func modelsHTTP(t *testing.T, a *Service, body string, status int) string {
	t.Helper()
	w := testutil.Request(t, a, "/api/assistant/models", body, status)
	s := w.Body.String()
	if strings.Contains(s, "private-key") || strings.Contains(s, `"apiKey":`) || strings.Contains(s, "private-history") {
		t.Fatal("配置接口泄露凭据或会话")
	}
	return s
}

func modelsState(t *testing.T, a *Service, body string) modelsResult {
	t.Helper()
	var result modelsResult
	if err := json.Unmarshal([]byte(modelsHTTP(t, a, body, 200)), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

const addProfile = `{"revision":0,"action":"save","model":{"name":"测试","model":"qwen","provider":"ollama","baseUrl":"http://127.0.0.1:11434","maxTokens":100,"contextLimit":4096,"temperature":0,"timeoutSeconds":20,"stream":true}}`

func TestModelProfileLegacyAndAtomicChange(t *testing.T) {
	a := testApp(t)
	original := strings.Repeat("a", 120)
	raw, err := credentials.Encode(modelapi.Connection{Provider: "openai", BaseURL: "https://example.invalid/v1", Model: original, APIKey: "private-key"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.DB.Exec(`INSERT INTO prefs VALUES('assistant.model-service',?),('assistant',json_object('model',?,'welcome','private-history','unknown',42))`, raw, original); err != nil {
		t.Fatal(err)
	}
	old := modelsState(t, a, "")
	if old.Revision != 0 || !old.Enabled || !old.Models[0].APIKeySet || old.Models[0].Model != original || len(old.Models[0].Name) > 60 || old.Models[0].Local {
		t.Fatal(old)
	}
	if storage.Pref(a.DB, "assistant.model-service") != raw {
		t.Fatal("读取时改写旧配置")
	}
	s := modelsState(t, a, addProfile)
	if len(s.Models) != 2 || s.DefaultID != old.DefaultID || s.Revision != 1 {
		t.Fatal(s)
	}
	modelsHTTP(t, a, addProfile, 409)
	id := s.Models[1].ID
	activate := `{"revision":1,"action":"default","id":"` + id + `"}`
	// 第二次写入失败时，凭据和会话要一起回滚。
	if _, err = a.DB.Exec(`CREATE TRIGGER fail_session BEFORE INSERT ON prefs WHEN new.key='assistant' BEGIN SELECT RAISE(ABORT,'mock'); END`); err != nil {
		t.Fatal(err)
	}
	modelsHTTP(t, a, activate, 500)
	if got := modelsState(t, a, ""); got.Revision != 1 || got.DefaultID != old.DefaultID {
		t.Fatal(got)
	}
	if _, err = a.DB.Exec("DROP TRIGGER fail_session"); err != nil {
		t.Fatal(err)
	}
	s = modelsState(t, a, activate)
	if s.DefaultID != id || !s.Enabled || !s.Models[0].Local || s.Models[0].APIKeySet {
		t.Fatal(s)
	}
	var mirror modelapi.Connection
	if err = credentials.Decode(storage.Pref(a.DB, "assistant.model-service"), &mirror); err != nil || mirror.Model != "qwen" || mirror.APIKey != "" {
		t.Fatal("知识库读取的默认连接不匹配")
	}
	current, err := a.readState()
	if err != nil || current.Model != "qwen" || current.Welcome != "private-history" || !strings.Contains(storage.Pref(a.DB, "assistant"), `"unknown":42`) {
		t.Fatal("会话字段丢失")
	}
	s = modelsState(t, a, `{"revision":2,"action":"delete","id":"`+id+`"}`)
	if s.Enabled || s.DefaultID != old.DefaultID || len(s.Models) != 1 {
		t.Fatal(s)
	}
	modelsHTTP(t, a, `{"revision":3,"action":"enable","enabled":true}`, 403)
	if got := assistantRequest(t, a, `{"action":"configure","agent":"日程","model":"ignored"}`); got.Model != "" {
		t.Fatal("旧接口绕过开关")
	}
	modelsState(t, a, `{"revision":3,"action":"enable","enabled":true,"confirmRemote":true}`)
	if got := assistantRequest(t, a, ""); got.Model != original {
		t.Fatal("原始名称丢失")
	}
}

func TestModelProfileDraftAndPrivacy(t *testing.T) {
	a := testApp(t)
	count := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		count++
		if r.Header.Get("Authorization") != "Bearer private-key" {
			t.Error("认证错误")
		}
		output := `{"data":[{"id":"a"}]}`
		if r.Method == "POST" {
			var p struct {
				Messages []modelLine
				Max      int `json:"max_tokens"`
			}
			if json.NewDecoder(r.Body).Decode(&p) != nil || len(p.Messages) != 1 || p.Messages[0].Content != "OK" || p.Max != 8 {
				t.Error("测试请求包含多余信息")
			}
			output = `{"choices":[{"message":{"content":"成功"}}]}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(output))}, nil
	})
	draft := `"model":{"name":"A","model":"chat","baseUrl":"https://model.invalid/v1","provider":"openai","apiKey":"private-key","maxTokens":80,"contextLimit":4096,"timeoutSeconds":25}`
	for _, op := range []string{"test", "list", "save"} {
		prefix := `{"revision":0,"action":"` + op + `",`
		modelsHTTP(t, a, prefix+draft+"}", 403)
		if s := modelsState(t, a, ""); s.Enabled || s.Revision != 0 || len(s.Models) != 0 {
			t.Fatal(s)
		}
		modelsHTTP(t, a, prefix+`"confirmRemote":true,`+draft+"}", 200)
	}
	s := modelsState(t, a, "")
	if !s.Enabled || s.Revision != 1 || !s.Models[0].APIKeySet {
		t.Fatal(s)
	}
	model := strings.Replace(draft, `"apiKey":"private-key"`, `"id":"`+s.DefaultID+`"`, 1)
	for _, op := range []string{"test", "list", "save"} {
		prefix := `{"revision":1,"action":"` + op + `","confirmRemote":true,`
		modelsHTTP(t, a, prefix+strings.Replace(model, "model.invalid", "changed.invalid", 1)+"}", 400)
	}
	modelsHTTP(t, a, `{"revision":1,"action":"test","confirmRemote":true,`+model+"}", 200)
	if count != 3 {
		t.Fatal(count)
	}
	s = modelsState(t, a, `{"revision":1,"action":"save","confirmRemote":true,`+strings.Replace(model, `"name":`, `"clearApiKey":true,"name":`, 1)+"}")
	if s.Models[0].APIKeySet {
		t.Fatal("清除失败")
	}
}

func TestModelProfileGeneration(t *testing.T) {
	a := testApp(t)
	modelsState(t, a, addProfile)
	count := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		count++
		var body struct {
			Stream  bool
			Options map[string]float64
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || !body.Stream || body.Options["num_predict"] != 100 || body.Options["num_ctx"] != 4096 || len(body.Options) != 3 || body.Options["temperature"] != 0 {
			t.Error("参数丢失")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{\"message\":{\"content\":\"好\"},\"done\":false}\n{\"message\":{\"content\":\"的\"},\"done\":true}\n"))}, nil
	})
	if got, err := a.askModel(context.Background(), "qwen", []modelLine{{Role: "user", Content: "问题"}}); err != nil || got != "好的" {
		t.Fatal(got, err)
	}
	if _, err := a.askModel(context.Background(), "qwen", []modelLine{{Role: "user", Content: strings.Repeat("长", 1400)}}); err == nil {
		t.Fatal("未限制上下文")
	}
	modelsState(t, a, `{"revision":1,"action":"enable","enabled":false}`)
	if _, err := a.askModel(context.Background(), "qwen", []modelLine{{Role: "user", Content: "问题"}}); err == nil || count != 1 {
		t.Fatal("停用后仍访问模型")
	}
}

func TestModelProfileLegacyLocal(t *testing.T) {
	a := testApp(t)
	assistantRequest(t, a, `{"action":"configure","agent":"学习","model":"local-test"}`)
	s := modelsState(t, a, "")
	if !s.Enabled || s.Models[0].Model != "local-test" || s.Models[0].BaseURL != defaultOllamaURL {
		t.Fatal(s)
	}
	modelsState(t, a, `{"action":"delete","id":"legacy","revision":0}`)
	s = modelsState(t, a, "")
	if s.Enabled || s.DefaultID != "" || len(s.Models) > 0 {
		t.Fatal(s)
	}
}
