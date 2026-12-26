package knowledge

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/storage"
)

var (
	errArchive       = errors.New("备份格式、版本、数据或附件校验失败，请核对文件")
	errBackupBusy    = errors.New("知识库备份或恢复正在进行，请稍后重试")
	errBackupFile    = errors.New("附件缺失、内容不一致或正在清理，请先检查附件管理")
	errBackupChanged = errors.New("备份或当前数据已变化，请重新预览")
)

// 只从程序定义的表、内嵌迁移的列读取和写入。永不执行外部 SQL 或打开用户上传的 SQLite 文件。
func snapshotTables(version int) []string {
	names := []string{"kb_books", "kb_nodes", "kb_documents", "kb_versions", "kb_removed_attachments", "kb_attachments",
		"kb_document_attachments", "kb_version_attachments", "kb_favorites", "kb_pins", "kb_recent_views",
		"kb_visit_clock", "kb_document_edits", "kb_tags", "kb_document_tags"}
	if version >= 6 {
		names = append(names, "kb_notes", "kb_note_tags", "kb_note_attachments")
	}
	if version >= 7 {
		names = append(names, "kb_link_aliases", "kb_document_links")
	}
	if version >= 8 {
		names = append(names, "kb_daily_notes", "kb_daily_settings")
	}
	if version >= 9 {
		names = append(names, "kb_recycle_paths")
	}
	if version >= 10 {
		names = append(names, "kb_ai_summaries", "kb_ai_templates")
	}
	if version >= 11 {
		// 不迁移实例专属的远程模型授权。
		names = append(names, "kb_ai_book_policies", "kb_ai_sessions", "kb_ai_messages", "kb_ai_message_sources")
	}
	if version >= 12 {
		names = append(names, "kb_templates", "kb_template_favorites", "kb_template_attachments")
	}
	if version >= 13 {
		names = append(names, "kb_book_archives", "kb_edit_coverage", "kb_edit_events")
	}
	return names
}

type backupCounts struct {
	Books     int `json:"books"`
	Folders   int `json:"folders"`
	Documents int `json:"documents"`
	Notes     int `json:"notes"`
	Versions  int `json:"versions"`
	Files     int `json:"files"`
	Trash     int `json:"trash"`
}

type backupQuery interface {
	QueryRow(string, ...any) *sql.Row
	Query(string, ...any) (*sql.Rows, error)
}

func backupStats(q backupQuery) (backupCounts, error) {
	var c backupCounts
	err := q.QueryRow(`SELECT (SELECT count(*) FROM kb_books),(SELECT count(*) FROM kb_nodes WHERE kind='folder'),
 (SELECT count(*) FROM kb_documents),(SELECT count(*) FROM kb_notes),(SELECT count(*) FROM kb_versions),
 (SELECT count(*) FROM kb_attachments),(SELECT count(*) FROM kb_books WHERE deleted_at IS NOT NULL)+
 (SELECT count(*) FROM kb_nodes WHERE delete_batch=id)+(SELECT count(*) FROM kb_notes WHERE deleted_at IS NOT NULL)`).
		Scan(&c.Books, &c.Folders, &c.Documents, &c.Notes, &c.Versions, &c.Files, &c.Trash)
	return c, err
}

func snapshotColumns(q backupQuery, table string) ([]string, error) {
	rows, err := q.Query("SELECT name FROM pragma_table_info(?) ORDER BY cid", table)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(r scanner) (string, error) { var s string; err := r.Scan(&s); return s, err })
}

type backupInsert func([]any) error

func walkSnapshot(q backupQuery, table string, write backupInsert) error {
	cols, err := snapshotColumns(q, table)
	if err != nil {
		return err
	}
	rows, err := q.Query("SELECT " + strings.Join(cols, ",") + " FROM " + table + " ORDER BY rowid")
	if err != nil {
		return err
	}
	defer rows.Close()
	values := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range values {
		ptrs[i] = &values[i]
	}
	for rows.Next() {
		if err = rows.Scan(ptrs...); err != nil {
			return err
		}
		for _, v := range values {
			if x, ok := v.(string); ok && !utf8.ValidString(x) {
				return errArchive
			}
		}
		if err = write(values); err != nil {
			return err
		}
	}
	return rows.Err()
}

