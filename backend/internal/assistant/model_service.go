package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"daybook/backend/internal/credentials"
	"daybook/backend/internal/storage"
)

type modelServiceConfig struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"baseUrl"`
	Model    string `json:"model"`
	APIKey   string `json:"apiKey,omitempty"`
}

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
	if c.Model == "" || !validModelID(c.Model) || len(c.APIKey) > 2048 || !validModelEndpoint(c.BaseURL) {
		return false
	}
	return true
}

func validModelID(model string) bool {
	return modelName.MatchString(model) && !strings.Contains(model, "..")
}

func validModelEndpoint(raw string) bool {
	if len(raw) == 0 || len(raw) > 500 {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme != "http" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

func (a *Service) fetchModels(ctx context.Context, c modelServiceConfig) ([]string, error) {
	c.Provider = strings.TrimSpace(c.Provider)
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if c.Provider == "ollama" && c.BaseURL == "" {
		c.BaseURL = defaultOllamaURL
	}
	if c.Provider != "ollama" && c.Provider != "openai" || !validModelEndpoint(c.BaseURL) || len(c.APIKey) > 2048 {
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
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("模型服务拒绝了模型列表请求，请检查 API Key 和地址")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return nil, errors.New("模型列表读取失败")
	}
	var names []string
	if c.Provider == "openai" {
		var body struct {
			Data []struct{ ID string `json:"id"` } `json:"data"`
		}
		if json.Unmarshal(data, &body) != nil {
			return nil, errors.New("模型列表格式无效")
		}
		for _, item := range body.Data {
			if validModelID(item.ID) {
				names = append(names, item.ID)
			}
		}
	} else {
		var body struct {
			Models []struct{ Name string `json:"name"` } `json:"models"`
		}
		if json.Unmarshal(data, &body) != nil {
			return nil, errors.New("模型列表格式无效")
		}
		for _, item := range body.Models {
			if validModelID(item.Name) {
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
	c := modelServiceConfig{Provider: "ollama", BaseURL: defaultOllamaURL, Model: model}
	if raw := storage.Pref(a.DB, "assistant.model-service"); raw != "" {
		if err := credentials.Decode(raw, &c); err != nil || !validModelService(c) {
			return modelServiceConfig{}, errors.New("模型服务配置无效，请在设置中重新保存")
		}
	}
	return c, nil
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
	if c.APIKey == "__KEEP__" {
		previous, err := a.readModelService(c.Model)
		if err != nil {
			return err
		}
		c.APIKey = previous.APIKey
	}
	raw, err := credentials.Encode(c)
	if err != nil {
		return err
	}
	_, err = a.DB.Exec("INSERT OR REPLACE INTO prefs VALUES('assistant.model-service',?)", raw)
	return err
}

func (a *Service) modelService(model string) (modelServiceView, error) {
	c, err := a.readModelService(model)
	if err != nil {
		return modelServiceView{}, err
	}
	return modelServiceView{Provider: c.Provider, BaseURL: c.BaseURL, Model: c.Model, APIKeySet: c.APIKey != ""}, nil
}
