package backend

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"daybook/backend/internal/credentials"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

const aiBase = kbPrefix + "ai/"

type aiState struct {
	Enabled   bool
	Revision  int
	DefaultID string
	Models    []struct {
		ID, Name, BaseURL string
		APIKeySet, Local  bool
	}
	Assistant *struct{ APIKeySet bool }
}

func knowledgeSettings(t *testing.T, h http.Handler, p kbPayload) aiState {
	t.Helper()
	w := testutil.Request(t, h, aiBase+"settings", kbJSON(t, p), 200)
	if strings.Contains(w.Body.String(), "mock-private") || strings.Contains(w.Body.String(), `"apiKey":`) {
		t.Fatal("配置泄露密钥")
	}
	var s aiState
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func aiParams(url string) kbPayload {
	return kbPayload{"name": "本机测试", "provider": "openai", "model": "test-1", "baseUrl": url,
		"apiKey": "mock-private", "maxTokens": 32, "contextLimit": 128, "temperature": 0.25, "timeoutSeconds": 5, "stream": true}
}

func enableAI(t *testing.T, h http.Handler, url string) aiState {
	t.Helper()
	knowledgeSettings(t, h, kbPayload{"action": "save", "revision": 0, "model": aiParams(url)})
	return knowledgeSettings(t, h, kbPayload{"action": "enable", "revision": 1, "enabled": true})
}

func TestKnowledgeAISettings(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	remote := newApp(a.db, false).routes()
	path := aiBase + "settings"
	testutil.Request(t, h, path, "", 403, "X-Daybook", "")
	testutil.Request(t, h, path, "", 403, "Origin", "https://other.invalid")
	testutil.Request(t, h, path, "", 409, "X-KB-Instance", "stale")
	testutil.Request(t, remote, path, "", 401)
	for _, endpoint := range []string{"settings", "test", "generate", "policy", "session", "retrieve", "ask"} {
		testutil.Request(t, remote, aiBase+endpoint, "{}", 401)
		testutil.Request(t, remote, aiBase+endpoint, "{}", 403, "Authorization", "Bearer "+storage.Pref(a.db, "pair"))
	}
	for _, endpoint := range []string{"policies", "sessions", "session?id=example"} {
		testutil.Request(t, remote, aiBase+endpoint, "", 401)
		testutil.Request(t, remote, aiBase+endpoint, "", 403, "Authorization", "Bearer "+storage.Pref(a.db, "pair"))
	}
	if s := knowledgeSettings(t, h, nil); s.Enabled || s.Models == nil || len(s.Models) != 0 || s.Revision != 0 {
		t.Fatal(s)
	}
	testutil.Request(t, h, aiBase+"test", "{}", 403)
	testutil.Request(t, h, path, `{"action":"enable","enabled":true}`, 400)
	m := aiParams("http://example.invalid/v1")
	save := kbPayload{"action": "save", "model": m, "revision": 0}
	testutil.Request(t, h, path, kbJSON(t, save), 400)
	m["baseUrl"] = "https://example.invalid/v1/"
	s := knowledgeSettings(t, h, save)
	if s.Enabled || len(s.Models) != 1 || s.DefaultID == "" || s.Models[0].Local || !s.Models[0].APIKeySet {
		t.Fatal(s)
	}
	if runtime.GOOS == "windows" && !strings.HasPrefix(storage.Pref(a.db, "knowledge.ai.v1"), "dpapi:") {
		t.Fatal("AI 密钥未使用平台保护")
	}
	testutil.Request(t, h, path, kbJSON(t, save), 409)
	delete(m, "apiKey")
	m["id"] = s.DefaultID
	save["revision"] = s.Revision
	m["name"] = "改名"
	if s = knowledgeSettings(t, h, save); !s.Models[0].APIKeySet {
		t.Fatal("同地址应保留密钥")
	}
	m["baseUrl"] = "https://other.invalid/v1"
	save["revision"] = s.Revision
	testutil.Request(t, h, path, kbJSON(t, save), 400)
	m["clearApiKey"] = true
	if s = knowledgeSettings(t, h, save); s.Models[0].APIKeySet {
		t.Fatal("应清除密钥")
	}
	s = knowledgeSettings(t, h, kbPayload{"action": "enable", "enabled": true, "revision": s.Revision})
	testutil.Request(t, h, aiBase+"test", kbJSON(t, kbPayload{"revision": s.Revision}), 403)
	testutil.Request(t, h, aiBase+"generate", kbJSON(t, kbPayload{"revision": s.Revision, "prompt": "x"}), 403)
	testutil.Request(t, h, aiBase+"generate", kbJSON(t, kbPayload{"revision": s.Revision - 1, "prompt": "x", "confirmRemote": true}), 409)
	testutil.Request(t, h, aiBase+"generate", kbJSON(t, kbPayload{"revision": s.Revision, "prompt": "x", "baseUrl": "http://127.0.0.1"}), 400)
	if got := knowledgeSettings(t, newApp(a.db, true).routes(), nil); got.DefaultID != s.DefaultID || !got.Enabled {
		t.Fatal("配置未持久化")
	}
}

func TestKnowledgeAICloudThroughLoopback(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"message":{"content":"成功"},"done":true}`)
	}))
	defer server.Close()
	h := testApp(t).routes()
	m := aiParams(server.URL)
	m["provider"], m["model"], m["stream"] = "ollama", "test:Cloud", false
	s := knowledgeSettings(t, h, kbPayload{"action": "save", "model": m, "revision": 0})
	if s.Models[0].Local {
		t.Fatal("本机代理云模型应提示用户确认")
	}
	knowledgeSettings(t, h, kbPayload{"action": "enable", "revision": 1, "enabled": true})
	testutil.Request(t, h, aiBase+"test", `{"revision":2}`, 403)
	testutil.Request(t, h, aiBase+"generate", `{"revision":2,"prompt":"测试"}`, 403)
	testutil.Request(t, h, aiBase+"generate", `{"revision":2,"prompt":"测试","confirmRemote":true}`, 200)
	if calls.Load() != 1 {
		t.Fatal("未确认的请求到达了模型服务")
	}
}

func TestKnowledgeAIImportAndSwitch(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer mock-private" {
			t.Error("助手凭据或地址错误")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"成功"}}]}`)
	}))
	defer server.Close()
	a := testApp(t)
	h := a.routes()
	raw, err := credentials.Encode(kbPayload{"provider": "openai", "baseUrl": server.URL + "/v1", "model": "assistant-model", "apiKey": "mock-private"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.db.Exec("INSERT INTO prefs VALUES('assistant.model-service',?)", raw); err != nil {
		t.Fatal(err)
	}
	// 不能把导入来源的旧密钥转交给其他服务，也不能未提示就清空。
	testutil.Request(t, h, "/api/assistant", `{"action":"model-service","provider":"openai","baseUrl":"https://changed.invalid/v1","model":"other"}`, 400)
	if storage.Pref(a.db, "assistant.model-service") != raw {
		t.Fatal("助手原配置被意外改写")
	}
	s := enableAI(t, h, server.URL+"/other")
	if s.Assistant == nil || !s.Assistant.APIKeySet {
		t.Fatal("未显示助手配置")
	}
	first := s.DefaultID
	s = knowledgeSettings(t, h, kbPayload{"action": "import", "revision": s.Revision})
	if len(s.Models) != 2 || s.DefaultID != first || calls.Load() != 0 {
		t.Fatal("导入不应改变默认或产生调用")
	}
	id := s.Models[1].ID
	testutil.Request(t, h, aiBase+"test", kbJSON(t, kbPayload{"revision": s.Revision, "id": id}), 200)
	s = knowledgeSettings(t, h, kbPayload{"action": "default", "revision": s.Revision, "id": id})
	testutil.Request(t, h, aiBase+"generate", kbJSON(t, kbPayload{"revision": s.Revision, "prompt": "你好"}), 200)
	s = knowledgeSettings(t, h, kbPayload{"action": "delete", "revision": s.Revision, "id": id})
	if s.Enabled || s.DefaultID != first || calls.Load() != 2 || storage.Pref(a.db, "assistant.model-service") != raw {
		t.Fatal("删除不应改动助手配置或静默切换服务")
	}
	testutil.Request(t, h, aiBase+"test", kbJSON(t, kbPayload{"revision": s.Revision}), 403)
}

func TestKnowledgeAIGeneration(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct {
			Model       string
			Messages    []struct{ Role, Content string }
			Stream      bool
			MaxTokens   int `json:"max_tokens"`
			Temperature float64
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) != 1 || body.Messages[0].Role != "user" ||
			body.Model != "test-1" || body.Temperature != 0.25 || r.Header.Get("Authorization") != "Bearer mock-private" {
			t.Error("模型请求不符合预期")
			return
		}
		prompt := body.Messages[0].Content
		if prompt == "OK" && (body.MaxTokens > 8 || !body.Stream) {
			t.Error("连接测试未限制输出或未遵循流模式")
		}
		if prompt != "OK" && body.MaxTokens != 32 {
			t.Error("未传输出限制")
		}
		if !body.Stream {
			io.WriteString(w, `{"choices":[{"message":{"content":"普通"}}],"usage":{"prompt_tokens":2,"completion_tokens":1}}`)
			return
		}
		fmt.Fprint(w, "data: "+`{"choices":[{"delta":{"content":"文本\n<script>"}}]}`+"\n\n")
		if prompt != "断流" {
			fmt.Fprint(w, "data: [DONE]\n\n")
		}
	}))
	defer server.Close()
	h := testApp(t).routes()
	s := enableAI(t, h, server.URL)
	testutil.Request(t, h, aiBase+"test", `{"revision":2,"prompt":"文档"}`, 400)
	testutil.Request(t, h, aiBase+"generate", kbJSON(t, kbPayload{"revision": s.Revision, "prompt": strings.Repeat("文", 29)}), 400)
	testutil.Request(t, h, aiBase+"generate", `{"revision":2,"prompt":"  "}`, 400)
	w := testutil.Request(t, h, aiBase+"test", `{"revision":2}`, 200)
	if !strings.Contains(w.Body.String(), "文本") || strings.Contains(w.Body.String(), "<script>") {
		t.Fatal(w.Body)
	}
	w = testutil.Request(t, h, aiBase+"generate", `{"revision":2,"prompt":"测试","stream":false}`, 200)
	if !strings.Contains(w.Body.String(), `"totalTokens":3`) || !strings.Contains(w.Body.String(), "普通") {
		t.Fatal(w.Body)
	}
	for _, p := range []string{"正常", "断流"} {
		w = testutil.Request(t, h, aiBase+"generate", kbJSON(t, kbPayload{"revision": 2, "prompt": p}), 200)
		result := w.Body.String()
		if !w.Flushed || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") || !strings.Contains(result, "event: delta") ||
			strings.Contains(result, "event: done") != (p == "正常") || strings.Contains(result, "event: error") != (p == "断流") || strings.Contains(result, "<script>") {
			t.Fatal(result)
		}
	}
	if calls.Load() != 4 {
		t.Fatal("无效请求不应访问上游")
	}
}

func TestKnowledgeAIDisableCancelsInFlight(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-r.Context().Done():
			close(stopped)
		case <-time.After(4 * time.Second):
			t.Error("上游没有收到取消")
		}
	}))
	defer server.Close()
	h := testApp(t).routes()
	enableAI(t, h, server.URL)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		r := httptest.NewRequest("POST", aiBase+"test", strings.NewReader(`{"revision":2}`))
		r.Host = "127.0.0.1:8765"
		r.Header.Set("X-Daybook", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		done <- w
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("请求未到达")
	}
	testutil.Request(t, h, kbPrefix+"books", "", 200)
	knowledgeSettings(t, h, kbPayload{"revision": 2, "action": "enable", "enabled": false})
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("关闭后未及时取消")
	}
	if w := <-done; w.Code != 499 || !strings.Contains(w.Body.String(), "MODEL_CANCELED") {
		t.Fatal(w.Code, w.Body)
	}
}
