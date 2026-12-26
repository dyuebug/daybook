package knowledge

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

func TestDocumentTemplateAPI(t *testing.T) {
	db, dir := testutil.Open(t), t.TempDir()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeHTTP(db, dir, w, r) })
	request := func(path, body string, status int) []byte {
		t.Helper()
		return testutil.Request(t, handler, "/api/knowledge/templates"+path, body, status).Body.Bytes()
	}
	list := func() []documentTemplate {
		t.Helper()
		var items []documentTemplate
		if err := json.Unmarshal(request("", "", 200), &items); err != nil {
			t.Fatal(err)
		}
		return items
	}
	names := strings.Split("空白文档,每日笔记,每周总结,每月总结,学习笔记,读书笔记,技术文档,API 接口文档,项目需求文档 PRD,项目开发计划,项目复盘,问题排查记录,会议纪要,工作日志,待办清单,灵感记录,知识卡片,软件使用说明,个人目标管理,常用命令整理", ",")
	builtins := list()
	if len(builtins) != len(names) {
		t.Fatal(len(builtins))
	}
	seen := map[string]bool{}
	for i, item := range builtins {
		if item.Name != names[i] || item.Category == "" || !item.Builtin || item.Favorite || item.Revision != 1 || !strings.HasPrefix(item.ID, "builtin-") || seen[item.ID] || i > 0 && !strings.Contains(item.Body, "## ") {
			t.Fatalf("预设模板 %d 异常: %+v", i, item)
		}
		seen[item.ID] = true
	}
	request("/delete", `{"id":"builtin-blank","revision":1}`, 400)
	for _, body := range []string{
		`{"id":"builtin-blank","revision":1,"name":"覆盖","category":"a","body":""}`,
		`{"name":"遗漏正文","category":"a"}`,
		`{"name":"a","category":" ","body":""}`,
		`{"name":"a","category":"b","body":"\u0000"}`,
		`{"name":"a","category":"b","body":"","revision":1}`,
	} {
		request("/save", body, 400)
	}
	request("/save", `{"name":"a","category":"b","body":"`+strings.Repeat("x", maxBody+1)+`"}`, 413)
	request("/favorite", `{"id":"builtin-blank"}`, 400)
	request("/favorite", `{"id":"builtin-fake","enabled":true}`, 404)
	var created documentTemplate
	const markdown = "# {{title}}\n\n{{date}} {{unknown}} [[中文链接]]\n<script>未执行</script>"
	data, err := json.Marshal(map[string]string{"name": "  中文模板 ", "category": " 学习 ", "body": markdown})
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(request("/save", string(data), 200), &created); err != nil || created.ID == "" || created.Name != "中文模板" || created.Category != "学习" || created.Body != markdown || created.Builtin || created.Revision != 1 {
		t.Fatal(created, err)
	}
	for _, id := range []string{"builtin-blank", created.ID} {
		for range 2 {
			request("/favorite", fmt.Sprintf(`{"id":%q,"enabled":true}`, id), 200)
		}
	}
	if got := list(); len(got) != 21 || !got[0].Favorite || !got[20].Favorite || builtinTemplates[0].Favorite {
		t.Fatal("收藏没有按当前实例隔离")
	}
	update := fmt.Sprintf(`{"id":%q,"revision":1,"name":"新模板","category":"项目","body":""}`, created.ID)
	var updated documentTemplate
	if err = json.Unmarshal(request("/save", update, 200), &updated); err != nil || updated.Revision != 2 || !updated.Favorite || updated.Body != "" || updated.ID != created.ID {
		t.Fatal(updated, err)
	}
	request("/save", update, 409)
	request("/delete", fmt.Sprintf(`{"id":%q,"revision":1}`, created.ID), 409)
	if got := list(); len(got) != 21 || got[20] != updated {
		t.Fatal("旧版本操作改写了新内容")
	}
	request("/delete", fmt.Sprintf(`{"id":%q,"revision":2}`, created.ID), 200)
	request("/favorite", `{"id":"builtin-blank","enabled":false}`, 200)
	var count int
	if err = db.QueryRow("SELECT count(*) FROM kb_template_favorites").Scan(&count); err != nil || count != 0 || len(list()) != 20 {
		t.Fatal(count, err)
	}
}

func TestTemplateAttachmentRetention(t *testing.T) {
	db := testutil.Open(t)
	id := strings.Repeat("a", 32)
	if _, err := db.Exec(`INSERT INTO kb_attachments(id,name,ext,mime,size,sha256,width,height,created_at,updated_at)
 VALUES(?,'模板附件.txt','txt','text/plain',1,?,0,0,1,1)`, id, strings.Repeat("0", 64)); err != nil {
		t.Fatal(err)
	}
	link := "[附件](assets/" + id + ".txt)"
	body := "# {{title}}\n" + link + "\n" + link
	item := mustRun(t, db, saveTemplate, templateInput{Name: "附件", Category: "测试", Body: &body})
	refs := mustRun(t, db, attachmentRefs, id)
	if len(refs) != 1 || !refs[0].Template || refs[0].Note || refs[0].ID != item.ID || string(refs[0].Lines) != "[2,3]" {
		t.Fatalf("引用定位异常: %+v", refs)
	}
	assertProtected := func(orphan bool) {
		t.Helper()
		a, err := scanAttachment(db.QueryRow("SELECT "+attachmentColumns+" FROM kb_attachments a WHERE id=?", id))
		if err != nil || a.Orphan != orphan || a.Eligible {
			t.Fatal(a, err)
		}
		_, err = execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return markRemoval(tx, removal{IDs: []string{id}, Confirm: true}) })
		if err != errProtected {
			t.Fatal("被模板引用或刚解除引用的附件不应允许删除", err)
		}
	}
	assertProtected(false)
	mustRun(t, db, deleteTemplate, change{item.ID, item.Revision})
	if len(mustRun(t, db, attachmentRefs, id)) != 0 {
		t.Fatal("删除模板后引用未解除")
	}
	assertProtected(true)
}

