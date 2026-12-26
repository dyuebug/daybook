package storage

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func knowledgeExec(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
}

func TestKnowledgeMigrationPreservesExistingData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "daybook.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	knowledgeExec(t, legacy, schema)
	knowledgeExec(t, legacy, `INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
		VALUES('note','旧笔记','2026-12-25','09:00','原有正文','',0,0,0,0,0,1)`)
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	knowledgeExec(t, db, `INSERT INTO kb_books(id,name,description,icon,color,sort_order,revision,tree_revision,created_at,updated_at)
		VALUES('one','第一本','','','',1024,1,1,1,1),('two','第二本','','','',2048,1,1,1,1);
		INSERT INTO kb_nodes(id,book_id,parent_id,kind,title,sort_order,revision,created_at,updated_at)
		VALUES('dir','one',NULL,'folder','目录',1024,1,1,1),('doc','one','dir','document','标题',1024,1,1,1);
		INSERT INTO kb_documents(node_id,body) VALUES('doc','知识库正文')`)
	if _, err := db.Exec("UPDATE kb_nodes SET book_id='two' WHERE id='dir'"); err == nil {
		t.Fatal("允许将目录与其子文档分离到不同知识库")
	}
	knowledgeExec(t, db, `BEGIN;
		UPDATE kb_nodes SET book_id='two' WHERE id='dir';
		UPDATE kb_nodes SET book_id='two' WHERE id='doc';
		COMMIT`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	for _, q := range []string{
		"SELECT count(*) FROM records WHERE kind='note' AND body='原有正文'",
		"SELECT count(*) FROM kb_migrations WHERE version=1 AND applied_at>0",
		"SELECT count(*) FROM kb_documents d JOIN kb_nodes n ON n.id=d.node_id WHERE body='知识库正文' AND book_id='two'",
	} {
		var n int
		if err := reopened.QueryRow(q).Scan(&n); err != nil || n != 1 {
			t.Fatalf("%s: count=%d err=%v", q, n, err)
		}
	}
}

func TestKnowledgeUpgradeFromAttachments(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, ddl := range []string{knowledgeCore, knowledgeHistory, knowledgeAttachments} {
		knowledgeExec(t, db, ddl)
	}
	knowledgeExec(t, db, `CREATE TABLE kb_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);
		INSERT INTO kb_migrations VALUES(1,1),(2,2),(3,3);
		INSERT INTO kb_books(id,name,description,icon,color,sort_order,revision,tree_revision,created_at,updated_at)
		VALUES('b','旧库','','','',1024,1,1,1,1);
		INSERT INTO kb_nodes(id,book_id,parent_id,kind,title,sort_order,revision,created_at,updated_at)
		VALUES('d','b',NULL,'document','旧标题',1024,3,1,123);
		INSERT INTO kb_documents VALUES('d','迁移前的正文')`)
	for i := 0; i < 2; i++ {
		if err := initKnowledge(db); err != nil {
			t.Fatal(err)
		}
		var count int
		err := db.QueryRow(`SELECT count(*) FROM kb_document_fts
			JOIN kb_search_rows r ON r.seq=kb_document_fts.rowid
			JOIN kb_visible_edits v ON v.id=r.node_id
			WHERE kb_document_fts MATCH '迁移前' AND v.edited_at=123 AND r.dirty=0`).Scan(&count)
		if err != nil || count != 1 {
			t.Fatalf("旧文档回填异常 count=%d err=%v", count, err)
		}
	}
}

func TestKnowledgeUpgradeFromSearch(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	knowledgeExec(t, db, "PRAGMA foreign_keys=ON")
	for _, ddl := range []string{knowledgeCore, knowledgeHistory, knowledgeAttachments, knowledgePersonal, knowledgeSearch} {
		knowledgeExec(t, db, ddl)
	}
	knowledgeExec(t, db, `CREATE TABLE kb_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);
		INSERT INTO kb_migrations VALUES(1,1),(2,2),(3,3),(4,4),(5,5);
		INSERT INTO kb_books(id,name,description,icon,color,sort_order,revision,tree_revision,created_at,updated_at)
		VALUES('b','收藏库','','','',1024,1,1,1,1);
		INSERT INTO kb_nodes(id,book_id,parent_id,kind,title,sort_order,revision,created_at,updated_at)
		VALUES('d','b',NULL,'document','文档',1024,8,1,123),('e','b',NULL,'document','目标',2048,1,1,123);
		INSERT INTO kb_documents VALUES('d','参考[[目标]]'),('e','正文');
		INSERT INTO kb_tags VALUES('t','标签','标签','#FFFFFF',1,1);
		INSERT INTO kb_document_tags VALUES('d','t',1);
		INSERT INTO kb_favorites(node_id,created_at) VALUES('d',1)`)
	for pass := range 2 {
		if err := initKnowledge(db); err != nil {
			t.Fatal(err)
		}
		if pass == 0 {
			knowledgeExec(t, db, `INSERT INTO kb_notes(id,request_id,body,created_at,updated_at) VALUES('n','r','新笔记',2,2);
				UPDATE kb_daily_settings SET book_id='b',timezone='Asia/Shanghai',revision=2 WHERE id=1`)
		}
		var ok bool
		err = db.QueryRow(`SELECT (SELECT count(*) FROM kb_migrations)=?
			AND NOT EXISTS(SELECT 1 FROM kb_ai_summaries)
			AND NOT EXISTS(SELECT 1 FROM kb_ai_templates)
			AND (SELECT count(*) FROM kb_link_pending)=1
			AND EXISTS(SELECT 1 FROM kb_link_pending p JOIN kb_nodes n ON n.id=p.node_id
				JOIN kb_documents d USING(node_id) JOIN kb_document_tags t USING(node_id) JOIN kb_favorites f USING(node_id)
				WHERE n.id='d' AND n.revision=8 AND d.body='参考[[目标]]' AND t.tag_id='t')
			AND EXISTS(SELECT 1 FROM kb_daily_settings WHERE book_id='b' AND timezone='Asia/Shanghai' AND revision=2)
			AND EXISTS(SELECT 1 FROM kb_notes WHERE body='新笔记')
			AND NOT EXISTS(SELECT 1 FROM pragma_foreign_key_check)`, KnowledgeSchemaVersion()).Scan(&ok)
		if err != nil || !ok {
			t.Fatalf("第 %d 次升级异常 ok=%v err=%v", pass+1, ok, err)
		}
	}
}