func readSnapshotRows(r io.Reader, insert backupInsert) error {
	lines := bufio.NewScanner(r)
	lines.Buffer(make([]byte, 4096), 16<<20)
	// 同一张表复用解码缓冲区。只暴露当前行，并核对消费字节数，拒绝尾随值和跨行拼接。
	var input bytes.Reader
	d := json.NewDecoder(&input)
	d.UseNumber()
	for lines.Scan() {
		line := bytes.Trim(lines.Bytes(), " \t\r\n")
		if len(line) == 0 || line[0] != '[' || !utf8.Valid(line) {
			return errArchive
		}
		input.Reset(line)
		end := d.InputOffset() + int64(len(line))
		var row []any
		if d.Decode(&row) != nil || d.InputOffset() != end {
			return errArchive
		}
		for i, v := range row {
			switch x := v.(type) {
			case json.Number:
				if n, e := x.Int64(); e == nil {
					row[i] = n
				} else if f, e := x.Float64(); e == nil {
					row[i] = f
				} else {
					return errArchive
				}
			case string:
				if strings.ContainsRune(x, 0) {
					return errArchive
				}
			case nil:
			default:
				return errArchive
			}
		}
		if err := insert(row); err != nil {
			return err
		}
	}
	return lines.Err()
}

func loadSnapshot(tx *sql.Tx, version int, read func(string, backupInsert) error) error {
	tables := snapshotTables(version)
	for i := len(tables) - 1; i >= 0; i-- {
		if _, err := tx.Exec("DELETE FROM " + tables[i]); err != nil {
			return err
		}
	}
	for _, table := range tables {
		// 插入正文触发的初始编辑时间不能覆盖原始记录。
		if table == "kb_document_edits" {
			if _, err := tx.Exec("DELETE FROM kb_document_edits"); err != nil {
				return err
			}
		}
		cols, err := snapshotColumns(tx, table)
		if err != nil || len(cols) == 0 {
			return errArchive
		}
		stmt, err := tx.Prepare("INSERT INTO " + table + "(" + strings.Join(cols, ",") + ") VALUES(?" + strings.Repeat(",?", len(cols)-1) + ")")
		if err != nil {
			return err
		}
		err = read(table, func(values []any) error {
			if len(values) != len(cols) {
				return errArchive
			}
			_, e := stmt.Exec(values...)
			return e
		})
		stmt.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", table, err)
		}
	}
	if version >= 7 {
		if _, err := tx.Exec("DELETE FROM kb_link_pending"); err != nil {
			return err
		}
	}
	return nil
}

func checkDatabase(ctx context.Context, q *sql.DB) error {
	var msg string
	if err := q.QueryRowContext(ctx, "PRAGMA integrity_check(1)").Scan(&msg); err != nil || msg != "ok" {
		return errArchive
	}
	var ok bool
	if err := q.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM pragma_foreign_key_check)").Scan(&ok); err != nil || !ok {
		return errArchive
	}
	return nil
}

func validateSnapshot(db *sql.DB) error {
	return validateSnapshotContext(context.Background(), db)
}

