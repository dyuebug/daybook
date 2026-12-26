// Package modelapi 为助手和知识库提供共用的模型协议与请求边界。
package modelapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Connection struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"baseUrl"`
	Model    string `json:"model"`
	APIKey   string `json:"apiKey,omitempty"`
}

// KeyFor 只允许同一协议和服务地址沿用历史密钥。
func (c Connection) KeyFor(provider, baseURL string) string {
	if c.Provider == provider && c.BaseURL == baseURL {
		return c.APIKey
	}
	return ""
}

type Config struct {
	Provider, BaseURL, Model string
	APIKey                   string `json:"-"`
	MaxTokens, ContextLimit  int
	Temperature              *float64
	Timeout                  time.Duration
	Stream                   bool
}

type Message struct {
	Role    string   `json:"role"`
	Content string   `json:"content"`
	Images  []string `json:"images,omitempty"`
}

type Usage struct {
	PromptTokens     int `json:"promptTokens"`
	CompletionTokens int `json:"completionTokens"`
	TotalTokens      int `json:"totalTokens"`
}

type Result struct {
	Text  string `json:"text"`
	Usage *Usage `json:"usage,omitempty"`
}

// Error 只包含本地生成的提示，不透传 URL、上游错误正文和网络错误。
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

var (
	modelID       = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_./:-]{0,119}$`)
	errConfig     = &Error{400, "MODEL_CONFIG", "请检查服务类型、地址、模型和参数"}
	errIncomplete = &Error{502, "MODEL_INCOMPLETE", "模型响应无效或不完整，请重试"}
	errLimit      = &Error{502, "MODEL_OUTPUT_LIMIT", "模型输出达到上限，请调整输出长度或缩短输入"}
	errCanceled   = &Error{499, "MODEL_CANCELED", "已取消生成"}
)

func ValidModelID(model string) bool {
	return modelID.MatchString(model) && !strings.Contains(model, "..")
}

func IsLocal(baseURL string) bool {
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	host := u.Hostname()
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

func ValidEndpoint(raw string) bool {
	if raw == "" || len(raw) > 500 || strings.ContainsAny(raw, "?#\\ \t\r\n") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return false
		}
	}
	return u.Scheme == "https" || (u.Scheme == "http" && IsLocal(raw))
}

type Provider interface {
	Request(Config, []Message) (path string, payload any, err error)
	Read(io.Reader, bool, func(string) error) (*Usage, error)
}

func responseError(status int) error {
	switch status {
	case 401, 403:
		return &Error{502, "MODEL_AUTH", "模型服务认证失败，请检查 API Key 和权限"}
	case 429:
		return &Error{429, "MODEL_RATE_LIMIT", "模型服务已限流，请稍后重试"}
	case 400, 404, 422:
		return errConfig
	default:
		return &Error{502, "MODEL_UNAVAILABLE", "模型服务不可用，请检查服务状态和地址"}
	}
}

func requestError(ctx context.Context, err error) error {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return errCanceled
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &Error{504, "MODEL_TIMEOUT", "模型响应超时，请稍后重试"}
	case err != nil:
		return &Error{502, "MODEL_NETWORK", "模型服务未响应，请检查地址、凭据和网络后重试"}
	default:
		return nil
	}
}

const (
	maxResponseBytes = 16 << 20
	maxTextBytes     = 1 << 20
)

// Generate 不保存请求内容。emit 仅处理流式增量，返回错误会停止读取上游。
func Generate(ctx context.Context, transport http.RoundTripper, c Config, messages []Message, emit func(string) error) (Result, error) {
	var provider Provider
	switch c.Provider {
	case "openai":
		provider = openAI{}
	case "ollama":
		provider = ollama{}
	default:
		return Result{}, errConfig
	}
	if !ValidEndpoint(c.BaseURL) || !ValidModelID(c.Model) || c.Timeout <= 0 || c.MaxTokens <= 0 || len(messages) == 0 ||
		len(c.APIKey) > 2048 || strings.ContainsAny(c.APIKey, "\r\n") {
		return Result{}, errConfig
	}
	path, payload, err := provider.Request(c, messages)
	if err != nil {
		return Result{}, err
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Result{}, errConfig
	}
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return Result{}, errConfig
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, requestError(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Result{}, responseError(resp.StatusCode)
	}
	var text strings.Builder
	accept := func(delta string) error {
		if err := requestError(ctx, nil); err != nil {
			return err
		}
		if delta == "" {
			return nil
		}
		if len(delta) > maxTextBytes-text.Len() {
			return errLimit
		}
		if c.Stream && emit != nil && emit(delta) != nil {
			return errCanceled
		}
		text.WriteString(delta)
		return nil
	}
	usage, err := provider.Read(io.LimitReader(resp.Body, maxResponseBytes), c.Stream, accept)
	if cause := requestError(ctx, nil); cause != nil {
		return Result{}, cause
	}
	if err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(text.String()) == "" {
		return Result{}, errIncomplete
	}
	return Result{Text: text.String(), Usage: usage}, nil
}