func TestKnowledgeMigrationRollback(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	knowledgeExec(t, db, "CREATE TABLE kb_nodes(legacy TEXT); INSERT INTO kb_nodes VALUES('保留')")
	if err := initKnowledge(db); err == nil {
		t.Fatal("同名表应阻止迁移")
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name GLOB 'kb_*'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("迁移失败后遗留表或索引 count=%d err=%v", n, err)
	}
	var legacy string
	if err := db.QueryRow("SELECT legacy FROM kb_nodes").Scan(&legacy); err != nil || legacy != "保留" {
		t.Fatalf("原表被修改 legacy=%q err=%v", legacy, err)
	}
}

func TestKnowledgeMigrationRejectsNewerVersion(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	knowledgeExec(t, db, "INSERT INTO kb_migrations(version,applied_at) SELECT max(version)+1,1 FROM kb_migrations")
	if err := initKnowledge(db); err == nil {
		t.Fatal("误接受高于当前程序的知识库版本")
	}
}

func TestKnowledgeUpgradeFromV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	knowledgeExec(t, legacy, schema)
	knowledgeExec(t, legacy, knowledgeCore)
	knowledgeExec(t, legacy, `CREATE TABLE kb_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);
		INSERT INTO kb_migrations VALUES(1,1);
		INSERT INTO kb_books VALUES('b','旧知识库','','','',1,1,1,1,1,NULL);
		INSERT INTO kb_nodes VALUES('d','b',NULL,'document','原题',1,8,1,1,NULL,NULL);
		INSERT INTO kb_documents VALUES('d','原始内容')`)
	if err = legacy.Close(); err != nil {
		t.Fatal(err)
	}
	read := func(path string) [2]string {
		t.Helper()
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var s [2]string
		if err = db.QueryRow("SELECT instance_id,user_id FROM kb_scope WHERE id=1").Scan(&s[0], &s[1]); err != nil || s[0] == "" || s[1] == "" {
			t.Fatalf("缺少草稿标识: %v", err)
		}
		return s
	}
	first := read(path)
	if read(path) != first {
		t.Fatal("重启改变了草稿归属")
	}
	if other := read(":memory:"); first[0] == other[0] || first[1] == other[1] {
		t.Fatal("不同实例的草稿标识重复")
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ok bool
	err = db.QueryRow(`SELECT EXISTS(SELECT 1 FROM kb_migrations WHERE version=2)
		AND EXISTS(SELECT 1 FROM kb_migrations WHERE version=3)
		AND EXISTS(SELECT 1 FROM kb_nodes n JOIN kb_documents d ON n.id=d.node_id
			WHERE n.id='d' AND n.revision=8 AND n.title='原题' AND d.body='原始内容')
		AND NOT EXISTS(SELECT 1 FROM kb_versions)`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("升级时改写或复制了旧文档: %v", err)
	}
}

func TestKnowledgeAttachmentsUpgradeFromV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v2.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	for _, script := range []string{schema, knowledgeCore, knowledgeHistory} {
		knowledgeExec(t, old, script)
	}
	knowledgeExec(t, old, `CREATE TABLE kb_migrations(version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);
		INSERT INTO kb_migrations VALUES(1,1),(2,2);
		UPDATE kb_scope SET user_id='owner',instance_id='local';
		INSERT INTO kb_books VALUES('b','资料','','','',1,1,1,1,1,NULL);
		INSERT INTO kb_nodes VALUES('d','b',NULL,'document','笔记',1,2,1,1,NULL,NULL);
		INSERT INTO kb_documents VALUES('d','原文');
		INSERT INTO kb_versions VALUES('d',1,1,'initial','笔记','旧文')`)
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var ok bool
		err = db.QueryRow(`SELECT (SELECT count(*) FROM kb_migrations)=?
			AND EXISTS(SELECT 1 FROM kb_scope WHERE user_id='owner' AND instance_id='local')
			AND EXISTS(SELECT 1 FROM kb_documents WHERE body='原文')
			AND EXISTS(SELECT 1 FROM kb_versions WHERE body='旧文')
			AND NOT EXISTS(SELECT 1 FROM kb_attachments)
			AND NOT EXISTS(SELECT 1 FROM kb_document_attachments)
			AND NOT EXISTS(SELECT 1 FROM kb_version_attachments)
			AND NOT EXISTS(SELECT 1 FROM kb_removed_attachments)`, KnowledgeSchemaVersion()).Scan(&ok)
		db.Close()
		if err != nil || !ok {
			t.Fatalf("迁移或重启未保留 v2 数据: %v", err)
		}
	}
}
