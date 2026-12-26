package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"daybook/backend/internal/modelapi"
	"daybook/backend/internal/testutil"
)

// 所有模型流量仅发往测试内的回环服务。带 cloud 的模型名可覆盖远程授权分支。
func ragHTTP(t *testing.T, db *sql.DB, cloud, stream bool, mock http.HandlerFunc) (http.Handler, ragInput) {
	t.Helper()
	server := httptest.NewServer(mock)
	t.Cleanup(server.Close)
	m := ragMockRemote()
	m.BaseURL, m.Stream = server.URL, stream
	if cloud {
		m.Model = "mock-cloud"
	}
	m = saveRAGMockModel(t, db, m, 0)
	h := aiDocumentHandler(db)
	testutil.Request(t, h, ragDataPrefix+"settings", `{"action":"enable","revision":1,"enabled":true}`, 200)
	return h, ragInput{aiSelection: aiSelection{ID: m.ID, Revision: 2}, Question: "星舟项目的上线时间是什么？", Scope: RAGScope{Kind: "all"}, Mode: "strict"}
}

func previewRAG(t *testing.T, h http.Handler, in *ragInput) ragPlan {
	t.Helper()
	w := testutil.Request(t, h, ragDataPrefix+"retrieve", ragJSON(in), 200)
	var p ragPlan
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || p.Digest == "" {
		t.Fatalf("预检错误 %s", w.Body.String())
	}
	in.Digest = p.Digest
	return p
}

