package assistant

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/modelapi"
)

type modelRoute struct {
	ModelID    string `json:"modelId"`
	FallbackID string `json:"fallbackId"`
}

var errModelRoute = errors.New("请检查场景模型，备用模型须与主模型使用相同的服务类型、地址、凭据及发送范围")

func (s *modelSet) validateRoutes(confirm bool) error {
	for scene, route := range s.Routes {
		switch scene {
		case "agent", "chat", "image":
		default:
			return errModelRoute
		}
		m := s.find(route.ModelID)
		if m == nil || !m.valid() {
			return errModelRoute
		}
		if !confirm && !m.local() {
			return errModelRemote
		}
		if route.FallbackID == "" {
			continue
		}
		b := s.find(route.FallbackID)
		if b == nil || !b.valid() || b.ID == m.ID || b.Provider != m.Provider ||
			b.BaseURL != m.BaseURL || b.APIKey != m.APIKey || b.local() != m.local() {
			return errModelRoute
		}
	}
	return nil
}

// ContainsModelSecret 用于接收消息时拦截误粘贴的模型凭据。只返回命中状态。
func (a *Service) ContainsModelSecret(text string) (bool, error) {
	set, err := readModels(a.DB, "")
	if err != nil {
		return false, err
	}
	return set.containsSecret(text), nil
}

// 一些本机兼容服务用短占位符作为密钥，按单独值匹配，避免阻断普通输入。
func inputContainsSecret(text, key string) bool {
	if key == "" {
		return false
	}
	separator := func(r rune) bool { return !unicode.Is(unicode.Latin, r) && !unicode.IsDigit(r) }
	if len(key) >= 8 || strings.IndexFunc(key, separator) >= 0 {
		return containsCredential(text, key)
	}
	if !strings.Contains(text, key) {
		return false
	}
	for _, word := range strings.FieldsFunc(text, separator) {
		if word == key {
			return true
		}
	}
	return false
}

func (s *modelSet) containsSecret(text string) bool {
	if inputContainsSecret(text, s.APIKey) {
		return true
	}
	for _, m := range s.Others {
		if inputContainsSecret(text, m.APIKey) {
			return true
		}
	}
	return false
}

// IsLedgerInput 复用原助手的记账识别，不将既有财务记录拼入中枢上下文。
func IsLedgerInput(text string) bool { return ledgerMessage(text) }

// AllowAgentInput 在构造提示前检查本轮输入，用户选择模型不能替代账本授权。
func (a *Service) AllowAgentInput(text string) bool {
	return !IsLedgerInput(text) || finance.AllowAgentModel(a.DB)
}

// PlanAgent 只发送调用方构造的结构化请求，不附带旧助手会话、文档或任务。
func (a *Service) PlanAgent(ctx context.Context, modelID, prompt string, revision int64) (string, error) {
	if strings.TrimSpace(prompt) == "" {
		return "", errModelConfig
	}
	answer, err := a.askScene(ctx, "agent", modelID, "", &revision, []modelLine{{Role: "user", Content: prompt}})
	if err != nil {
		return "", err
	}
	current, err := readModels(a.DB, "")
	if err != nil || current.Revision != revision || current.Disabled {
		return "", errModelsChanged
	}
	if current.containsSecret(answer) {
		return "", errors.New("模型返回了敏感内容，已拒绝本次响应")
	}
	return answer, nil
}

func (a *Service) askScene(ctx context.Context, scene, id, legacy string, expected *int64, lines []modelLine) (string, error) {
	if expected == nil && !modelapi.ValidModelID(legacy) {
		return "", errors.New("请先在设置中配置 Agent 助手模型服务")
	}
	set, err := readModels(a.DB, legacy)
	if err != nil {
		return "", err
	}
	if expected != nil && *expected != set.Revision {
		return "", errModelsChanged
	}
	if set.Disabled || set.ID == "" {
		return "", errors.New("助手模型服务已关闭或尚未配置")
	}
	if scene == "agent" && set.containsSecret(lines[0].Content) {
		return "", errors.New("请勿发送模型凭据")
	}
	if err = set.validateRoutes(true); err != nil {
		return "", err
	}
	route := set.Routes[scene]
	if id != "" {
		// 显式选择模型时不切换到任何其他配置。
		route = modelRoute{ModelID: id}
	}
	if route.ModelID == "" {
		route.ModelID = set.ID
	}
	primary := set.find(route.ModelID)
	if primary == nil {
		return "", errModelsChanged
	}
	ctx, cancel := context.WithTimeout(ctx, 95*time.Second)
	defer cancel()
	answer, err := a.generateScene(ctx, scene, *primary, set.Revision, lines)
	if err == nil || route.FallbackID == "" || ctx.Err() != nil || !canRetryModel(err) {
		return answer, err
	}
	// 已发生取消或配置变更时，停止发送，避免扩大授权范围。
	current, readErr := readModels(a.DB, legacy)
	if readErr != nil || current.Revision != set.Revision || current.Disabled {
		return "", errModelsChanged
	}
	return a.generateScene(ctx, scene, *set.find(route.FallbackID), set.Revision, lines)
}

func canRetryModel(err error) bool {
	var upstream *modelapi.Error
	if errors.As(err, &upstream) {
		switch upstream.Code {
		case "MODEL_NETWORK", "MODEL_UNAVAILABLE", "MODEL_TIMEOUT", "MODEL_RATE_LIMIT":
			return true
		}
	}
	return false
}

func (a *Service) generateScene(ctx context.Context, scene string, profile modelProfile, revision int64, lines []modelLine) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	c := profile.config()
	if revision == 0 {
		c.ContextLimit = 0
	} else {
		budget := c.ContextLimit - c.MaxTokens
		for _, line := range lines {
			budget -= len(line.Content) + 16
		}
		if budget < 0 {
			return "", errors.New("消息和参考资料超出模型上下文，请缩短消息或调整上下文限制")
		}
	}
	result, err := modelapi.Generate(ctx, a.modelTransport, c, lines, nil)
	if err == nil && containsCredential(result.Text, c.APIKey) {
		err = errors.New("模型返回了敏感内容，已拒绝本次响应")
	}
	a.recordModelUsage(profile.ID, scene, result.Usage, err)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(result.Text), nil
}