func validateSnapshotContext(ctx context.Context, db *sql.DB) error {
	if err := checkDatabase(ctx, db); err != nil {
		return err
	}
	var valid bool
	err := db.QueryRowContext(ctx, `WITH RECURSIVE tree(id,h) AS (
 SELECT id,1 FROM kb_nodes WHERE parent_id IS NULL UNION ALL
 SELECT n.id,t.h+1 FROM kb_nodes n JOIN tree t ON t.id=n.parent_id WHERE t.h<64)
 SELECT (SELECT count(*) FROM tree)=(SELECT count(*) FROM kb_nodes)
 AND NOT EXISTS(SELECT 1 FROM kb_nodes n JOIN kb_nodes p ON p.id=n.parent_id WHERE p.kind<>'folder' OR (p.deleted_at IS NOT NULL AND n.deleted_at IS NULL))
 AND NOT EXISTS(SELECT 1 FROM kb_nodes n LEFT JOIN kb_recycle_paths r ON r.node_id=n.id
 LEFT JOIN kb_nodes p ON p.id=n.parent_id WHERE (n.deleted_at IS NULL)<>(r.node_id IS NULL)
 OR (n.delete_batch<>n.id AND (p.delete_batch IS NOT n.delete_batch OR p.deleted_at IS NOT n.deleted_at)))
 AND NOT EXISTS(SELECT 1 FROM kb_nodes n LEFT JOIN kb_documents d ON n.id=d.node_id WHERE (n.kind='document')<>(d.node_id IS NOT NULL))
 AND (SELECT count(*) FROM kb_document_edits)=(SELECT count(*) FROM kb_documents)
 AND (SELECT count(*) FROM kb_daily_settings)=1 AND (SELECT count(*) FROM kb_visit_clock)=1
 AND (SELECT count(*) FROM kb_edit_coverage)=1
 AND NOT EXISTS(SELECT 1 FROM kb_attachments WHERE deleted_at IS NOT NULL)
 AND NOT EXISTS(SELECT 1 FROM kb_versions v JOIN kb_nodes n ON v.node_id=n.id WHERE v.revision>n.revision)
 AND NOT EXISTS(SELECT 1 FROM kb_ai_summaries a JOIN kb_nodes n ON a.node_id=n.id WHERE a.revision>n.revision)
 AND (SELECT count(*) FROM kb_ai_templates)<=100
 AND NOT EXISTS(SELECT 1 FROM kb_ai_message_sources GROUP BY message_id HAVING count(*)<>max(number))
 AND NOT EXISTS(SELECT 1 FROM kb_daily_notes WHERE date(day) IS NOT day)
 AND NOT EXISTS(SELECT 1 FROM kb_document_links l JOIN kb_documents d ON d.node_id=l.source_id
 WHERE byte_offset<0 OR length(raw)<5 OR substr(cast(d.body AS blob),byte_offset+1,length(cast(raw AS blob)))<>cast(raw AS blob))`).Scan(&valid)
	if err != nil || !valid {
		return errArchive
	}
	for _, name := range []string{"kb_documents", "kb_versions", "kb_notes", "kb_templates"} {
		if db.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM "+name+" WHERE length(cast(body AS blob))>?)", maxBody).Scan(&valid) != nil || !valid {
			return errArchive
		}
	}
	for _, name := range []string{"kb_books", "kb_nodes", "kb_tags", "kb_notes", "kb_ai_templates", "kb_ai_sessions", "kb_templates"} {
		if db.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT 1 FROM "+name+" WHERE length(id) NOT BETWEEN 1 AND 128 OR id GLOB '*[^a-zA-Z0-9_-]*')").Scan(&valid) != nil || !valid {
			return errArchive
		}
	}
	if err := validateRAGHistory(db); err != nil {
		return err
	}
	if err := validateTemplates(db); err != nil {
		return err
	}
	return validateRelations(ctx, db)
}

