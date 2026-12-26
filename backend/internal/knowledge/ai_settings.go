package knowledge

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"daybook/backend/internal/credentials"
	"daybook/backend/internal/modelapi"
)

const aiPreference = "knowledge.ai.v1"

// 只将 aiModel 和密钥存在标志投影给浏览器。存储结构不直接进入 HTTP 响应。
type aiModel struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Provider       string  `json:"provider"`
	BaseURL        string  `json:"baseUrl"`
	Model          string  `json:"model"`
	MaxTokens      int     `json:"maxTokens"`
	ContextLimit   int     `json:"contextLimit"`
	Temperature    float64 `json:"temperature"`
	TimeoutSeconds int     `json:"timeoutSeconds"`
	Stream         bool    `json:"stream"`
}

type aiProfile struct {
	aiModel
	APIKey string `json:"apiKey,omitempty"`
}

type aiSettings struct {
	Revision  int64       `json:"revision"`
	Enabled   bool        `json:"enabled"`
	DefaultID string      `json:"defaultId"`
	Models    []aiProfile `json:"models"`
}

type aiChange struct {
	Revision   int64
	Action, ID string
	Enabled    *bool
	Model      struct {
		aiProfile
		ClearAPIKey bool
	}
}

type aiModelView struct {
	aiModel
	Local     bool `json:"local"`
	APIKeySet bool `json:"apiKeySet"`
}

func (m aiModel) local() bool {
	// 与项目助手的本地模型筛选一致。回环服务也可能代为调用云模型。
	return modelapi.IsLocal(m.BaseURL) && !strings.Contains(strings.ToLower(m.Model), "cloud")
}

func (m aiProfile) view() aiModelView {
	return aiModelView{m.aiModel, m.local(), m.APIKey != ""}
}

func (m aiProfile) valid() bool {
	return validTitle(m.Name) && utf8.RuneCountInString(m.Name) <= 60 &&
		(m.Provider == "openai" || m.Provider == "ollama") &&
		modelapi.ValidEndpoint(m.BaseURL) && modelapi.ValidModelID(m.Model) &&
		len(m.APIKey) <= 2048 && !strings.ContainsAny(m.APIKey, "\r\n\x00") &&
		m.MaxTokens >= 1 && m.MaxTokens <= 65536 &&
		m.ContextLimit >= 64 && m.ContextLimit <= 1048576 && m.MaxTokens+16 < m.ContextLimit &&
		m.TimeoutSeconds >= 1 && m.TimeoutSeconds <= 300 && m.Temperature >= 0 && m.Temperature <= 2
}

func loadAI(tx *sql.Tx) (aiSettings, error) {
	var s aiSettings
	var raw string
	err := tx.QueryRow("SELECT value FROM prefs WHERE key=?", aiPreference).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if credentials.Decode(raw, &s) != nil || s.Revision < 1 {
		return aiSettings{}, aiError(500, "AI_SETTINGS", "无法读取 AI 设置，请检查系统账户和凭据")
	}
	return s, nil
}

// 仅在用户明确导入时复制助手配置，之后修改任一方都不会改变另一方的发送目标。
func assistantProfile(tx *sql.Tx) *aiProfile {
	var raw string
	var c modelapi.Connection
	if tx.QueryRow("SELECT value FROM prefs WHERE key='assistant.model-service'").Scan(&raw) != nil ||
		credentials.Decode(raw, &c) != nil {
		return nil
	}
	// 旧助手仅对 OpenAI 兼容服务发送凭据，不继承 Ollama 配置里可能残留的密钥。
	if c.Provider != "openai" {
		c.APIKey = ""
	}
	m := aiProfile{aiModel: aiModel{Name: "项目助手", Provider: c.Provider, BaseURL: c.BaseURL, Model: c.Model,
		MaxTokens: 1200, ContextLimit: 8192, Temperature: 0.7, TimeoutSeconds: 85}, APIKey: c.APIKey}
	if !m.valid() {
		return nil
	}
	return &m
}

