package assistant

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func testApp(t *testing.T) *Service {
	t.Helper()
	return &Service{DB: testutil.Open(t)}
}

func assistantRequest(t *testing.T, a *Service, body string) workspace {
	t.Helper()
	w := testutil.Request(t, a, "/api/assistant", body, 200)
	var s workspace
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAssistantAPIAccessAndConfig(t *testing.T) {
	a := testApp(t)
	s := assistantRequest(t, a, "")
	if s.Agent != "日程" || s.Wechat.Status != "disconnected" || s.Tasks == nil || len(s.Tasks) != 0 || s.Docs == nil || len(s.Commands) == 0 {
		t.Fatal("初始工作台状态错误")
	}
	for _, body := range []string{
		`{"action":"configure","agent":"无效"}`,
		`{"action":"configure","agent":"学习","model":"remote:CLOUD"}`,
		`{"action":"configure","agent":"学习","model":"../other"}`,
		`{"action":"configure","agent":"学习","welcome":"` + strings.Repeat("好", 501) + `"}`,
		`{"action":"chat","text":" "}`,
		`{"action":"chat","text":"/today","extra":true}`,
		`{"action":"session","id":"missing"}`,
		`{"action":"unknown"}`,
	} {
		testutil.Request(t, a, "/api/assistant", body, 400)
	}
	assistantRequest(t, a, `{"action":"configure","agent":"学习","welcome":"  你好  "}`)
	s = assistantRequest(t, a, "")
	if s.Agent != "学习" || s.Welcome != "你好" || len(s.Current) != 0 {
		t.Fatal("设置未正确保存")
	}
}

func TestAssistantAPIHistory(t *testing.T) {
	a := testApp(t)
	assistantRequest(t, a, `{"action":"chat","text":"/agent 学习"}`)
	s := assistantRequest(t, a, `{"action":"chat","text":"/status"}`)
	if len(s.Current) != 4 || s.Current[0].Source != "web" || !strings.Contains(s.Current[3].Text, "学习") {
		t.Fatal("助手状态未同步")
	}
	s = assistantRequest(t, a, `{"action":"chat","text":"/new"}`)
	if len(s.Sessions) != 1 || s.Sessions[0].Count != 4 || len(s.Current) != 0 {
		t.Fatal("归档失败")
	}
	id := s.Sessions[0].ID
	assistantRequest(t, a, `{"action":"chat","text":"菜单"}`)
	s = assistantRequest(t, a, `{"action":"chat","text":"/clear"}`)
	if len(s.Sessions) != 1 || len(s.Current) != 0 || len(s.Logs) != 10 {
		t.Fatal("清空上下文不应删除日志或新增存档")
	}
	s = assistantRequest(t, a, fmt.Sprintf(`{"action":"session","id":%q}`, id))
	if len(s.Messages) != 4 || s.Messages[0].Text != "/agent 学习" || s.Messages[3].Role != "assistant" {
		t.Fatal("无法查看存档")
	}
}

func TestAssistantAPIRecords(t *testing.T) {
	a := testApp(t)
	s := assistantRequest(t, a, `{"action":"task","title":"背单词","date":"9998-01-01","time":"09:00"}`)
	if len(s.Tasks) != 1 || !s.Tasks[0].Remind {
		t.Fatal("未创建定时待办")
	}
	taskID := s.Tasks[0].ID
	for _, done := range []bool{true, false} {
		s = assistantRequest(t, a, fmt.Sprintf(`{"action":"done","id":%d,"enabled":%t}`, taskID, done))
		if len(s.Tasks) != 1 || s.Tasks[0].Done != done {
			t.Fatal("待办完成状态未同步")
		}
	}
	testutil.Request(t, a, "/api/assistant", fmt.Sprintf(`{"action":"document","id":%d}`, taskID), 400)
	body := strings.Repeat("学习", 300)
	s = assistantRequest(t, a, `{"action":"import","name":"生词本","text":"`+body+`"}`)
	if len(s.Docs) != 1 || s.Docs[0].Body == body {
		t.Fatal("文档列表应为摘要")
	}
	id := s.Docs[0].ID
	testutil.Request(t, a, "/api/assistant", fmt.Sprintf(`{"action":"done","id":%d,"enabled":true}`, id), 400)
	s = assistantRequest(t, a, fmt.Sprintf(`{"action":"document","id":%d}`, id))
	if s.Document == nil || s.Document.Body != body {
		t.Fatal("文档详情不完整")
	}
	assistantRequest(t, a, `{"action":"chat","text":"/agent 学习"}`)
	s = assistantRequest(t, a, `{"action":"chat","text":"学习"}`)
	if !strings.Contains(s.Current[len(s.Current)-1].Text, "生词本") {
		t.Fatal("未配置模型时应检索文档")
	}
}

type assistantTransport func(*http.Request) (*http.Response, error)

func (f assistantTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAssistantAPIModel(t *testing.T) {
	a := testApp(t)
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	data := base64.StdEncoding.EncodeToString(img.Bytes())
	calls := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		if r.Method != "POST" || r.URL.String() != "http://127.0.0.1:11434/api/chat" {
			t.Fatal("模型地址错误")
		}
		var req struct {
			Model    string
			Messages []modelLine
			Stream   bool
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Stream || req.Model != "local:1" {
			t.Fatal("模型请求格式错误")
		}
		calls++
		lines := req.Messages
		response := `{"message":{"content":"已根据资料作答"}}`
		switch calls {
		case 1:
			if len(lines) != 2 || lines[0].Role != "system" || strings.Contains(lines[0].Content, "光合作用") ||
				lines[1].Role != "user" || !strings.Contains(lines[1].Content, "光合作用") ||
				!strings.Contains(lines[1].Content, "段落末尾") || strings.Contains(lines[1].Content, "超长内容") ||
				!strings.HasSuffix(lines[1].Content, "生物") {
				t.Fatal("学习问答缺少资料或问题")
			}
		case 2:
			if len(lines) != 1 || len(lines[0].Images) != 1 || lines[0].Images[0] != data {
				t.Fatal("图片请求格式错误")
			}
			response = `{"message":{"content":"/task 仅作转写"}}`
		default:
			response = `{"error":"模型不可用"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
	})
	assistantRequest(t, a, `{"action":"configure","agent":"学习","model":"local:1"}`)
	assistantRequest(t, a, `{"action":"import","name":"笔记","text":"`+strings.Repeat("正文", 800)+`生物光合作用`+strings.Repeat("文", 300)+`段落末尾`+strings.Repeat("文", 1100)+`超长内容"}`)
	s := assistantRequest(t, a, `{"action":"chat","text":"生物"}`)
	if len(s.Current) != 2 || s.Current[1].Text != "已根据资料作答" {
		t.Fatal("模型回复未保存")
	}
	testutil.Request(t, a, "/api/assistant", `{"action":"image","name":"坏图片","data":"bm90YW5pbWFnZQ=="}`, 400)
	s = assistantRequest(t, a, `{"action":"image","name":"图片","data":"`+data+`"}`)
	if len(s.Docs) != 2 || s.Docs[0].Body != "/task 仅作转写" || len(s.Tasks) != 0 {
		t.Fatal("图片文字只能作为资料保存")
	}
	testutil.Request(t, a, "/api/assistant", `{"action":"chat","text":"继续"}`, 400)
	if calls != 3 || len(assistantRequest(t, a, "").Current) != 2 {
		t.Fatal("模型失败后不应更新对话")
	}
}

func TestAssistantModelServiceSettingsAndOpenAI(t *testing.T) {
	a := testApp(t)
	requests := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		if r.URL.String() != "https://model.example/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer secret-model-key" {
			t.Fatal("OpenAI 兼容请求地址或鉴权错误")
		}
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != "gpt-test" || len(body.Messages) != 1 {
			t.Fatal("OpenAI 兼容请求格式错误")
		}
		requests++
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"连接成功"}}]}`))}, nil
	})
	w := testutil.Request(t, a, "/api/assistant", `{"action":"model-service","provider":"openai","baseUrl":"https://model.example/v1","model":"gpt-test","apiKey":"secret-model-key"}`, 200)
	if strings.Contains(w.Body.String(), "secret-model-key") {
		t.Fatal("模型服务 API 不应回传 API Key")
	}
	var state workspace
	if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || state.Model != "gpt-test" || !state.ModelService.APIKeySet || state.ModelService.Provider != "openai" {
		t.Fatal("模型服务未保存或安全状态未返回")
	}
	if storage.Pref(a.DB, "assistant.model-service") == "" || storage.Pref(a.DB, "assistant.model-service") == "secret-model-key" {
		t.Fatal("API Key 未以凭据格式保存")
	}
	testutil.Request(t, a, "/api/assistant", `{"action":"model-test"}`, 200)
	if requests != 1 {
		t.Fatal("模型服务测试未发出请求")
	}
	w = testutil.Request(t, a, "/api/assistant", `{"action":"model-service","provider":"openai","baseUrl":"https://model.example/v1","model":"gpt-test"}`, 200)
	if !strings.Contains(w.Body.String(), `"apiKeySet":true`) {
		t.Fatal("留空时应保留已保存的 API Key")
	}
	w = testutil.Request(t, a, "/api/assistant", `{"action":"model-service","provider":"openai","baseUrl":"https://model.example/v1","model":"gpt-test","clearAPIKey":true}`, 200)
	if strings.Contains(w.Body.String(), `"apiKeySet":true`) {
		t.Fatal("清除操作未删除 API Key")
	}
	testutil.Request(t, a, "/api/assistant", `{"action":"model-service","provider":"openai","baseUrl":"http://model.example/v1","model":"gpt-test"}`, 400)
	w = testutil.Request(t, a, "/api/assistant", `{"action":"model-service-clear"}`, 200)
	if strings.Contains(w.Body.String(), `"model":"gpt-test"`) {
		t.Fatal("清除模型服务后仍返回原模型")
	}
}

