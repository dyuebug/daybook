package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"daybook/backend/internal/modelapi"
)

type modelServiceConfig = modelapi.Connection

type modelServiceView struct {
	Provider  string `json:"provider"`
	BaseURL   string `json:"baseUrl"`
	Model     string `json:"model"`
	APIKeySet bool   `json:"apiKeySet"`
}

const defaultOllamaURL = "http://127.0.0.1:11434"

func validModelService(c modelServiceConfig) bool {
	if c.Provider != "ollama" && c.Provider != "openai" {
		return false
	}
	return modelapi.ValidModelID(c.Model) && len(c.APIKey) <= 2048 && modelapi.ValidEndpoint(c.BaseURL)
}

func (a *Service) fetchModels(ctx context.Context, c modelServiceConfig) ([]string, error) {
	c.Provider = strings.TrimSpace(c.Provider)
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if c.Provider == "ollama" && c.BaseURL == "" {
		c.BaseURL = defaultOllamaURL
	}
	if c.Provider != "ollama" && c.Provider != "openai" || !modelapi.ValidEndpoint(c.BaseURL) || len(c.APIKey) > 2048 {
		return nil, errors.New("请检查服务类型、地址和 API Key")
	}
	endpoint := c.BaseURL + "/api/tags"
	if c.Provider == "openai" {
		endpoint = c.BaseURL + "/models"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if c.APIKey != "" && c.Provider == "openai" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	client := http.Client{Transport: a.modelTransport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("模型服务未响应，请检查地址、凭据和网络后重试")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401, 403:
		return nil, errors.New("模型列表认证失败，请检查 API Key 和权限")
	case 429:
		return nil, errors.New("获取模型列表过于频繁，请稍后重试")
	case http.StatusOK:
	default:
		return nil, errors.New("模型服务拒绝了模型列表请求，请检查 API Key 和地址")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return nil, errors.New("模型列表读取失败")
	}
	var names []string
	if c.Provider == "openai" {
		var body struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.Unmarshal(data, &body) != nil {
			return nil, errors.New("模型列表格式无效")
		}
		for _, item := range body.Data {
			if modelapi.ValidModelID(item.ID) && !containsCredential(item.ID, c.APIKey) {
				names = append(names, item.ID)
			}
		}
	} else {
		var body struct {
			Models []struct {
				Name string `json:"name"`
			} `json:"models"`
		}
		if json.Unmarshal(data, &body) != nil {
			return nil, errors.New("模型列表格式无效")
		}
		for _, item := range body.Models {
			if modelapi.ValidModelID(item.Name) && !containsCredential(item.Name, c.APIKey) {
				names = append(names, item.Name)
			}
		}
	}
	if len(names) == 0 {
		return nil, errors.New("模型服务没有返回可用模型")
	}
	return names, nil
}

func (a *Service) readModelService(model string) (modelServiceConfig, error) {
	set, err := readModels(a.DB, model)
	if err != nil {
		return modelServiceConfig{}, err
	}
	if set.Disabled || set.ID == "" {
		return modelServiceConfig{Provider: "ollama", BaseURL: defaultOllamaURL}, nil
	}
	return set.Connection, nil
}

func (a *Service) saveModelService(c modelServiceConfig) error {
	c.Provider = strings.TrimSpace(c.Provider)
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	c.Model = strings.TrimSpace(c.Model)
	if c.Provider == "ollama" && c.BaseURL == "" {
		c.BaseURL = defaultOllamaURL
	}
	if !validModelService(c) {
		return errors.New("请检查服务类型、HTTPS 或本机地址、模型名称和 API Key")
	}
	// 旧客户端仅编辑默认模型，不覆盖备用配置或已设置的高级参数。
	_, err := a.changeModels(context.Background(), func(set *modelSet) error {
		keep := c.APIKey == "__KEEP__"
		if keep {
			c.APIKey = ""
		}
		m := legacyProfile(c)
		if set.ID != "" {
			m.modelOptions = set.modelOptions
		} else {
			m.ID = ""
		}
		change := modelAction{Action: "save", Model: &modelEdit{modelProfile: m, ClearAPIKey: !keep && m.APIKey == ""}, ConfirmRemote: true}
		return set.apply(change)
	})
	return err
}

func (a *Service) modelService(model string) (modelServiceView, error) {
	c, err := a.readModelService(model)
	if err != nil {
		return modelServiceView{}, err
	}
	return modelServiceView{Provider: c.Provider, BaseURL: c.BaseURL, Model: c.Model, APIKeySet: c.APIKey != ""}, nil
}
