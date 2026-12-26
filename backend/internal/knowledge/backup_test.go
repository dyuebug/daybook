package knowledge

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"database/sql"
	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func backupFixture(t *testing.T) (*sql.DB, string, Document, Document, backupInfo) {
	t.Helper()
	db := testutil.Open(t)
	assets := filepath.Join(t.TempDir(), "assets")
	if err := os.Mkdir(assets, 0700); err != nil {
		t.Fatal(err)
	}
	target := makeDocument(t, db)
	id := strings.Repeat("b", 32)
	data := []byte("中文附件")
	if err := os.WriteFile(filepath.Join(assets, id+".txt"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO kb_attachments(id,name,ext,mime,size,sha256,width,height,created_at,updated_at)
 VALUES(?,'示例.txt','txt','text/plain',?,?,0,0,1,1)`, id, len(data), fmt.Sprintf("%x", sha256.Sum256(data))); err != nil {
		t.Fatal(err)
	}
	d := linkDoc(t, db, target.BookID, "", "中文来源", "旧版本")
	d = editDocument(t, db, d, "[[初稿]] [附件](assets/"+id+".txt)", false)
	tag := mustRun(t, db, saveTag, tagInput{Name: "标签"})
	n := mustRun(t, db, saveNote, noteInput{Body: d.Body, TagIDs: []string{tag.ID}})
	mustRun(t, db, noteChange("delete"), change{n.ID, n.Revision})
	mustRun(t, db, openDaily, dailyInput{Date: "2026-04-01"})
	folder := mustRun(t, db, createFolder, createInput{BookID: d.BookID, Title: "已删除目录"})
	mustRun(t, db, deleteNode, change{folder.ID, folder.Revision})
	if _, err := db.Exec("INSERT INTO kb_favorites(node_id,created_at) VALUES(?,1); INSERT INTO kb_pins(node_id,sort_order) VALUES(?,1)", d.ID, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO prefs VALUES('secret-test','NOT-IN-LOGICAL-BACKUP')"); err != nil {
		t.Fatal(err)
	}
	m, err := createBackup(t.Context(), db, assets, "manual", "手动备份")
	if err != nil {
		t.Fatal("创建失败", err)
	}
	return db, assets, d, target, m
}

func TestBackupRestoreIsolation(t *testing.T) {
	_, src, d, target, m := backupFixture(t)
	name := filepath.Join(backupDir(src), m.ID)
	zipfile, err := zip.OpenReader(name)
	if err != nil {
		t.Fatal(err)
	}
	defer zipfile.Close()
	for _, f := range zipfile.File {
		r, e := f.Open()
		if e != nil {
			t.Fatal(e)
		}
		data, e := io.ReadAll(r)
		r.Close()
		if e != nil || bytes.Contains(data, []byte("NOT-IN-LOGICAL-BACKUP")) || strings.Contains(f.Name, "prefs") {
			t.Fatal("非知识库数据进入备份")
		}
	}
	db := testutil.Open(t)
	assets := t.TempDir()
	old := makeDocument(t, db)
	if _, err = db.Exec("INSERT INTO prefs VALUES('untouched','其他模块')"); err != nil {
		t.Fatal(err)
	}
	s, err := prepareBackup(name, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	r := httptest.NewRequest("POST", "/", nil)
	preview := func() backupRequest {
		res, e := inspectOrRestore(db, assets, r, s, backupRequest{}, old.InstanceID, false)
		if e != nil {
			t.Fatal(e)
		}
		return backupRequest{Token: res.(map[string]any)["token"].(string), Confirm: "恢复知识库"}
	}
	p := preview()
	old = editDocument(t, db, old, "修改后必须重新预览", false)
	if _, err = inspectOrRestore(db, assets, r, s, p, old.InstanceID, true); !errors.Is(err, errBackupChanged) {
		t.Fatal("过期预览未被拦截", err)
	}
	p = preview()
	if _, err = db.Exec("CREATE TRIGGER inject BEFORE INSERT ON kb_notes BEGIN SELECT raise(abort,'故障');END"); err != nil {
		t.Fatal(err)
	}
	if _, err = inspectOrRestore(db, assets, r, s, p, old.InstanceID, true); err == nil {
		t.Fatal("未触发事务故障")
	}
	if curr := mustRun(t, db, document, old.ID); curr != old {
		t.Fatal("原文档被覆盖")
	}
	if files, _ := filepath.Glob(filepath.Join(assets, "*.txt")); len(files) != 0 {
		t.Fatal("失败后遗留附件")
	}
	if _, err = db.Exec("DROP TRIGGER inject"); err != nil {
		t.Fatal(err)
	}
	res, err := inspectOrRestore(db, assets, r, s, p, old.InstanceID, true)
	if err != nil {
		t.Fatal(err)
	}
	safety := res.(map[string]any)["safety"].(backupInfo)
	if safety.Type != "safety" || safety.Counts.Documents != 1 {
		t.Fatal(safety)
	}
	restored := mustRun(t, db, document, d.ID)
	if restored.InstanceID == old.InstanceID || restored.InstanceID == d.InstanceID || restored.Revision == d.Revision || restored.Body != d.Body {
		t.Fatal(restored)
	}
	list := mustRun(t, db, history, d.ID)
	if len(list) < 2 {
		t.Fatal(list)
	}
	links := mustRun(t, db, documentLinks, target.ID)
	if len(links.Incoming) != 1 || links.Incoming[0].ID != d.ID {
		t.Fatal(links)
	}
	if page := findPage(t, db, "中文来源"); len(page.Items) != 1 {
		t.Fatal("索引没有重建")
	}
	if got, e := os.ReadFile(filepath.Join(assets, strings.Repeat("b", 32)+".txt")); e != nil || string(got) != "中文附件" {
		t.Fatal(e)
	}
	var ok bool
	if err = db.QueryRow(`SELECT EXISTS(SELECT 1 FROM prefs WHERE value='其他模块') AND NOT EXISTS(SELECT 1 FROM prefs WHERE value='NOT-IN-LOGICAL-BACKUP')
 AND (SELECT count(*) FROM kb_favorites)=1 AND (SELECT count(*) FROM kb_pins)=1
 AND (SELECT count(*) FROM kb_notes WHERE deleted_at>0)=1 AND (SELECT count(*) FROM kb_note_tags)=1
 AND (SELECT count(*) FROM kb_note_attachments)=1 AND (SELECT count(*) FROM kb_daily_notes)=1
 AND (SELECT count(*) FROM kb_recycle_paths)=1`).Scan(&ok); err != nil || !ok {
		t.Fatal("关联或业务数据错误", err)
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeKnowledge(db, assets, true, w, r) })
	for _, scope := range []string{"", old.InstanceID, d.InstanceID} {
		testutil.Request(t, handler, "/api/knowledge/books/save", `{"name":"旧写入"}`, 409, "X-KB-Instance", scope)
	}
	testutil.Request(t, handler, "/api/knowledge/books/save", `{"name":"恢复后"}`, 200, "X-KB-Instance", restored.InstanceID)
	previous := mustRun(t, db, restoreVersion, restoreVersionInput{change{d.ID, restored.Revision}, restored.scope, list[len(list)-1].Revision})
	if previous.Body != "旧版本" || previous.Revision <= restored.Revision ||
		len(mustRun(t, db, history, d.ID)) <= len(list) || len(mustRun(t, db, documentLinks, target.ID).Incoming) != 0 {
		t.Fatal("历史正文或关联未正确恢复")
	}
	if err = validateSnapshot(db); err != nil {
		t.Fatal(err)
	}

	// 再用恢复前保护实际切回，确保不是只有一条可见的列表记录。
	before, err := prepareBackup(filepath.Join(backupDir(assets), safety.ID), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer before.close()
	beforePreview, err := inspectOrRestore(db, assets, r, before, backupRequest{}, restored.InstanceID, false)
	if err != nil {
		t.Fatal(err)
	}
	back := backupRequest{Token: beforePreview.(map[string]any)["token"].(string), Confirm: "恢复知识库"}
	if _, err = inspectOrRestore(db, assets, r, before, back, restored.InstanceID, true); err != nil {
		t.Fatal(err)
	}
	original := mustRun(t, db, document, old.ID)
	counts, err := backupStats(db)
	if err != nil || counts != safety.Counts || original.Body != old.Body || original.InstanceID == restored.InstanceID || original.InstanceID == old.InstanceID {
		t.Fatal("恢复前保护未能还原原始内容", counts, err)
	}
}

func TestBackupMissingRelations(t *testing.T) {
	db, assets, _, _, m := backupFixture(t)
	for _, name := range []string{"kb_document_attachments", "kb_note_attachments", "kb_version_attachments", "kb_document_links", "kb_link_aliases", "kb_recycle_paths"} {
		t.Run(name, func(t *testing.T) {
			stage, err := prepareBackup(filepath.Join(backupDir(assets), m.ID), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer stage.close()
			if _, err := stage.db.Exec("DELETE FROM " + name); err != nil {
				t.Fatal(err)
			}
			if err := validateSnapshot(stage.db); !errors.Is(err, errArchive) {
				t.Fatalf("缺少 %s 关联未拦截: %v", name, err)
			}
		})
	}
	if err := validateSnapshot(db); err != nil {
		t.Fatal(err)
	}
}

func TestBackupCorruptionAndPolicy(t *testing.T) {
	db, assets, _, _, m := backupFixture(t)
	base := backupDir(assets)
	path := filepath.Join(base, m.ID)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	at := bytes.Index(b, []byte("中文附件"))
	if at < 0 {
		t.Fatal("附件未入包")
	}
	b[at] ^= 1
	bad := filepath.Join(t.TempDir(), "损坏.zip")
	if err = os.WriteFile(bad, b, 0600); err != nil {
		t.Fatal(err)
	}
	if s, e := prepareBackup(bad, base); e == nil {
		s.close()
		t.Fatal("损坏的附件竟然通过校验")
	}
	if err = autoBackup(t.Context(), db, assets, time.Now()); err != nil {
		t.Fatal(err)
	}
	if list, e := listBackups(base); e != nil || len(list) != 1 {
		t.Fatal("默认计划异常", e)
	}
	if err = writePolicy(base, backupPolicy{Enabled: true, Hours: 1, Keep: 1}); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if err = autoBackup(t.Context(), db, assets, time.Now().Add(time.Duration(i)*2*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if list, e := listBackups(base); e != nil || len(list) != 2 {
		t.Fatal("保留数量异常", e, list)
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal("手动备份被错误删除")
	}
	if err = os.WriteFile(filepath.Join(assets, strings.Repeat("b", 32)+".txt"), []byte("已损坏"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = createBackup(t.Context(), db, assets, "manual", ""); err == nil {
		t.Fatal("损坏源文件不应备份成功")
	}
}

func TestBackupProjectAndLock(t *testing.T) {
	db, assets, d, _, m := backupFixture(t)
	req := func(local bool) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeKnowledge(db, assets, local, w, r) })
	}
	path := "/api/knowledge/backups/project"
	testutil.Request(t, req(false), path, `{"confirm":"项目快照"}`, 403)
	w := testutil.Request(t, req(true), path, `{"confirm":"项目快照"}`, 200)
	var out map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(assets), out["directory"])
	snap, err := storage.Open(filepath.Join(dir, "daybook.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer snap.Close()
	if err = InitializeLinks(snap); err != nil {
		t.Fatal(err)
	}
	if got := mustRun(t, snap, document, d.ID); got != d {
		t.Fatal("应用启动后快照内容不一致")
	}
	if _, err = createBackup(t.Context(), snap, filepath.Join(dir, "assets"), "manual", "整库快照重开校验"); err != nil {
		t.Fatal("整库快照缺少逻辑恢复所需数据", err)
	}
	var n int
	if err = snap.QueryRow("SELECT count(*) FROM prefs WHERE value='NOT-IN-LOGICAL-BACKUP'").Scan(&n); err != nil || n != 1 {
		t.Fatal("WAL 数据缺失", err)
	}
	if _, err = os.Stat(filepath.Join(dir, "assets", strings.Repeat("b", 32)+".txt")); err != nil {
		t.Fatal(err)
	}
	testutil.Request(t, req(true), "/api/knowledge/backups/download?id=../daybook.db", "", 400)
	testutil.Request(t, req(true), "/api/knowledge/backups/download?id="+m.ID, "", 200)
	knowledgeGate.Lock()
	defer knowledgeGate.Unlock()
	for _, url := range []string{"attachments/upload", "documents/save", "attachments/delete", "import/apply"} {
		testutil.Request(t, req(true), "/api/knowledge/"+url, "{}", 503)
	}
}

func TestBackupOlderSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.zip")
	db, err := storage.OpenKnowledgeStage(filepath.Join(t.TempDir(), "old.db"), 5)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	h := sha256.New()
	for _, name := range snapshotTables(5) {
		w, e := z.Create(name + ".jsonl")
		if e != nil {
			t.Fatal(e)
		}
		fmt.Fprintln(h, name)
		enc := json.NewEncoder(io.MultiWriter(w, h))
		if e = walkSnapshot(tx, name, func(v []any) error { return enc.Encode(v) }); e != nil {
			t.Fatal(e)
		}
	}
	w, err := z.Create("backup.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.NewEncoder(w).Encode(backupInfo{Format: backupFormat, Version: 1, Schema: 5, Digest: fmt.Sprintf("%x", h.Sum(nil))}); err != nil {
		t.Fatal(err)
	}
	if z.Close() != nil || f.Close() != nil {
		t.Fatal("测试 ZIP 写入失败")
	}
	s, err := prepareBackup(path, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	if s.schema != storage.KnowledgeSchemaVersion() {
		t.Fatal("旧备份没有迁移")
	}
}
