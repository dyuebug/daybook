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

// 按版本顺序追加迁移。建表、建索引和登记版本在同一个事务中完成。
func initKnowledge(db *sql.DB) error {
	migrations := []string{knowledgeCore, knowledgeHistory, knowledgeAttachments, knowledgePersonal, knowledgeSearch,
		knowledgeNotes, knowledgeLinks, knowledgeDaily}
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
