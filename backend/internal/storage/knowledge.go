package storage

import (
	"database/sql"
	_ "embed"
	"fmt"
	"time"
)

//go:embed migrations/001_knowledge.sql
var knowledgeCore string

//go:embed migrations/002_knowledge_history.sql
var knowledgeHistory string

//go:embed migrations/003_knowledge_attachments.sql
var knowledgeAttachments string

//go:embed migrations/004_knowledge_personal.sql
var knowledgePersonal string

//go:embed migrations/005_knowledge_search.sql
var knowledgeSearch string

//go:embed migrations/006_knowledge_notes.sql
var knowledgeNotes string

//go:embed migrations/007_knowledge_links.sql
var knowledgeLinks string

//go:embed migrations/008_knowledge_daily.sql
var knowledgeDaily string

//go:embed migrations/009_knowledge_recycle.sql
var knowledgeRecycle string

//go:embed migrations/010_knowledge_ai_documents.sql
var knowledgeAIDocuments string

//go:embed migrations/011_knowledge_ai_sessions.sql
var knowledgeAISessions string

//go:embed migrations/012_knowledge_templates.sql
var knowledgeTemplates string

//go:embed migrations/013_knowledge_statistics.sql
var knowledgeStatistics string

var knowledgeMigrations = []string{knowledgeCore, knowledgeHistory, knowledgeAttachments, knowledgePersonal,
	knowledgeSearch, knowledgeNotes, knowledgeLinks, knowledgeDaily, knowledgeRecycle, knowledgeAIDocuments, knowledgeAISessions,
	knowledgeTemplates, knowledgeStatistics}

func KnowledgeSchemaVersion() int { return len(knowledgeMigrations) }

// OpenKnowledgeStage 仅在新建的临时目录中按内嵌迁移创建逻辑恢复库，不加载外来数据库。
func OpenKnowledgeStage(path string, version int) (*sql.DB, error) {
	if version < 5 || version > len(knowledgeMigrations) {
		return nil, fmt.Errorf("不支持的备份结构版本")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("PRAGMA foreign_keys=ON"); err == nil {
		err = migrateKnowledge(db, knowledgeMigrations[:version])
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func UpgradeKnowledgeStage(db *sql.DB) error { return initKnowledge(db) }

// 按版本顺序追加迁移。建表、建索引和登记版本在同一个事务中完成。
func initKnowledge(db *sql.DB) error {
	return migrateKnowledge(db, knowledgeMigrations)
}

func migrateKnowledge(db *sql.DB, migrations []string) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS kb_migrations(
		version INTEGER PRIMARY KEY CHECK(version > 0), applied_at INTEGER NOT NULL
	)`); err != nil {
		return err
	}
	var version, count int
	if err = tx.QueryRow("SELECT coalesce(max(version),0),count(*) FROM kb_migrations").Scan(&version, &count); err != nil {
		return err
	}
	if version != count || version > len(migrations) {
		return fmt.Errorf("不支持的知识库迁移版本或记录不完整：%d", version)
	}
	for ; version < len(migrations); version++ {
		if _, err = tx.Exec(migrations[version]); err != nil {
			return fmt.Errorf("知识库迁移 %d 失败：%w", version+1, err)
		}
		if _, err = tx.Exec("INSERT INTO kb_migrations(version,applied_at) VALUES(?,?)", version+1, time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	if _, err := EnsureKnowledgeSearch(tx, true); err != nil {
		return err
	}
	return tx.Commit()
}
