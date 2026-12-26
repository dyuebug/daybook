package assistant

import (
	"context"
	"errors"
	"net/http"
	"time"

	"daybook/backend/internal/modelapi"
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

func modelFailure(w http.ResponseWriter, err error) {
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
	var p modelAction
	if r.Method == http.MethodPost {
		if err := webapi.Decode(w, r, &p); err != nil {
			webapi.Fail(w, 400, err.Error())
			return
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(105 * time.Second))
	} else {
		p.Action = "get"
	}
	result, err := a.modelSettings(r.Context(), p)
	if err != nil {
		modelFailure(w, err)
		return
	}
	webapi.Reply(w, result)
}
