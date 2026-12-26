package knowledge

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

const ragDataPrefix = "/api/knowledge/ai/"

func ragDataTurn(docs ...Document) RAGTurn {
	turn := RAGTurn{Question: "中文\n问题", Answer: "回答 [1]", Scope: RAGScope{Kind: "all"}, Mode: "strict", Model: "mock", Warning: "请核实", CreatedAt: 1700000000000}
	for _, d := range docs {
		src := RAGSource{DocumentID: d.ID, BookID: d.BookID, BookName: "版本", Title: d.Title, Revision: d.Revision, Text: d.Body, UpdatedAt: d.UpdatedAt, Section: "章节"}
		src.ChunkID = ragChunkID(src)
		turn.Sources = append(turn.Sources, src)
	}
	return turn
}

func appendRAGData(t *testing.T, db *sql.DB, id string, turn RAGTurn) string {
	t.Helper()
	return mustRun(t, db, func(tx *sql.Tx, p RAGTurn) (string, error) { return saveRAGTurn(tx, id, p) }, turn)
}

func TestRAGDataHistory(t *testing.T) {
	db := testutil.Open(t)
	h := aiDocumentHandler(db)
	a, b := makeDocument(t, db), makeDocument(t, db)
	t1 := ragDataTurn(a, b)
	id := appendRAGData(t, db, "", t1)
	t2 := ragDataTurn(b)
	t2.Question = "那第二篇呢？"
	t2.CreatedAt++
	appendRAGData(t, db, id, t2)
	get := func() ragSession {
		t.Helper()
		r := testutil.Request(t, h, ragDataPrefix+"session?id="+id, "", 200)
		var got ragSession
		if json.Unmarshal(r.Body.Bytes(), &got) != nil || len(got.Messages) != 2 || len(got.Messages[0].Sources) != 2 || len(got.Messages[1].Sources) != 1 {
			t.Fatal("会话或来源数量不正确")
		}
		return got
	}
	s := get()
	if s.ID != id || s.Name != "中文 问题" || !slices.Equal(s.Messages[0].Sources, t1.Sources) || s.Messages[1].Question != t2.Question || s.Messages[0].Warning != t1.Warning {
		t.Fatal(s)
	}
	testutil.Request(t, h, ragDataPrefix+"session", fmt.Sprintf(`{"id":%q,"name":"  已更名  "}`, id), 200)
	editDocument(t, db, a, "修改后的文档", false)
	s = get()
	if s.Name != "已更名" || !s.Messages[0].Sources[0].Stale || s.Messages[0].Sources[0].Text != a.Body || s.Messages[0].Sources[1].Stale {
		t.Fatal(s)
	}
	mustRun(t, db, deleteNode, change{b.ID, b.Revision})
	if !get().Messages[1].Sources[0].Stale {
		t.Fatal("软删除后来源未标记变化")
	}
	testutil.Request(t, h, ragDataPrefix+"session", `{"name":"另一会话"}`, 200)
	r := testutil.Request(t, h, ragDataPrefix+"sessions", "", 200)
	var list []ragSessionInfo
	if json.Unmarshal(r.Body.Bytes(), &list) != nil || len(list) != 2 || strings.Contains(r.Body.String(), a.Body) {
		t.Fatal("会话列表不应含正文")
	}
	testutil.Request(t, h, ragDataPrefix+"session", fmt.Sprintf(`{"id":%q,"remove":true}`, id), 200)
	testutil.Request(t, h, ragDataPrefix+"session?id="+id, "", 404)
	_, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return saveRAGTurn(tx, id, t1) })
	if err != errConflict {
		t.Fatal("生成时被删除的会话不应重建", err)
	}
	bad := ragDataTurn(a, b)
	bad.Sources[1].Revision = 0
	_, err = execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return saveRAGTurn(tx, "", bad) })
	if err == nil {
		t.Fatal("无效来源应触发回滚")
	}
	var ok bool
	err = db.QueryRow(`SELECT (SELECT count(*) FROM kb_ai_sessions)=1 AND NOT EXISTS(SELECT 1 FROM kb_ai_messages)
 AND NOT EXISTS(SELECT 1 FROM kb_ai_message_sources)`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("未完整回滚或级联删除", err)
	}
}

func saveRAGMockModel(t *testing.T, db *sql.DB, m aiProfile, revision int64) aiProfile {
	t.Helper()
	body, err := json.Marshal(map[string]any{"action": "save", "model": m, "revision": revision})
	if err != nil {
		t.Fatal(err)
	}
	r := testutil.Request(t, aiDocumentHandler(db), ragDataPrefix+"settings", string(body), 200)
	var view struct {
		Models   []aiModelView
		Revision int64
	}
	if json.Unmarshal(r.Body.Bytes(), &view) != nil || len(view.Models) == 0 || view.Revision != revision+1 {
		t.Fatal("未获取配置版本")
	}
	m.ID = view.Models[len(view.Models)-1].ID
	return m
}

func ragMockRemote() aiProfile {
	return aiProfile{aiModel: aiModel{Name: "隔离测试", Provider: "openai", BaseURL: "https://test.example.invalid/v1", Model: "mock", TimeoutSeconds: 5, MaxTokens: 200, ContextLimit: 2048}}
}

