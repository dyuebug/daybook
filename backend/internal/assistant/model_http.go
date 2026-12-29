package assistant

import (
	"context"
	"errors"
	"net/http"
	"time"

	"daybook/backend/internal/modelapi"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

type modelSummary struct {
	modelOptions
	modelServiceView
	Local bool `json:"local"`
}

func (m modelProfile) summary() modelSummary {
	return modelSummary{m.modelOptions, modelServiceView{Provider: m.Provider, BaseURL: m.BaseURL, Model: m.Model, APIKeySet: m.APIKey != ""}, m.local()}
}

func (s modelSet) view() any {
	models := make([]modelSummary, 0, len(s.Others)+1)
	if s.ID != "" {
		models = append(models, s.modelProfile.summary())
	}
	for _, m := range s.Others {
		models = append(models, m.summary())
	}
	return map[string]any{"revision": s.Revision, "enabled": s.ID != "" && !s.Disabled, "defaultId": s.ID, "models": models}
}

// 仅记录本次服务运行期间模型设置的错误分类，不保存地址或原始报错。
type modelIssue struct {
	At        int64  `json:"at"`
	Status    int    `json:"status"`
	Operation string `json:"operation"`
}

func (a *Service) modelFailure(w http.ResponseWriter, action string, err error) {
	status := 400
	var failure *modelapi.Error
	switch {
	case errors.As(err, &failure):
		status = failure.Status
	case errors.Is(err, errModelRemote):
		status = 403
	case errors.Is(err, errModelsChanged), errors.Is(err, errModelBusy):
		status = 409
	case errors.Is(err, errModelRead), errors.Is(err, errModelWrite):
		status = 500
	}
	switch action {
	case "get", "list", "test", "save", "enable", "default", "delete":
		a.lastModelIssue.Store(&modelIssue{At: time.Now().Unix(), Status: status, Operation: action})
	}
	webapi.Fail(w, status, err.Error())
}

func (a *Service) modelSettings(ctx context.Context, p modelAction) (any, error) {
	if p.Action != "get" && p.Action != "list" && p.Action != "test" {
		set, err := a.changeModels(ctx, func(set *modelSet) error {
			if set.Revision != p.Revision {
				return errModelsChanged
			}
			return set.apply(p)
		})
		if err != nil {
			return nil, err
		}
		return set.view(), nil
	}
	set, err := readModels(a.DB, "")
	if err != nil {
		return nil, err
	}
	if p.Action == "get" {
		return set.view(), nil
	}
	if set.Revision != p.Revision {
		return nil, errModelsChanged
	}
	m, err := set.resolve(p)
	if err != nil {
		return nil, err
	}
	if !m.local() && !p.ConfirmRemote {
		return nil, errModelRemote
	}
	if p.Action == "list" {
		names, err := a.fetchModels(ctx, m.Connection)
		return map[string]any{"models": names}, err
	}
	cfg := m.config()
	cfg.MaxTokens = min(cfg.MaxTokens, 8)
	return modelapi.Generate(ctx, a.modelTransport, cfg, []modelLine{{Role: "user", Content: "OK"}}, nil)
}

func (a *Service) serveModels(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	instance := storage.Pref(a.DB, "tasks.instance")
	var p struct {
		modelAction
		Instance *string
	}
	if r.Method == http.MethodPost {
		if err := webapi.Decode(w, r, &p); err != nil {
			webapi.Fail(w, 400, err.Error())
			return
		}
		// 历史客户端未携带实例。新版应同时匹配数据目录和配置版本。
		if p.Instance != nil && !webapi.Match(*p.Instance, instance) {
			webapi.Fail(w, 409, "数据实例已变化，请保留输入并刷新页面核对")
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(105 * time.Second))
	} else {
		p.Action = "get"
	}
	result, err := a.modelSettings(r.Context(), p.modelAction)
	if err != nil {
		a.modelFailure(w, p.Action, err)
		return
	}
	if view, ok := result.(map[string]any); ok && p.Action != "list" {
		view["instance"] = instance
		if issue := a.lastModelIssue.Load(); issue != nil {
			view["lastError"] = issue
		}
	}
	webapi.Reply(w, result)
}
