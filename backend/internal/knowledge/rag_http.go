package knowledge

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"daybook/backend/internal/modelapi"
	"daybook/backend/internal/webapi"
)

type ragResponse struct {
	Turn      RAGTurn         `json:"turn"`
	SessionID string          `json:"sessionId"`
	Usage     *modelapi.Usage `json:"usage,omitempty"`
}

func (s *AIService) serveRAG(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	var in ragInput
	if webapi.Decode(w, r, &in) != nil {
		webapi.Fail(w, 400, "问答参数或长度有误")
		return
	}
	preview := r.URL.Path == "/api/knowledge/ai/retrieve"
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	value, err := s.prepare(db, w, r, func(tx *sql.Tx) (any, error) {
		plan, err := planRAG(tx, in, preview, KeywordRetriever{})
		if err != nil {
			return nil, err
		}
		if !preview && plan.Digest != in.Digest {
			return nil, aiError(409, "AI_EVIDENCE_CHANGED", "检索资料已变化，请重新提问并核对来源")
		}
		return plan, nil
	}, false, cancel)
	if err != nil {
		aiFailure(w, err)
		return
	}
	defer func() { s.mu.Lock(); delete(s.active, r); s.mu.Unlock() }()
	plan := value.(ragPlan)
	if preview {
		webapi.Reply(w, plan)
		return
	}
	stream := aiStream{w: w}
	result, err := answerRAG(ctx, plan, in, &stream)
	if err == nil && ctx.Err() != nil {
		err = aiError(499, "AI_CANCEL", "生成已取消")
	}
	if err == nil {
		// 模型等待期间不占用数据库。重新进入知识库事务，防止跨恢复实例写入旧会话。
		value, err = s.prepare(db, w, r.WithContext(ctx), func(tx *sql.Tx) (any, error) {
			owner, e := readScope(tx)
			if e != nil {
				return nil, e
			}
			if owner.InstanceID != plan.instance {
				return nil, errScope
			}
			// 生成期间原文可能已被编辑、移动或删除。保留发送时的快照，并立即标识变化。
			for i := range result.Turn.Sources {
				src := &result.Turn.Sources[i]
				e = tx.QueryRow(`SELECT NOT EXISTS(
 SELECT 1 FROM kb_visible_edits v JOIN kb_nodes n ON n.id=v.id
 WHERE v.id=? AND v.book_id=? AND v.book=? AND v.title=? AND n.revision=?)`,
					src.DocumentID, src.BookID, src.BookName, src.Title, src.Revision).Scan(&src.Stale)
				if e != nil {
					return nil, e
				}
			}
			if !in.History {
				return "", nil
			}
			return saveRAGTurn(tx, in.SessionID, result.Turn)
		}, false, nil)
		if err == nil {
			result.SessionID = value.(string)
		}
	}
	if err != nil {
		if !stream.started {
			aiFailure(w, err)
			return
		}
		var failure *modelapi.Error
		if !errors.As(err, &failure) {
			failure = aiError(500, "AI_HISTORY", "会话未保存，请检查会话和知识库状态")
		}
		_ = stream.event("error", map[string]string{"code": failure.Code, "error": failure.Message})
		return
	}
	if stream.started {
		_ = stream.event("done", result)
		return
	}
	webapi.Reply(w, result)
}

func answerRAG(ctx context.Context, plan ragPlan, in ragInput, stream *aiStream) (ragResponse, error) {
	t := RAGTurn{Question: in.Question, Model: plan.model.Model, Mode: in.Mode, Scope: in.Scope, Sources: plan.Sources,
		ModelID: plan.model.ID, SettingsRevision: in.Revision,
		CreatedAt: time.Now().UnixMilli(), Answer: ragInsufficient}
	if len(t.Sources) == 0 && in.Mode == "strict" {
		return ragResponse{Turn: t}, nil
	}
	emit := func(text string) error { return stream.event("delta", map[string]string{"text": text}) }
	result, err := modelapi.Generate(ctx, nil, plan.model.providerConfig(), plan.messages, emit)
	if err != nil {
		return ragResponse{}, err
	}
	t.Answer, t.Warning = validateRAGAnswer(result.Text, in.Mode, len(t.Sources))
	return ragResponse{Turn: t, Usage: result.Usage}, nil
}
