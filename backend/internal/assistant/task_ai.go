package assistant

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"daybook/backend/internal/modelapi"
)

// 预览和生成共享同一配置读取逻辑。只展示主机，避免暴露路径中的凭据。
func (a *Service) taskAIProfile() (modelSet, string, error) {
	set, err := readModels(a.DB, "")
	switch {
	case err != nil:
		return modelSet{}, "", err
	case set.Disabled:
		return modelSet{}, "", errors.New("助手模型服务已关闭，请在模型设置中启用")
	case set.ID == "":
		return modelSet{}, "", errors.New("尚未配置模型，请先在模型设置中添加默认模型")
	case !set.valid():
		return modelSet{}, "", errModelConfig
	}
	endpoint, err := url.Parse(set.BaseURL)
	if err != nil {
		return modelSet{}, "", errModelConfig
	}
	label := fmt.Sprintf("%s · %s · %s://%s · v%d", set.Provider, set.Model, endpoint.Scheme, endpoint.Host, set.Revision)
	return set, label, nil
}

// TaskAIModel 返回用户确认发送时所需的目标摘要。
func (a *Service) TaskAIModel() (string, error) {
	_, label, err := a.taskAIProfile()
	return label, err
}

// TaskAIGenerate 只使用已核对的配置快照，不附加助手历史、文档或其他任务。
func (a *Service) TaskAIGenerate(ctx context.Context, expectedModel, system, data string) (string, error) {
	set, label, err := a.taskAIProfile()
	if err != nil {
		return "", err
	}
	if label != expectedModel {
		return "", errModelsChanged
	}
	if strings.TrimSpace(system) == "" || strings.TrimSpace(data) == "" {
		return "", errors.New("缺少待分析内容")
	}
	c := set.config()
	if set.Revision == 0 {
		c.ContextLimit = 0 // 与旧版助手一致，由服务端决定上下文窗口。
	} else if len(system)+len(data)+32 > c.ContextLimit-c.MaxTokens {
		return "", errors.New("待办内容超出模型上下文，请缩小发送范围或调整上下文限制")
	}
	lines := []modelLine{{Role: "system", Content: system}, {Role: "user", Content: data}}
	result, err := modelapi.Generate(ctx, a.modelTransport, c, lines, nil)
	if err != nil {
		return "", err
	}
	if c.APIKey != "" && strings.Contains(result.Text, c.APIKey) {
		return "", errors.New("模型返回了敏感内容，已拒绝本次响应")
	}
	return result.Text, nil
}
