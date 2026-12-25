package knowledge

import (
	"database/sql"
	"strconv"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

func makeDocument(t *testing.T, db *sql.DB) Document {
	t.Helper()
	b := mustRun(t, db, saveBook, bookInput{Name: "版本"})
	return mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{b.ID, "", "初稿"}, Body: "原文"})
}

func editDocument(t *testing.T, db *sql.DB, d Document, body string, auto bool) Document {
	t.Helper()
	return mustRun(t, db, saveDocument, saveDocumentInput{
		renameInput: renameInput{change{d.ID, d.Revision}, d.Title},
		scope:       d.scope, Body: &body, Auto: auto,
	})
}

func TestKnowledgeSnapshotInterval(t *testing.T) {
	db := testutil.Open(t)
	d := makeDocument(t, db)
	for i := range 10 {
		d = editDocument(t, db, d, strconv.Itoa(i), true)
	}
	list := mustRun(t, db, history, d.ID)
	if len(list) != 1 || list[0].Reason != "initial" || d.Revision != 11 {
		t.Fatalf("连续保存未合并快照: %+v rev=%d", list, d.Revision)
	}
	// 后移时间窗口，验证回到原内容不会重复存储，下一次变化会触发快照。
	if _, err := db.Exec("UPDATE kb_versions SET created_at=created_at-? WHERE node_id=?", snapshotInterval, d.ID); err != nil {
		t.Fatal(err)
	}
	d = editDocument(t, db, d, "原文", true)
	d = editDocument(t, db, d, "新内容", true)
	if unchanged := editDocument(t, db, d, d.Body, false); unchanged != d {
		t.Fatal("无变化的手动保存推进了版本")
	}
	list = mustRun(t, db, history, d.ID)
	if len(list) != 2 || list[0].Reason != "auto" || list[0].Revision != d.Revision {
		t.Fatalf("快照间隔或去重失败: %+v", list)
	}
}

func TestKnowledgeSnapshotLimit(t *testing.T) {
	db := testutil.Open(t)
	d := makeDocument(t, db)
	for i := range maxSnapshots + 2 {
		d = editDocument(t, db, d, strconv.Itoa(i), false)
	}
	list := mustRun(t, db, history, d.ID)
	if len(list) != maxSnapshots || list[0].Revision != d.Revision || list[len(list)-1].Revision != 4 {
		t.Fatalf("版本保留范围错误: %+v", list)
	}
	d = editDocument(t, db, d, "恢复前", true)
	restored := mustRun(t, db, restoreVersion, restoreVersionInput{change{d.ID, d.Revision}, d.scope, 4})
	if restored.Body != "2" || restored.Revision != d.Revision+1 {
		t.Fatalf("恢复最旧版本失败: %+v", restored)
	}
	list = mustRun(t, db, history, d.ID)
	if len(list) != maxSnapshots || list[0].Reason != "restore" || list[1].Reason != "before_restore" {
		t.Fatalf("恢复后版本范围错误: %+v", list)
	}
}

func TestKnowledgePreserveLastSession(t *testing.T) {
	for _, auto := range []bool{false, true} {
		db := testutil.Open(t)
		d := editDocument(t, db, makeDocument(t, db), "上次的内容", true)
		if auto {
			for _, q := range []string{
				"UPDATE kb_nodes SET updated_at=updated_at-? WHERE id=?",
				"UPDATE kb_versions SET created_at=created_at-? WHERE node_id=?",
			} {
				if _, err := db.Exec(q, snapshotInterval, d.ID); err != nil {
					t.Fatal(err)
				}
			}
		}
		editDocument(t, db, d, "新内容", auto)
		list := mustRun(t, db, history, d.ID)
		if len(list) != 3 || list[1].Reason != "before_save" || list[1].Revision != d.Revision {
			t.Fatalf("覆盖前未保留上次自动保存的内容: %+v", list)
		}
	}
}

func TestKnowledgeRestoreRollback(t *testing.T) {
	db := testutil.Open(t)
	d := editDocument(t, db, makeDocument(t, db), "未做快照的最新正文", true)
	_, err := db.Exec(`CREATE TEMP TRIGGER fail_snapshot BEFORE INSERT ON kb_versions
		WHEN NEW.reason='restore' BEGIN SELECT RAISE(ABORT,'failed_snapshot'); END`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = execute(t.Context(), db, func(tx *sql.Tx) (any, error) {
		return restoreVersion(tx, restoreVersionInput{change{d.ID, d.Revision}, d.scope, 1})
	})
	if err == nil || !strings.Contains(err.Error(), "failed_snapshot") {
		t.Fatalf("未触发版本写入失败: %v", err)
	}
	if got := mustRun(t, db, document, d.ID); got != d {
		t.Fatalf("恢复失败时未回滚: %+v", got)
	}
	if list := mustRun(t, db, history, d.ID); len(list) != 1 || list[0].Reason != "initial" {
		t.Fatalf("恢复失败后遗留快照: %+v", list)
	}
}