// 在临时库复用保存时的解析器。只比较引用语义，回滚触发器对保护期和创建时间的改动。
func validateRelations(ctx context.Context, db *sql.DB) error {
	// 临时库同步回滚后才能安全移除文件，耗时查询单独传入 ctx。
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `CREATE TEMP VIEW refs AS
 SELECT 'd' AS kind,node_id AS owner,0 AS rev,attachment_id,lines FROM kb_document_attachments
 UNION ALL SELECT 'v',node_id,revision,attachment_id,lines FROM kb_version_attachments
 UNION ALL SELECT 'n',note_id,0,attachment_id,lines FROM kb_note_attachments
 UNION ALL SELECT 't',template_id,0,attachment_id,lines FROM kb_template_attachments;
 CREATE TEMP VIEW links AS SELECT source_id,byte_offset,target_id,raw,label,section,line,context FROM kb_document_links;
 CREATE TEMP TABLE old_refs AS SELECT * FROM refs;
 CREATE TEMP TABLE old_links AS SELECT * FROM links;
 CREATE TEMP TABLE aliases AS SELECT count(*) AS n FROM kb_link_aliases;
 DELETE FROM kb_document_attachments;
 DELETE FROM kb_version_attachments;
 DELETE FROM kb_note_attachments;
 DELETE FROM kb_template_attachments;
 DELETE FROM kb_document_links`)
	if err != nil {
		return errArchive
	}
	rows, err := tx.QueryContext(ctx, `SELECT 'd',node_id,0,body FROM kb_documents WHERE instr(body,'[[')>0 OR instr(body,'assets/')>0
 UNION ALL SELECT 'v',node_id,revision,body FROM kb_versions WHERE instr(body,'assets/')>0
 UNION ALL SELECT 'n',id,0,body FROM kb_notes WHERE instr(body,'assets/')>0
 UNION ALL SELECT 't',id,0,body FROM kb_templates WHERE instr(body,'assets/')>0`)
	if err != nil {
		return errArchive
	}
	defer rows.Close()
	for rows.Next() {
		var kind, id, body string
		var rev int64
		if rows.Scan(&kind, &id, &rev, &body) != nil || updateRefs(tx, id, rev, body, kind) != nil {
			return errArchive
		}
		if kind == "d" && syncLinks(tx, id, body) != nil {
			return errArchive
		}
	}
	if rows.Err() != nil {
		return errArchive
	}
	var same bool
	err = tx.QueryRowContext(ctx, `SELECT (SELECT n FROM aliases)=(SELECT count(*) FROM kb_link_aliases)
 AND NOT EXISTS(SELECT * FROM refs EXCEPT SELECT * FROM old_refs)
 AND NOT EXISTS(SELECT * FROM old_refs EXCEPT SELECT * FROM refs)
 AND NOT EXISTS(SELECT * FROM links EXCEPT SELECT * FROM old_links)
 AND NOT EXISTS(SELECT * FROM old_links EXCEPT SELECT * FROM links)`).Scan(&same)
	if err != nil || !same {
		return errArchive
	}
	return nil
}

func applySnapshot(tx *sql.Tx, stage *sql.DB, version int) error {
	if err := loadSnapshot(tx, version, func(table string, put backupInsert) error {
		return walkSnapshot(stage, table, put)
	}); err != nil {
		return err
	}
	// 保留历史修订号，当前修订号前移；跨重启的旧请求还必须通过新实例标识校验。
	now := time.Now().UnixMilli()
	// 仅当摘要对应备份里的当前正文时同步前移。过期摘要继续保留旧修订号。
	if _, err := tx.Exec(`UPDATE kb_ai_summaries SET revision=max(revision+1,?)
 WHERE revision=(SELECT revision FROM kb_nodes WHERE id=kb_ai_summaries.node_id)`, now); err != nil {
		return err
	}
	for _, name := range []string{"kb_books", "kb_nodes", "kb_notes", "kb_daily_settings", "kb_templates"} {
		if _, err := tx.Exec("UPDATE "+name+" SET revision=max(revision+1,?)", now); err != nil {
			return err
		}
	}
	// 删除旧策略时外键级联清空授权。恢复时保留 deny，远程使用须在目标端重新授权。
	if _, err := tx.Exec(`UPDATE kb_ai_book_policies SET mode='local' WHERE mode='selected';
 UPDATE kb_books SET tree_revision=revision+tree_revision;
 UPDATE kb_scope SET instance_id='restored-'||lower(hex(randomblob(16))) WHERE id=1`); err != nil {
		return err
	}
	if _, err := storage.SyncKnowledgeSearch(tx, true); err != nil {
		return err
	}
	var ok bool
	if err := tx.QueryRow("SELECT NOT EXISTS(SELECT 1 FROM pragma_foreign_key_check WHERE [table] GLOB 'kb_*')").Scan(&ok); err != nil || !ok {
		return errArchive
	}
	return nil
}
