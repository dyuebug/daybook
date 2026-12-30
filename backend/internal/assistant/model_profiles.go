package assistant

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"daybook/backend/internal/credentials"
	"daybook/backend/internal/modelapi"
)

type modelOptions struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	MaxTokens      int      `json:"maxTokens"`
	ContextLimit   int      `json:"contextLimit"`
	Temperature    *float64 `json:"temperature"`
	TimeoutSeconds int      `json:"timeoutSeconds"`
	Stream         bool     `json:"stream"`
}

type modelProfile struct {
	modelapi.Connection
	modelOptions
}

// 默认连接仍保留在原凭据顶层，知识库的复制功能只读取这四个旧字段。
type modelSet struct {
	modelProfile
	Routes   map[string]modelRoute `json:"routes,omitempty"`
	Others   []modelProfile        `json:"others,omitempty"`
	Disabled bool                  `json:"disabled"`
	Revision int64                 `json:"revision"`
}

type modelEdit struct {
	modelProfile
	ClearAPIKey bool `json:"clearApiKey"`
}

type modelAction struct {
	Action, ID    string
	Routes        map[string]modelRoute
	Revision      int64
	Enabled       *bool
	ConfirmRemote bool
	Model         *modelEdit
}

var (
	errModelsChanged = errors.New("模型设置已变化，请刷新后重试")
	errModelConfig   = errors.New("请检查服务名称、地址、模型名称和高级参数")
	errModelRemote   = errors.New("请先确认远程服务地址和发送范围")
	errModelBusy     = errors.New("助手正在处理消息，请稍后再修改模型设置")
	errModelRead     = errors.New("无法读取模型配置，请检查当前账户和本机凭据")
	errModelWrite    = errors.New("模型配置保存失败，原设置未更改")
)

func legacyProfile(c modelServiceConfig) modelProfile {
	if c.Provider == "ollama" {
		c.APIKey = ""
	}
	return modelProfile{c, modelOptions{ID: "legacy", Name: c.Model[:min(60, len(c.Model))], MaxTokens: 1200, TimeoutSeconds: 85, ContextLimit: 32768}}
}

type modelReader interface {
	QueryRow(string, ...any) *sql.Row
}

func readModels(db modelReader, fallback string) (modelSet, error) {
	var raw string
	err := db.QueryRow("SELECT value FROM prefs WHERE key='assistant.model-service'").Scan(&raw)
	var set modelSet
	if errors.Is(err, sql.ErrNoRows) {
		// 最早的客户端只将本机 Ollama 模型名写入会话。
		if fallback == "" {
			if err = db.QueryRow("SELECT COALESCE((SELECT json_extract(value,'$.model') FROM prefs WHERE key='assistant'),'')").Scan(&fallback); err != nil || !validModel(fallback) {
				return modelSet{}, errModelRead
			}
		}
		if fallback != "" {
			set.modelProfile = legacyProfile(modelServiceConfig{Provider: "ollama", Model: fallback, BaseURL: defaultOllamaURL})
		}
		return set, nil
	}
	if err != nil || credentials.Decode(raw, &set) != nil {
		return modelSet{}, errModelRead
	}
	if set.Revision == 0 {
		set.modelProfile = legacyProfile(set.Connection)
	}
	if set.Model != "" && !validModelService(set.Connection) {
		return modelSet{}, errModelRead
	}
	if set.Model == "" && (!set.Disabled || len(set.Others) > 0) {
		return modelSet{}, errModelRead
	}
	return set, nil
}

func (m modelProfile) local() bool {
	return modelapi.IsLocal(m.BaseURL) && !strings.Contains(strings.ToLower(m.Model), "cloud")
}

func (m modelProfile) valid() bool {
	return m.Name != "" && utf8.RuneCountInString(m.Name) <= 60 && strings.IndexFunc(m.Name, unicode.IsControl) < 0 &&
		validModelService(m.Connection) && m.MaxTokens >= 1 && m.MaxTokens <= 65536 &&
		m.ContextLimit >= 64 && m.ContextLimit <= 1048576 && m.ContextLimit > m.MaxTokens+16 &&
		m.TimeoutSeconds >= 1 && m.TimeoutSeconds <= 90 && (m.Temperature == nil || *m.Temperature >= 0 && *m.Temperature <= 2)
}

func (s *modelSet) find(id string) *modelProfile {
	if id == "" {
		return nil
	}
	if s.ID == id {
		return &s.modelProfile
	}
	for i := range s.Others {
		if s.Others[i].ID == id {
			return &s.Others[i]
		}
	}
	return nil
}

