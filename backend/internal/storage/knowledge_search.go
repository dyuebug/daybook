package storage

import "database/sql"

// FTS 只保存倒排索引，库名、标签和可见性始终取自业务表。
const createSearch = `CREATE VIRTUAL TABLE kb_document_fts USING fts5(
 title, body, tokenize='trigram', content='', contentless_delete=1)`

func indexExists(tx *sql.Tx) bool {
	var ok bool
	return tx.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='kb_document_fts')").Scan(&ok) == nil && ok
}

// 可选索引失败时回滚派生数据，保留 dirty 供下次同步，不让索引故障阻止业务写入。
func SyncKnowledgeSearch(tx *sql.Tx, rebuild bool) (bool, error) {
	if _, err := tx.Exec("SAVEPOINT kb_fts_sync"); err != nil {
		return false, err
	}
	err := syncIndex(tx, rebuild)
	if err != nil {
		if _, rollback := tx.Exec("ROLLBACK TO kb_fts_sync"); rollback != nil {
			return false, rollback
		}
		// 重建回滚后原索引可能已有缺项。下次读写先尝试全量同步，失败则兼容检索。
		if rebuild {
			if _, mark := tx.Exec("UPDATE kb_search_rows SET dirty=1 WHERE dirty=0"); mark != nil {
				return false, mark
			}
		}
	}
	_, release := tx.Exec("RELEASE kb_fts_sync")
	return err == nil, release
}

func syncIndex(tx *sql.Tx, rebuild bool) error {
	if rebuild {
		for _, stmt := range []string{
			"DROP TABLE IF EXISTS kb_document_fts", createSearch,
			"DELETE FROM kb_search_rows",
			"INSERT INTO kb_search_rows(node_id) SELECT node_id FROM kb_documents",
		} {
			if _, err := tx.Exec(stmt); err != nil {
				return err
			}
		}
	} else {
		if _, err := tx.Exec("DELETE FROM kb_document_fts WHERE rowid IN (SELECT seq FROM kb_search_rows WHERE dirty=1)"); err != nil {
			return err
		}
	}
	for _, stmt := range []string{
		`INSERT INTO kb_document_fts(rowid,title,body)
    SELECT r.seq,n.title,d.body FROM kb_search_rows r JOIN kb_nodes n ON n.id=r.node_id
    JOIN kb_documents d ON d.node_id=r.node_id WHERE r.dirty=1`,
		`DELETE FROM kb_search_rows WHERE dirty=1 AND NOT EXISTS(SELECT 1 FROM kb_documents d WHERE d.node_id=kb_search_rows.node_id)`,
		"UPDATE kb_search_rows SET dirty=0 WHERE dirty=1",
	} {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	if rebuild {
		_, err := tx.Exec("INSERT INTO kb_document_fts(kb_document_fts) VALUES('integrity-check')")
		return err
	}
	return nil
}

// 启动、批量导入后首次检索和普通文档提交共用同一同步路径。
func EnsureKnowledgeSearch(tx *sql.Tx, initialize bool) (bool, error) {
	if !indexExists(tx) {
		if initialize {
			return SyncKnowledgeSearch(tx, true)
		}
		return false, nil
	}
	var dirty bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM kb_search_rows WHERE dirty=1)").Scan(&dirty); err != nil {
		return false, err
	}
	if dirty {
		return SyncKnowledgeSearch(tx, false)
	}
	return true, nil
}