func TestTemplateDocumentHistory(t *testing.T) {
	db, _, _, target, _ := backupFixture(t)
	assetID := strings.Repeat("b", 32)
	body := "# 示例\n\n[[id:" + target.ID + "|参考文档]] [附件](assets/" + assetID + ".txt)"
	item := mustRun(t, db, saveTemplate, templateInput{Name: "带引用", Category: "知识", Body: &body})
	d := linkDoc(t, db, target.BookID, "", "按模板新建", item.Body)
	original := d.Revision
	mustRun(t, db, deleteTemplate, change{item.ID, item.Revision})

	assertReferences := func(current bool) {
		t.Helper()
		links := mustRun(t, db, documentLinks, d.ID).Outgoing
		if current && (len(links) != 1 || links[0].ID != target.ID) || !current && len(links) != 0 {
			t.Fatalf("文档链接不同步: %+v", links)
		}
		var live, history bool
		for _, ref := range mustRun(t, db, attachmentRefs, assetID) {
			if ref.Template {
				t.Fatal("遗留已删除的模板引用")
			}
			if ref.ID == d.ID {
				live = live || ref.Revision == 0
				history = history || ref.Revision == original
			}
		}
		if live != current || !current && !history {
			t.Fatal("当前或历史版本的附件引用缺失")
		}
	}
	assertReferences(true)
	d = editDocument(t, db, d, "替换原内容", true)
	assertReferences(false)
	d = mustRun(t, db, restoreVersion, restoreVersionInput{change: change{d.ID, d.Revision}, Version: original})
	if d.Body != body {
		t.Fatal("历史恢复丢失原始 Markdown")
	}
	assertReferences(true)
}

func TestTemplateMigrationBackup(t *testing.T) {
	old, err := storage.OpenKnowledgeStage(filepath.Join(t.TempDir(), "v11.db"), 11)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	mustRun(t, old, saveAITemplate, aiTemplate{Name: "旧提示词", Content: "保留现有配置"})
	for range 2 {
		if err = storage.UpgradeKnowledgeStage(old); err != nil {
			t.Fatal(err)
		}
	}
	var ok bool
	if err = old.QueryRow("SELECT EXISTS(SELECT 1 FROM kb_ai_templates WHERE name='旧提示词') AND NOT EXISTS(SELECT 1 FROM kb_templates)").Scan(&ok); err != nil || !ok {
		t.Fatal("迁移未保留旧数据", err)
	}
	db, assets, doc, _, _ := backupFixture(t)
	item := mustRun(t, db, saveTemplate, templateInput{Name: "保存为模板", Category: "默认", Body: &doc.Body})
	enabled := true
	for _, id := range []string{"builtin-blank", item.ID} {
		mustRun(t, db, favoriteTemplate, templateFavorite{id, &enabled})
	}
	m, err := createBackup(t.Context(), db, assets, "manual", "文档模板")
	if err != nil {
		t.Fatal(err)
	}
	stage, err := prepareBackup(filepath.Join(backupDir(assets), m.ID), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer stage.close()
	mustRun(t, db, deleteTemplate, change{item.ID, item.Revision})
	_, err = execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return nil, applySnapshot(tx, stage.db, stage.schema) })
	if err != nil {
		t.Fatal(err)
	}
	value, err := execute(t.Context(), db, listTemplates)
	if err != nil {
		t.Fatal(err)
	}
	items := value.([]documentTemplate)
	if len(items) != 21 || !items[0].Favorite || !items[20].Favorite || items[20].ID != item.ID || items[20].Body != doc.Body || items[20].Revision <= item.Revision {
		t.Fatal("恢复后正文、收藏或版本不符")
	}
	if err = validateSnapshot(db); err != nil {
		t.Fatal(err)
	}
	if _, err = stage.db.Exec("INSERT INTO kb_template_favorites VALUES('builtin-unknown')"); err != nil {
		t.Fatal(err)
	}
	if validateSnapshot(stage.db) != errArchive {
		t.Fatal("无效收藏未被拒绝")
	}
	if _, err = stage.db.Exec("DELETE FROM kb_template_favorites WHERE template_id='builtin-unknown';DELETE FROM kb_template_attachments"); err != nil {
		t.Fatal(err)
	}
	if validateSnapshot(stage.db) != errArchive {
		t.Fatal("模板附件引用损坏未被拒绝")
	}
}