func askRAG(t *testing.T, h http.Handler, in ragInput) ragResponse {
	t.Helper()
	w := testutil.Request(t, h, ragDataPrefix+"ask", ragJSON(in), 200)
	var r ragResponse
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRAGHTTPStrictAndMixed(t *testing.T) {
	db := testutil.Open(t)
	var calls atomic.Int32
	h, in := ragHTTP(t, db, false, false, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"choices":[{"message":{"content":"【知识库】错误 [1]\n【通用知识】建议采用灰度发布。[8]"}}]}`)
	})
	previewRAG(t, h, &in)
	if got := askRAG(t, h, in); got.Turn.Answer != ragInsufficient || calls.Load() != 0 {
		t.Fatalf("严格模式无资料不应请求模型 %+v", got)
	}
	in.Mode = "mixed"
	previewRAG(t, h, &in)
	got := askRAG(t, h, in)
	if !strings.Contains(got.Turn.Answer, ragInsufficient) || !strings.Contains(got.Turn.Answer, "灰度发布") || ragRef.MatchString(got.Turn.Answer) || got.Turn.Warning == "" || calls.Load() != 1 {
		t.Fatalf("混合模式缺少来源边界 %+v", got)
	}
	if list := testutil.Request(t, h, ragDataPrefix+"sessions", "", 200); strings.TrimSpace(list.Body.String()) != "[]" || got.SessionID != "" {
		t.Fatal("关闭历史时仍保存了会话")
	}
	in.Question = strings.Repeat("长问题", 250)
	w := testutil.Request(t, h, ragDataPrefix+"retrieve", ragJSON(in), 400)
	if !strings.Contains(w.Body.String(), "AI_CONTEXT") || calls.Load() != 1 {
		t.Fatal("不能静默截断问题")
	}
}

func TestRAGHTTPAccessAndHistory(t *testing.T) {
	db := testutil.Open(t)
	a := mustRun(t, db, saveBook, bookInput{Name: "允许模型的库"})
	b := mustRun(t, db, saveBook, bookInput{Name: "隐私库"})
	doc := linkDoc(t, db, a.ID, "", "周报", "# 星舟项目\n上线时间为九月。\n\n无关段落不要发送。")
	linkDoc(t, db, a.ID, "", "进度", "星舟项目分批上线。")
	linkDoc(t, db, b.ID, "", "周报", "星舟项目保密安排。")
	var calls atomic.Int32
	h, in := ragHTTP(t, db, true, false, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req struct {
			Messages []modelapi.Message
			Model    string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) != 2 || req.Model != "mock-cloud" {
			t.Error("未调用选定模型或消息结构错误")
			return
		}
		var prompt ragContext
		payload := req.Messages[1].Content
		if req.Messages[0].Role != "system" || req.Messages[1].Role != "user" || json.Unmarshal([]byte(payload), &prompt) != nil || len(prompt.Evidence) != 2 || prompt.Evidence[1].Number != 2 {
			t.Error("模型收到的资料不正确")
		}
		for _, s := range []string{a.Name, doc.ID, a.ID, "保密安排", "无关段落", "私人问题"} {
			if strings.Contains(payload, s) {
				t.Errorf("发送了额外内容 %q", s)
			}
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"九月上线 [1]，分批发布 [2]。伪造 [88]。"}}],"usage":{"total_tokens":55}}`)
	})
	if got := previewRAG(t, h, &in); len(got.Sources) != 0 {
		t.Fatal("未授权远程模型不应读取资料")
	}
	policy := ragPolicyInput{BookID: a.ID, Mode: "selected", ModelIDs: []string{in.ID}, Revision: in.Revision}
	testutil.Request(t, h, ragDataPrefix+"policy", ragJSON(policy), 200)
	in.History = true
	in.Previous = []string{"上一轮私人问题"}
	pre := previewRAG(t, h, &in)
	if len(pre.Previous) != 0 {
		t.Fatal("新问题不应附带无关对话")
	}
	if len(pre.Sources) != 2 || pre.Sources[0].DocumentID != doc.ID {
		t.Fatalf("来源不完整或排序错误 %+v", pre.Sources)
	}
	unconfirmed := testutil.Request(t, h, ragDataPrefix+"ask", ragJSON(in), 403)
	if !strings.Contains(unconfirmed.Body.String(), "AI_REMOTE_CONFIRM") || calls.Load() != 0 {
		t.Fatal("未确认外发")
	}
	in.ConfirmRemote = true
	editDocument(t, db, doc, "# 星舟项目\n上线时间为九月，已确认。\n\n无关段落不要发送。", false)
	changed := testutil.Request(t, h, ragDataPrefix+"ask", ragJSON(in), 409)
	if !strings.Contains(changed.Body.String(), "AI_EVIDENCE_CHANGED") || calls.Load() != 0 {
		t.Fatal("旧预览仍然可以发出请求")
	}
	previewRAG(t, h, &in)
	answer := askRAG(t, h, in)
	if answer.SessionID == "" || answer.Usage == nil || answer.Usage.TotalTokens != 55 || strings.Contains(answer.Turn.Answer, "[88]") || !strings.Contains(answer.Turn.Answer, "[2]") || answer.Turn.Warning == "" {
		t.Fatalf("引用或会话缺失 %+v", answer)
	}
	in.SessionID = answer.SessionID
	in.Previous = []string{in.Question}
	in.Question = "那具体呢？"
	follow := previewRAG(t, h, &in)
	if len(follow.Sources) != 2 || len(follow.Previous) != 1 {
		t.Fatalf("追问未沿用有效线索 %+v", follow)
	}
	next := askRAG(t, h, in)
	history := mustRun(t, db, readRAGSession, next.SessionID)
	if next.SessionID != answer.SessionID || len(history.Messages) != 2 || calls.Load() != 2 {
		t.Fatal("追问未追加到同一会话")
	}
	testutil.Request(t, h, ragDataPrefix+"policy", ragJSON(ragPolicyInput{BookID: a.ID, Mode: "deny"}), 200)
	if got := previewRAG(t, h, &in); len(got.Sources) != 0 {
		t.Fatal("撤销授权后仍可检索到资料")
	}
	blocked := aiInput{aiSelection: in.aiSelection, DocumentID: doc.ID, Prompt: "受限文档内容"}
	w := testutil.Request(t, h, ragDataPrefix+"generate", ragJSON(blocked), 403)
	if !strings.Contains(w.Body.String(), "AI_BOOK_DISABLED") || calls.Load() != 2 {
		t.Fatal("文档助手未遵守知识库权限")
	}
}

func TestRAGCitationValidation(t *testing.T) {
	for _, answer := range []string{"无证据", "错误 [0]", "错误 [02]", "错误 [3]", "超大编号 [999999999999999999999999999999999]"} {
		if text, warning := validateRAGAnswer(answer, "strict", 2); text != ragInsufficient || warning == "" {
			t.Fatalf("未拒绝无效引用 %q", answer)
		}
	}
	text, warning := validateRAGAnswer("未区分 [1]", "mixed", 1)
	if !strings.Contains(text, ragInsufficient) || !strings.Contains(text, "【通用知识】") || strings.Contains(text, "[1]") || warning == "" {
		t.Fatal("混合模式不应将未标明依据的答案展示为知识库结论")
	}
}