func TestRAGDataBookAccess(t *testing.T) {
	db := testutil.Open(t)
	a, b := makeDocument(t, db), makeDocument(t, db)
	h := aiDocumentHandler(db)
	remote := saveRAGMockModel(t, db, ragMockRemote(), 0)
	local := remote
	local.BaseURL = "http://127.0.0.1:1234"
	allowed := func(m aiProfile, id string) bool {
		t.Helper()
		return slices.Contains(mustRun(t, db, allowedRAGBooks, m), id)
	}
	if !allowed(local, a.BookID) || allowed(remote, a.BookID) {
		t.Fatal("未配置时只允许本地")
	}
	policy := func(p ragPolicyInput, want int) {
		t.Helper()
		body, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		testutil.Request(t, h, ragDataPrefix+"policy", string(body), want)
	}
	policy(ragPolicyInput{BookID: b.BookID, Mode: "deny"}, 200)
	p := ragPolicyInput{BookID: a.BookID, Mode: "selected", ModelIDs: []string{remote.ID}}
	policy(p, 409)
	p.Revision = 1
	policy(p, 200)
	p.ModelIDs = []string{"不存在"}
	policy(p, 400)
	if !allowed(remote, a.BookID) || !allowed(local, a.BookID) || allowed(remote, b.BookID) || allowed(local, b.BookID) {
		t.Fatal("授权未生效或失败未回滚")
	}
	for _, field := range []string{"id", "address", "provider", "model"} {
		other := remote
		switch field {
		case "id":
			other.ID = "other"
		case "address":
			other.BaseURL = "https://other.example.invalid"
		case "provider":
			other.Provider = "ollama"
		case "model":
			other.Model = "other"
		}
		if allowed(other, a.BookID) {
			t.Fatal("更改目标后仍获授权", field)
		}
	}
	remote.Model = "changed"
	saveRAGMockModel(t, db, remote, 1)
	r := testutil.Request(t, h, ragDataPrefix+"policies", "", 200)
	var policies []ragBookPolicy
	if json.Unmarshal(r.Body.Bytes(), &policies) != nil || len(policies) != 2 || strings.Contains(r.Body.String(), remote.ID) {
		t.Fatal("失效模型仍在列表中")
	}
	policy(ragPolicyInput{BookID: a.BookID, Mode: "local"}, 200)
	if allowed(remote, a.BookID) {
		t.Fatal("撤销后仍获授权")
	}
}

func TestRAGDataMigrationBackup(t *testing.T) {
	old, err := storage.OpenKnowledgeStage(filepath.Join(t.TempDir(), "v10.db"), 10)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	mustRun(t, old, saveAITemplate, aiTemplate{Name: "旧版本", Content: "保留模板"})
	for range 2 {
		if err = storage.UpgradeKnowledgeStage(old); err != nil {
			t.Fatal(err)
		}
	}
	var ok bool
	if err = old.QueryRow("SELECT EXISTS(SELECT 1 FROM kb_ai_templates WHERE name='旧版本') AND NOT EXISTS(SELECT 1 FROM kb_ai_sessions)").Scan(&ok); err != nil || !ok {
		t.Fatal("迁移未保留旧数据", err)
	}

	db := testutil.Open(t)
	a, b := makeDocument(t, db), makeDocument(t, db)
	id := appendRAGData(t, db, "", ragDataTurn(a))
	remote := saveRAGMockModel(t, db, ragMockRemote(), 0)
	mustRun(t, db, saveRAGPolicy, ragPolicyInput{BookID: a.BookID, Mode: "selected", ModelIDs: []string{remote.ID}, Revision: 1})
	mustRun(t, db, saveRAGPolicy, ragPolicyInput{BookID: b.BookID, Mode: "deny"})
	assets := filepath.Join(t.TempDir(), "assets")
	if err = os.Mkdir(assets, 0700); err != nil {
		t.Fatal(err)
	}
	m, err := createBackup(t.Context(), db, assets, "manual", "问答历史")
	if err != nil {
		t.Fatal(err)
	}
	stage, err := prepareBackup(filepath.Join(backupDir(assets), m.ID), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stage.close()
	if err = stage.db.QueryRow("SELECT NOT EXISTS(SELECT 1 FROM kb_ai_book_grants)").Scan(&ok); err != nil || !ok {
		t.Fatal("远程授权不应导出", err)
	}
	_, err = execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return nil, applySnapshot(tx, stage.db, stage.schema) })
	if err != nil {
		t.Fatal(err)
	}
	got := mustRun(t, db, readRAGSession, id)
	if len(got.Messages) != 1 || len(got.Messages[0].Sources) != 1 || !got.Messages[0].Sources[0].Stale || got.Messages[0].Sources[0].Text != a.Body {
		t.Fatal(got)
	}
	local := remote
	local.BaseURL = "http://127.0.0.1:1234"
	if len(mustRun(t, db, allowedRAGBooks, remote)) != 0 || !slices.Equal(mustRun(t, db, allowedRAGBooks, local), []string{a.BookID}) {
		t.Fatal("恢复后授权应只保留禁止和本地权限")
	}
	if _, err = stage.db.Exec("UPDATE kb_ai_message_sources SET excerpt='损坏的来源'"); err != nil {
		t.Fatal(err)
	}
	if validateSnapshot(stage.db) != errArchive {
		t.Fatal("来源与分块校验值不一致仍可恢复")
	}
	if _, err = stage.db.Exec("UPDATE kb_ai_message_sources SET excerpt=?", a.Body); err != nil {
		t.Fatal(err)
	}
	if err = validateSnapshot(stage.db); err != nil {
		t.Fatal(err)
	}
	if _, err = stage.db.Exec("UPDATE kb_ai_messages SET turn='{}'"); err != nil {
		t.Fatal(err)
	}
	if validateSnapshot(stage.db) != errArchive {
		t.Fatal("损坏的问答记录未被拒绝")
	}
}