func (s aiSettings) index(id string) int {
	return slices.IndexFunc(s.Models, func(m aiProfile) bool { return m.ID == id })
}

var errAIChanged = aiError(409, "AI_SETTINGS_CHANGED", "模型配置已变化，请重新加载设置后再操作")

func (s *aiSettings) save(m aiProfile, clear bool) error {
	m.Name = strings.TrimSpace(m.Name)
	m.Model = strings.TrimSpace(m.Model)
	m.BaseURL = strings.TrimRight(strings.TrimSpace(m.BaseURL), "/")
	m.APIKey = strings.TrimSpace(m.APIKey)
	if !m.valid() || (clear && m.APIKey != "") {
		return aiError(400, "AI_CONFIG", "请检查名称、协议、HTTPS 或本机地址、模型名称、密钥和参数范围")
	}
	if m.ID == "" {
		if len(s.Models) >= 32 {
			return aiError(400, "AI_LIMIT", "最多保存 32 个模型配置")
		}
		m.ID = rand.Text()
		s.Models = append(s.Models, m)
		if s.DefaultID == "" {
			s.DefaultID = m.ID
		}
		return nil
	}
	i := s.index(m.ID)
	if i < 0 {
		return errAIChanged
	}
	previous := s.Models[i]
	if m.APIKey == "" && !clear && previous.APIKey != "" {
		if m.BaseURL != previous.BaseURL || m.Provider != previous.Provider {
			return aiError(400, "AI_KEY_REQUIRED", "更换地址或协议时请重新输入密钥或明确清除旧密钥")
		}
		m.APIKey = previous.APIKey
	}
	s.Models[i] = m
	return nil
}

func (s *aiSettings) apply(p aiChange, assistant *aiProfile) error {
	if p.Revision != s.Revision {
		return errAIChanged
	}
	switch p.Action {
	case "enable":
		if p.Enabled == nil || (*p.Enabled && len(s.Models) == 0) {
			return aiError(400, "AI_CONFIG", "请先保存模型配置")
		}
		s.Enabled = *p.Enabled
	case "save":
		return s.save(p.Model.aiProfile, p.Model.ClearAPIKey)
	case "import":
		if assistant == nil {
			return aiError(400, "AI_CONFIG", "没有可复用的助手模型配置")
		}
		return s.save(*assistant, false)
	case "default", "delete":
		i := s.index(p.ID)
		if i < 0 {
			return errAIChanged
		}
		if p.Action == "default" {
			s.DefaultID = p.ID
			return nil
		}
		s.Models = slices.Delete(s.Models, i, i+1)
		if s.DefaultID == p.ID {
			// 不把后续默认请求自动转交另一个服务。
			s.Enabled = false
			s.DefaultID = ""
			if len(s.Models) > 0 {
				s.DefaultID = s.Models[0].ID
			}
		}
	default:
		return errInput
	}
	return nil
}

func aiSettingsOperation(change *aiChange) operation {
	return func(tx *sql.Tx) (any, error) {
		s, err := loadAI(tx)
		if err != nil {
			return nil, err
		}
		a := assistantProfile(tx)
		if change != nil {
			if err = s.apply(*change, a); err != nil {
				return nil, err
			}
			s.Revision++
			raw, err := credentials.Encode(s)
			if err != nil {
				return nil, aiError(500, "AI_SETTINGS", "无法保护 AI 配置")
			}
			if _, err = tx.Exec("INSERT OR REPLACE INTO prefs(key,value) VALUES(?,?)", aiPreference, raw); err != nil {
				return nil, err
			}
		}
		models := make([]aiModelView, len(s.Models))
		for i, m := range s.Models {
			models[i] = m.view()
		}
		var assistant *aiModelView
		if a != nil {
			v := a.view()
			assistant = &v
		}
		return map[string]any{"enabled": s.Enabled, "revision": s.Revision, "defaultId": s.DefaultID, "models": models, "assistant": assistant}, nil
	}
}