func TestRAGInFlightEdit(t *testing.T) {
	db := testutil.Open(t)
	d := editDocument(t, db, makeDocument(t, db), "星舟项目上线时间为九月。", false)
	h, in := ragHTTP(t, db, false, false, func(w http.ResponseWriter, r *http.Request) {
		body := "星舟项目改期至十一月。"
		_, err := execute(r.Context(), db, func(tx *sql.Tx) (any, error) {
			return saveDocument(tx, saveDocumentInput{
				renameInput: renameInput{change{d.ID, d.Revision}, d.Title},
				scope:       d.scope, Body: &body,
			})
		})
		if err != nil {
			t.Errorf("生成中修改失败 %v", err)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"九月 [1]"}}]}`)
	})
	previewRAG(t, h, &in)
	got := askRAG(t, h, in).Turn
	if len(got.Sources) != 1 || !got.Sources[0].Stale || got.Sources[0].Text != d.Body {
		t.Fatalf("未及时识别来源变更 %+v", got)
	}
}

func TestRAGContextBudget(t *testing.T) {
	db := testutil.Open(t)
	h, in := ragHTTP(t, db, false, false, func(w http.ResponseWriter, r *http.Request) {
		t.Error("仅预检不应请求模型")
	})
	in.Mode = "mixed"
	in.Question = "那" + strings.Repeat("q", 1190)
	in.Previous = []string{strings.Repeat("前", 85)}
	if plan := previewRAG(t, h, &in); len(plan.Previous) != 0 {
		t.Fatal("长问题应优先保留当前问题")
	}
	d := makeDocument(t, db)
	editDocument(t, db, d, strings.Repeat("星舟项目的上线时间为九月。", 90), false)
	in.Question = "星舟项目"
	if plan := previewRAG(t, h, &in); len(plan.Sources) == 0 {
		t.Fatal("应给长段落的标题和包装预留空间")
	}
}

func TestRAGHTTPStream(t *testing.T) {
	db := testutil.Open(t)
	d := makeDocument(t, db)
	editDocument(t, db, d, "星舟项目上线时间为九月。", false)
	var interrupted atomic.Bool
	h, in := ragHTTP(t, db, false, true, func(w http.ResponseWriter, r *http.Request) {
		if interrupted.Load() {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"九月 "}}]}`)
			return
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"九月 "}}]}

data: {"choices":[{"delta":{"content":"[1]"}}]}

data: [DONE]

`)
	})
	previewRAG(t, h, &in)
	w := testutil.Request(t, h, ragDataPrefix+"ask", ragJSON(in), 200)
	raw := w.Body.String()
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") || strings.Count(raw, "event: delta") != 2 || !strings.Contains(raw, "event: done") || !strings.Contains(raw, `"answer":"九月 [1]"`) {
		t.Fatalf("SSE 未完整结束 %s", raw)
	}
	interrupted.Store(true)
	in.History = true
	previewRAG(t, h, &in)
	raw = testutil.Request(t, h, ragDataPrefix+"ask", ragJSON(in), 200).Body.String()
	if !strings.Contains(raw, "event: error") || !strings.Contains(raw, "MODEL_INCOMPLETE") || strings.Contains(raw, "event: done") {
		t.Fatalf("上游丢失结束帧 %s", raw)
	}
	if list := testutil.Request(t, h, ragDataPrefix+"sessions", "", 200); strings.TrimSpace(list.Body.String()) != "[]" {
		t.Fatal("中断回答误记入历史")
	}
}

func TestRAGHTTPFailureAndCancellation(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprintf("cancel=%v", stop), func(t *testing.T) {
			db := testutil.Open(t)
			d := makeDocument(t, db)
			editDocument(t, db, d, "星舟项目上线时间为九月。", false)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			h, in := ragHTTP(t, db, false, false, func(w http.ResponseWriter, r *http.Request) {
				if stop {
					_, _ = io.Copy(io.Discard, r.Body)
					cancel()
					<-r.Context().Done()
					return
				}
				http.Error(w, "上游出错，禁止透传", 503)
			})
			in.History = true
			previewRAG(t, h, &in)
			w := httptest.NewRecorder()
			r := httptest.NewRequestWithContext(ctx, "POST", ragDataPrefix+"ask", strings.NewReader(ragJSON(in)))
			h.ServeHTTP(w, r)
			if stop && w.Code != 499 || !stop && (w.Code != 502 || !strings.Contains(w.Body.String(), "MODEL_UNAVAILABLE") || strings.Contains(w.Body.String(), "禁止透传")) {
				t.Fatalf("错误处理 %d %s", w.Code, w.Body.String())
			}
			if list := testutil.Request(t, h, ragDataPrefix+"sessions", "", 200); strings.TrimSpace(list.Body.String()) != "[]" {
				t.Fatal("失败的回答不应进入历史")
			}
		})
	}
}