func (s *modelSet) resolve(p modelAction) (modelProfile, error) {
	if p.Model == nil {
		if m := s.find(p.ID); m != nil {
			return *m, nil
		}
		return modelProfile{}, errModelsChanged
	}
	m := p.Model.modelProfile
	m.Provider = strings.TrimSpace(m.Provider)
	m.BaseURL = strings.TrimRight(strings.TrimSpace(m.BaseURL), "/")
	if m.Provider == "ollama" && m.BaseURL == "" {
		m.BaseURL = defaultOllamaURL
	}
	m.Name = strings.TrimSpace(m.Name)
	m.Model = strings.TrimSpace(m.Model)
	m.APIKey = strings.TrimSpace(m.APIKey)
	if p.ID != "" || len(m.APIKey) > 2048 || strings.ContainsAny(m.APIKey, "\r\n\x00") ||
		(m.APIKey != "" && (m.Provider != "openai" || p.Model.ClearAPIKey)) {
		return m, errors.New("请检查 API Key，Ollama 不使用该密钥")
	}
	if m.ID != "" {
		old := s.find(m.ID)
		if old == nil {
			return m, errModelsChanged
		}
		if m.APIKey == "" && !p.Model.ClearAPIKey && old.APIKey != "" {
			m.APIKey = old.KeyFor(m.Provider, m.BaseURL)
			if m.APIKey == "" {
				return m, errors.New("更换服务地址或类型时，请重新输入 API Key 或勾选清除已保存的 API Key")
			}
		}
	}
	if m.APIKey != "" && (inputContainsSecret(m.BaseURL, m.APIKey) || inputContainsSecret(m.Model, m.APIKey) || inputContainsSecret(m.Name, m.APIKey)) {
		return m, errors.New("请勿将 API Key 写入服务地址、模型名称或显示名")
	}
	if p.Action != "list" && !m.valid() {
		return m, errModelConfig
	}
	return m, nil
}

func (s *modelSet) apply(p modelAction) error {
	switch p.Action {
	case "routes":
		if p.Routes == nil || p.Model != nil || p.ID != "" || p.Enabled != nil {
			return errModelRoute
		}
		s.Routes = p.Routes
		return s.validateRoutes(p.ConfirmRemote)
	case "save":
		if p.Model == nil {
			return errModelConfig
		}
		m, err := s.resolve(p)
		if err != nil {
			return err
		}
		if !m.local() && !p.ConfirmRemote {
			return errModelRemote
		}
		if m.ID != "" {
			*s.find(m.ID) = m
			return s.validateRoutes(true)
		}
		if len(s.Others) >= 31 {
			return errors.New("最多保存 32 个模型配置")
		}
		m.ID = rand.Text()
		if s.ID == "" {
			s.modelProfile = m
			s.Disabled = false
		} else {
			s.Others = append(s.Others, m)
		}
	case "enable":
		if p.Enabled == nil || s.ID == "" {
			return errModelConfig
		}
		if *p.Enabled {
			if err := s.validateRoutes(p.ConfirmRemote); err != nil {
				return err
			}
		}
		if *p.Enabled && !s.local() && !p.ConfirmRemote {
			return errModelRemote
		}
		s.Disabled = !*p.Enabled
	case "default":
		m := s.find(p.ID)
		if m == nil {
			return errModelsChanged
		}
		if !m.local() && !p.ConfirmRemote {
			return errModelRemote
		}
		s.modelProfile, *m = *m, s.modelProfile
	case "delete":
		for _, route := range s.Routes {
			if p.ID != "" && (route.ModelID == p.ID || route.FallbackID == p.ID) {
				return errors.New("请先在场景设置中解除该模型的分配")
			}
		}
		if p.ID == "" || s.find(p.ID) == nil {
			return errModelsChanged
		}
		if p.ID == s.ID {
			s.Disabled = true
			s.modelProfile = modelProfile{}
			if len(s.Others) > 0 {
				s.modelProfile = s.Others[0]
				s.Others = slices.Delete(s.Others, 0, 1)
			}
		} else {
			s.Others = slices.DeleteFunc(s.Others, func(m modelProfile) bool { return m.ID == p.ID })
		}
	default:
		return errors.New("无法识别模型设置操作")
	}
	return nil
}

// 与聊天、微信、QQ 串行修改会话。仅在本地事务期间持锁，不在这里等待模型。
func (a *Service) changeModels(ctx context.Context, change func(*modelSet) error) (modelSet, error) {
	if !a.mu.TryLock() {
		return modelSet{}, errModelBusy
	}
	defer a.mu.Unlock()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return modelSet{}, errModelWrite
	}
	defer tx.Rollback()
	set, err := readModels(tx, "")
	if err != nil {
		return modelSet{}, err
	}
	if err = change(&set); err != nil {
		return modelSet{}, err
	}
	set.Revision++
	encoded, err := credentials.Encode(set)
	if err != nil {
		return modelSet{}, errModelWrite
	}
	active := set.Model
	if set.Disabled {
		active = ""
	}
	if _, err = tx.Exec("INSERT OR REPLACE INTO prefs VALUES('assistant.model-service',?)", encoded); err != nil {
		return modelSet{}, errModelWrite
	}
	if _, err = tx.Exec(`INSERT INTO prefs(key,value) VALUES('assistant',json_object('model',?1))
		ON CONFLICT(key) DO UPDATE SET value=json_set(value,'$.model',?1)`, active); err != nil {
		return modelSet{}, errModelWrite
	}
	if tx.Commit() != nil {
		return modelSet{}, errModelWrite
	}
	return set, nil
}

func (m modelProfile) config() modelapi.Config {
	return modelapi.Config{Provider: m.Provider, BaseURL: m.BaseURL, Model: m.Model, APIKey: m.APIKey,
		MaxTokens: m.MaxTokens, ContextLimit: m.ContextLimit, Temperature: m.Temperature,
		Timeout: time.Duration(m.TimeoutSeconds) * time.Second, Stream: m.Stream}
}
