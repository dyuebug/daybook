package modelapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEndpointAndKeyProtection(t *testing.T) {
	for _, addr := range []string{"http://127.0.0.1:1000", "http://[::1]/v1", "https://localhost"} {
		if !ValidEndpoint(addr) || !IsLocal(addr) {
			t.Errorf("expected local endpoint %q", addr)
		}
	}
	for _, addr := range []string{"https://server.example/v1", "https://localhost.example"} {
		if !ValidEndpoint(addr) || IsLocal(addr) {
			t.Errorf("expected remote endpoint %q", addr)
		}
	}
	for _, addr := range []string{"", "file:///tmp", "http://private.example", "http://localhost.example", "https://key@server.example", "http://127.0.0.1:99999", "https://example.test/?secret", "https://example.test/#secret"} {
		if ValidEndpoint(addr) {
			t.Errorf("accepted %q", addr)
		}
	}
	c := Connection{Provider: "openai", BaseURL: "https://one.example/v1", APIKey: "mock-only"}
	if c.KeyFor(c.Provider, c.BaseURL) != c.APIKey || c.KeyFor("ollama", c.BaseURL) != "" || c.KeyFor(c.Provider, "https://two.example/v1") != "" {
		t.Fatal("unsafe credential reuse")
	}
}

func mockConfig(server string, provider string, stream bool) Config {
	temp := 0.0
	return Config{Provider: provider, BaseURL: server, Model: "demo:1", APIKey: "mock-only", MaxTokens: 32, ContextLimit: 2048, Temperature: &temp, Stream: stream, Timeout: 3 * time.Second}
}

var prompt = []Message{{Role: "user", Content: "test"}}

func TestProtocols(t *testing.T) {
	for _, tc := range []struct {
		name, provider, path, body string
		stream                     bool
	}{
		{"chat", "ollama", "/api/chat", `{"message":{"content":" 你好"},"done":true,"prompt_eval_count":2,"eval_count":3}`, false},
		{"completion", "openai", "/chat/completions", `{"choices":[{"message":{"content":" 你好"}}],"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5}}`, false},
		{"ndjson", "ollama", "/api/chat", `{"message":{"content":" 你"},"done":false}
{"message":{"content":"好"},"done":false}
{"message":{},"done":true,"prompt_eval_count":2,"eval_count":3}
`, true},
		{"sse", "openai", "/chat/completions", `:ping

data: {"choices":[{"delta":{"role":"assistant"}}]}

data: {"choices":[{"delta":{"content":" 你"}}]}

data: {"choices":[{"delta":{"content":"好"}}]}

data: {"choices":[{"delta":{},"finish_reason":"stop"}]}

data: {"choices":[],"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5}}

data: [DONE]

`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload map[string]any
				if r.Method != "POST" || r.URL.Path != tc.path || r.Header.Get("Authorization") != "Bearer mock-only" ||
					json.NewDecoder(r.Body).Decode(&payload) != nil || payload["model"] != "demo:1" || payload["stream"] != tc.stream {
					t.Error("request mismatch")
				}
				if tc.provider == "ollama" {
					opts, _ := payload["options"].(map[string]any)
					if opts["num_predict"] != 32.0 || opts["num_ctx"] != 2048.0 || opts["temperature"] != 0.0 {
						t.Error("bad Ollama options")
					}
				} else if payload["max_tokens"] != 32.0 || payload["temperature"] != 0.0 || (payload["stream_options"] != nil) != tc.stream {
					t.Error("bad OpenAI options")
				}
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			var deltas []string
			result, err := Generate(t.Context(), nil, mockConfig(server.URL, tc.provider, tc.stream), prompt, func(delta string) error {
				deltas = append(deltas, delta)
				return nil
			})
			if err != nil || result.Text != " 你好" || result.Usage == nil || *result.Usage != (Usage{2, 3, 5}) {
				t.Fatalf("result %#v err %v", result, err)
			}
			if tc.stream && strings.Join(deltas, "|") != " 你|好" || !tc.stream && len(deltas) > 0 {
				t.Fatalf("bad deltas %#v", deltas)
			}
		})
	}
}

func expectCode(t *testing.T, err error, code string) {
	t.Helper()
	var modelErr *Error
	if !errors.As(err, &modelErr) || modelErr.Code != code || strings.Contains(err.Error(), "mock-only") {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func TestFailureAndRedaction(t *testing.T) {
	for _, tc := range []struct {
		name, provider, body, code string
		status                     int
		stream                     bool
	}{
		{"auth", "openai", "mock-only", "MODEL_AUTH", 401, false},
		{"rate", "ollama", "mock-only", "MODEL_RATE_LIMIT", 429, false},
		{"server", "ollama", "mock-only", "MODEL_UNAVAILABLE", 503, false},
		{"redirect", "openai", "mock-only", "MODEL_UNAVAILABLE", 307, false},
		{"missing-done", "openai", `data: {"choices":[{"delta":{"content":"partial"}}]}`, "MODEL_INCOMPLETE", 200, true},
		{"missing-done-ndjson", "ollama", `{"message":{"content":"partial"},"done":false}`, "MODEL_INCOMPLETE", 200, true},
		{"partial", "ollama", `{"message":{"content":"partial"},"done":false}`, "MODEL_INCOMPLETE", 200, false},
		{"malformed", "openai", `{"choices":[{"message":{"content":`, "MODEL_INCOMPLETE", 200, false},
		{"rejected", "ollama", `{"error":"mock-only"}`, "MODEL_INCOMPLETE", 200, true},
		{"empty", "openai", "data: [DONE]\n\n", "MODEL_INCOMPLETE", 200, true},
		{"truncated", "openai", `{"choices":[{"finish_reason":"length","message":{"content":"partial"}}]}`, "MODEL_OUTPUT_LIMIT", 200, false},
		{"large", "ollama", `{"message":{"content":"` + strings.Repeat("x", maxTextBytes+1) + `"},"done":true}`, "MODEL_OUTPUT_LIMIT", 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/new" {
					t.Error("followed redirect")
				}
				w.Header().Set("Location", "/new")
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer server.Close()
			result, err := Generate(t.Context(), nil, mockConfig(server.URL, tc.provider, tc.stream), prompt, nil)
			expectCode(t, err, tc.code)
			if result != (Result{}) {
				t.Fatal("partial result")
			}
		})
	}
}

func TestInterrupt(t *testing.T) {
	for _, code := range []string{"MODEL_CANCELED", "MODEL_TIMEOUT", "MODEL_NETWORK"} {
		t.Run(code, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\n")
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
					t.Error("request still running")
				}
			}))
			defer server.Close()
			cfg := mockConfig(server.URL, "openai", true)
			if code == "MODEL_TIMEOUT" {
				cfg.Timeout = 150 * time.Millisecond
			}
			if code == "MODEL_NETWORK" {
				server.Close()
			}
			_, err := Generate(ctx, nil, cfg, prompt, func(s string) error {
				if code == "MODEL_CANCELED" {
					cancel()
				}
				return nil
			})
			expectCode(t, err, code)
		})
	}
}
