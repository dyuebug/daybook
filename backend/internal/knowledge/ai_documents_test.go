package knowledge

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

func aiDocumentHandler(db *sql.DB) http.Handler {
	service := new(AIService)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { service.Serve(db, w, r) })
}

func TestAIDocumentSummaryAndTemplates(t *testing.T) {
	db := testutil.Open(t)
	d := makeDocument(t, db)
	h := aiDocumentHandler(db)
	const prefix = "/api/knowledge/ai/"
	get := func() aiDocumentData {
		t.Helper()
		r := testutil.Request(t, h, prefix+"document?id="+d.ID, "", 200)
		var got aiDocumentData
		if json.Unmarshal(r.Body.Bytes(), &got) != nil || got.Templates == nil || r.Header().Get("X-KB-Instance") != d.InstanceID {
			t.Fatal("摘要、模板或实例格式错误")
		}
		return got
	}
	if got := get(); got.Summary != nil || len(got.Templates) != 0 {
		t.Fatal(got)
	}
	summary := aiSummary{d.ID, d.Revision, "摘要\n<script>不执行</script>", "mock", 1700000000000}
	payload, _ := json.Marshal(summary)
	testutil.Request(t, h, prefix+"summary", string(payload), 409, "X-KB-Instance", "old")
	testutil.Request(t, h, prefix+"summary", string(payload), 200, "X-KB-Instance", d.InstanceID)
	if got := get(); got.Summary == nil || *got.Summary != summary || mustRun(t, db, document, d.ID) != d {
		t.Fatal("摘要保存改变了原文或元数据")
	}
	d = editDocument(t, db, d, "后续正文", false)
	stale := testutil.Request(t, h, prefix+"summary", string(payload), 409)
	if !strings.Contains(stale.Body.String(), "REVISION_CONFLICT") || get().Summary.Revision == d.Revision {
		t.Fatal("未保留旧摘要对应的版本")
	}
	summary.Revision, summary.Content = d.Revision, "新摘要"
	payload, _ = json.Marshal(summary)
	testutil.Request(t, h, prefix+"summary", string(payload), 200)
	if *get().Summary != summary {
		t.Fatal("没有更新摘要")
	}
	for _, invalid := range []string{"", " \t", "包含\x00", strings.Repeat("a", (96<<10)+1)} {
		bad := summary
		bad.Content = invalid
		payload, _ = json.Marshal(bad)
		testutil.Request(t, h, prefix+"summary", string(payload), 400)
	}
	path := prefix + "template"
	testutil.Request(t, h, path, `{"name":"模板","content":"  "}`, 400)
	testutil.Request(t, h, path, `{"id":"不存在","remove":true}`, 409)
	r := testutil.Request(t, h, path, `{"name":"  会议  ","content":"转为待办"}`, 200)
	var tpl aiTemplate
	if json.Unmarshal(r.Body.Bytes(), &tpl) != nil || tpl.ID == "" || tpl.Name != "会议" {
		t.Fatal("未返回自定义模板")
	}
	tpl.Name, tpl.Content = "清单", "提取要点"
	payload, _ = json.Marshal(tpl)
	testutil.Request(t, h, path, string(payload), 200)
	if got := get(); len(got.Templates) != 1 || got.Templates[0] != tpl {
		t.Fatal(got)
	}
	testutil.Request(t, h, path, fmt.Sprintf(`{"id":%q,"remove":true}`, tpl.ID), 200)
	if len(get().Templates) != 0 {
		t.Fatal("未删除模板")
	}
	mustRun(t, db, deleteNode, change{d.ID, d.Revision})
	testutil.Request(t, h, prefix+"document?id="+d.ID, "", 404)
}

func TestAIDocumentApplyTagsAtomic(t *testing.T) {
	db := testutil.Open(t)
	d := makeDocument(t, db)
	h := aiDocumentHandler(db)
	existing := mustRun(t, db, saveTag, tagInput{Name: "Go", Color: "#334455"})
	keep := mustRun(t, db, saveTag, tagInput{Name: "保留"})
	on := true
	mustRun(t, db, setTag, tagLink{d.ID, keep.ID, &on})
	apply := func(rev int64, names string, want int) {
		t.Helper()
		body := fmt.Sprintf(`{"id":%q,"revision":%d,"names":%s}`, d.ID, rev, names)
		testutil.Request(t, h, "/api/knowledge/ai/tags", body, want)
	}
	apply(d.Revision+1, `["过期"]`, 409)
	apply(d.Revision, `["应回滚","  "]`, 400)
	apply(d.Revision, `[]`, 400)
	for range 2 {
		apply(d.Revision, `[" go ","GO","新标签"," 新标签 "]`, 200)
	}
	var valid bool
	err := db.QueryRow(`SELECT (SELECT count(*) FROM kb_tags)=3 AND (SELECT count(*) FROM kb_document_tags WHERE node_id=?)=3
 AND EXISTS(SELECT 1 FROM kb_tags WHERE id=? AND name='Go' AND color='#334455')`, d.ID, existing.ID).Scan(&valid)
	if err != nil || !valid || mustRun(t, db, document, d.ID) != d {
		t.Fatal("标签未原子追加去重，或改变了原文", err)
	}
	deleted := mustRun(t, db, deleteNode, change{d.ID, d.Revision})
	apply(deleted.Revision, `["已删除"]`, 404)
}

func TestAIDocumentBackupFreshAndStale(t *testing.T) {
	db := testutil.Open(t)
	fresh, stale := makeDocument(t, db), makeDocument(t, db)
	for _, doc := range []Document{fresh, stale} {
		mustRun(t, db, saveAISummary, aiSummary{doc.ID, doc.Revision, "已确认", "mock", 1700000000000})
	}
	editDocument(t, db, stale, "更新正文", false)
	mustRun(t, db, saveAITemplate, aiTemplate{Name: "摘要", Content: "总结为三点"})
	assets := filepath.Join(t.TempDir(), "assets")
	if err := os.Mkdir(assets, 0700); err != nil {
		t.Fatal(err)
	}
	m, err := createBackup(t.Context(), db, assets, "manual", "AI 数据")
	if err != nil {
		t.Fatal(err)
	}
	stage, err := prepareBackup(filepath.Join(backupDir(assets), m.ID), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stage.close()
	dst := testutil.Open(t)
	_, err = execute(t.Context(), dst, func(tx *sql.Tx) (any, error) { return nil, applySnapshot(tx, stage.db, stage.schema) })
	if err != nil {
		t.Fatal(err)
	}
	current := mustRun(t, dst, readAIDocument, fresh.ID)
	older := mustRun(t, dst, readAIDocument, stale.ID)
	if current.Summary == nil || current.Summary.Revision != mustRun(t, dst, document, fresh.ID).Revision ||
		older.Summary == nil || older.Summary.Revision != stale.Revision ||
		len(current.Templates) != 1 || current.Templates[0].Content != "总结为三点" {
		t.Fatal("备份恢复后摘要版本或模板内容不符")
	}
}
