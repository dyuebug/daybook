package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"daybook/backend/internal/modelapi"
	"daybook/backend/internal/webapi"
)

// AIService 只在本机 App 内持有活动请求。配置写入与请求登记串行，网络等待不占用锁或 SQLite。
type AIService struct {
	mu     sync.Mutex
	active map[*http.Request]context.CancelFunc
}

type aiSelection struct {
	ID            string
	Revision      int64
	ConfirmRemote bool
}

type aiInput struct {
	aiSelection
	Prompt     string
	Stream     *bool
	DocumentID string
}

func aiError(status int, code, message string) *modelapi.Error {
	return &modelapi.Error{Status: status, Code: code, Message: message}
}

func aiFailure(w http.ResponseWriter, err error) {
	var failure *modelapi.Error
	if !errors.As(err, &failure) {
		replyError(w, err)
		return
	}
	w.WriteHeader(failure.Status)
	webapi.Reply(w, map[string]string{"code": failure.Code, "error": failure.Message})
}

func (s *AIService) Serve(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	var change *aiChange
	var input aiInput
	var target any
	test := false
	settings := false
	switch r.Method + " " + r.URL.Path {
	case "POST /api/knowledge/ai/retrieve", "POST /api/knowledge/ai/ask":
		s.serveRAG(db, w, r)
		return
	case "GET /api/knowledge/ai/settings":
		settings = true
	case "POST /api/knowledge/ai/settings":
		settings = true
		change = new(aiChange)
		target = change
	case "POST /api/knowledge/ai/test":
		test = true
		target = &input.aiSelection
	case "POST /api/knowledge/ai/generate":
		target = &input
	default:
		op, err := aiDocumentRoute(w, r)
		if err == sql.ErrNoRows && op == nil {
			op, err = ragDataRoute(w, r)
		}
		if err != nil {
			replyError(w, err)
			return
		}
		value, err := s.prepare(db, w, r, op, r.URL.Path == "/api/knowledge/ai/policy", nil)
		if err != nil {
			aiFailure(w, err)
			return
		}
		webapi.Reply(w, value)
		return
	}
	if target != nil && webapi.Decode(w, r, target) != nil {
		webapi.Fail(w, 400, "提交格式或内容长度有误")
		return
	}
	if settings {
		value, err := s.prepare(db, w, r, aiSettingsOperation(change), change != nil, nil)
		if err != nil {
			aiFailure(w, err)
			return
		}
		webapi.Reply(w, value)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	value, err := s.prepare(db, w, r, func(tx *sql.Tx) (any, error) {
		state, err := loadAI(tx)
		if err != nil {
			return nil, err
		}
		m, err := state.selectProfile(input.aiSelection)
		if err != nil || input.DocumentID == "" {
			return m, err
		}
		n, err := node(tx, input.DocumentID, false)
		if err != nil {
			return nil, err
		}
		allowed, err := allowedRAGBooks(tx, m)
		if err != nil {
			return nil, err
		}
		if n.Kind != "document" || !slices.Contains(allowed, n.BookID) {
			return nil, aiError(403, "AI_BOOK_DISABLED", "本知识库未授权该模型，请在 AI 知识助手中检查使用权限")
		}
		return m, nil
	}, false, cancel)
	if err != nil {
		aiFailure(w, err)
		return
	}
	defer func() { s.mu.Lock(); delete(s.active, r); s.mu.Unlock() }()
	generateAI(ctx, w, value.(aiProfile), input, test)
}

func (s *AIService) prepare(db *sql.DB, w http.ResponseWriter, r *http.Request, op operation, changed bool, cancel context.CancelFunc) (any, error) {
	if !knowledgeGate.TryRLock() {
		return nil, aiError(503, "AI_BUSY", errBackupBusy.Error())
	}
	defer knowledgeGate.RUnlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := checkInstance(db, w, r); err != nil {
		return nil, err
	}
	value, err := execute(r.Context(), db, op)
	if err != nil {
		return nil, err
	}
	if changed {
		for _, stop := range s.active {
			stop()
		}
	}
	if cancel != nil {
		if s.active == nil {
			s.active = make(map[*http.Request]context.CancelFunc)
		}
		s.active[r] = cancel
	}
	return value, nil
}

func (s aiSettings) selectProfile(p aiSelection) (aiProfile, error) {
	if !s.Enabled {
		return aiProfile{}, aiError(403, "AI_DISABLED", "知识库 AI 未启用")
	}
	if s.Revision != p.Revision {
		return aiProfile{}, errAIChanged
	}
	if p.ID == "" {
		p.ID = s.DefaultID
	}
	i := s.index(p.ID)
	if i < 0 || !s.Models[i].valid() {
		return aiProfile{}, aiError(400, "AI_CONFIG", "模型不存在或配置无效")
	}
	m := s.Models[i]
	if !m.local() && !p.ConfirmRemote {
		return aiProfile{}, aiError(403, "AI_REMOTE_CONFIRM", "请确认将本次输入发送到远程模型服务")
	}
	return m, nil
}

func (m aiProfile) providerConfig() modelapi.Config {
	return modelapi.Config{Provider: m.Provider, BaseURL: m.BaseURL, Model: m.Model, APIKey: m.APIKey,
		MaxTokens: m.MaxTokens, ContextLimit: m.ContextLimit, Temperature: &m.Temperature,
		Timeout: time.Duration(m.TimeoutSeconds) * time.Second, Stream: m.Stream}
}

func generateAI(ctx context.Context, w http.ResponseWriter, m aiProfile, in aiInput, test bool) {
	if test {
		in.Prompt = "OK"
		m.MaxTokens = min(m.MaxTokens, 8)
	} else if in.Stream != nil {
		m.Stream = *in.Stream
	}
	// 各模型分词不同。用 UTF-8 字节保守估算输入，另留消息包装及完整输出预算，不截断正文。
	if strings.TrimSpace(in.Prompt) == "" || len(in.Prompt)+16+m.MaxTokens > m.ContextLimit {
		aiFailure(w, aiError(400, "AI_CONTEXT", "请输入内容，并为输出预留足够上下文"))
		return
	}
	config := m.providerConfig()
	var stream aiStream
	var emit func(string) error
	if m.Stream && !test {
		stream.w = w
		emit = func(text string) error { return stream.event("delta", map[string]string{"text": text}) }
	}
	result, err := modelapi.Generate(ctx, nil, config, []modelapi.Message{{Role: "user", Content: in.Prompt}}, emit)
	if err != nil {
		if !stream.started {
			aiFailure(w, err)
			return
		}
		var failure *modelapi.Error
		if !errors.As(err, &failure) {
			failure = aiError(502, "MODEL_NETWORK", "流式响应中断")
		}
		_ = stream.event("error", map[string]string{"code": failure.Code, "error": failure.Message})
		return
	}
	if stream.w != nil {
		_ = stream.event("done", map[string]any{"usage": result.Usage})
		return
	}
	webapi.Reply(w, result)
}

type aiStream struct {
	w       http.ResponseWriter
	started bool
}

func (s *aiStream) event(name string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if !s.started {
		s.w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		s.w.Header().Set("X-Accel-Buffering", "no")
		s.started = true
	}
	if _, err = fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, data); err != nil {
		return err
	}
	return http.NewResponseController(s.w).Flush()
}