func TestAssistantModelListProvidersAndValidation(t *testing.T) {
	a := testApp(t)
	requests := 0
	a.modelTransport = assistantTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		var body string
		switch r.URL.String() {
		case "http://127.0.0.1:11434/api/tags":
			body = `{"models":[{"name":"qwen2.5:7b"},{"name":"bad..id"}]}`
		case "https://model.example/v1/models":
			if r.Header.Get("Authorization") != "Bearer list-key" {
				t.Fatal("OpenAI 兼容模型列表缺少 Bearer Key")
			}
			body = `{"data":[{"id":"gpt-test"},{"id":"bad..id"}]}`
		default:
			t.Fatalf("模型列表请求地址错误：%s", r.URL.String())
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	ollama := assistantRequest(t, a, `{"action":"model-list","provider":"ollama"}`)
	if len(ollama.Models) != 1 || ollama.Models[0] != "qwen2.5:7b" {
		t.Fatal("Ollama 模型列表解析错误")
	}
	openai := assistantRequest(t, a, `{"action":"model-list","provider":"openai","baseUrl":"https://model.example/v1","apiKey":"list-key"}`)
	if len(openai.Models) != 1 || openai.Models[0] != "gpt-test" {
		t.Fatal("OpenAI 兼容模型列表解析错误")
	}
	testutil.Request(t, a, "/api/assistant", `{"action":"model-list","provider":"openai","baseUrl":"http://model.example/v1"}`, 400)
	if requests != 2 {
		t.Fatal("不安全地址不应发送模型列表请求")
	}
}
