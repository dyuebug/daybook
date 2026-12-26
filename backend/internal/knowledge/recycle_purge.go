package knowledge

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"

	"daybook/backend/internal/storage"
)

type recycleStats struct {
	Books       int    `json:"books"`
	Folders     int    `json:"folders"`
	Documents   int    `json:"documents"`
	Notes       int    `json:"notes"`
	Attachments int    `json:"attachments"`
	Batches     int    `json:"batches"`
	Token       string `json:"token"`
	refs        string
}

const purgeSet = `WITH RECURSIVE picked(kind,id) AS (
 SELECT value->>'kind',value->>'id' FROM json_each(?1)
), removed(id) AS (
 SELECT id FROM picked WHERE kind IN ('document','folder')
 UNION SELECT id FROM kb_nodes WHERE book_id IN (SELECT id FROM picked WHERE kind='book')
 UNION SELECT n.id FROM kb_nodes n JOIN removed r ON n.parent_id=r.id
), notes(id) AS (SELECT id FROM picked WHERE kind='note'),
 books(id) AS (SELECT id FROM picked WHERE kind='book') `

func recycleImpact(tx *sql.Tx, p recycleInput) (recycleStats, error) {
	refs, err := recycleSelection(tx, p, false)
	if err != nil {
		return recycleStats{}, err
	}
	data, err := json.Marshal(refs)
	if err != nil {
		return recycleStats{}, err
	}
	rows, err := tx.Query(purgeSet+`, files(id) AS (
 SELECT attachment_id FROM kb_document_attachments WHERE node_id IN removed
 UNION SELECT attachment_id FROM kb_version_attachments WHERE node_id IN removed
 UNION SELECT attachment_id FROM kb_note_attachments WHERE note_id IN notes
)
SELECT kind,id,revision,coalesce(delete_batch=id,0) FROM kb_nodes WHERE id IN removed
 UNION ALL SELECT 'attachment',id,0,0 FROM files
 ORDER BY 1,2`, string(data))
	if err != nil {
		return recycleStats{}, err
	}
	defer rows.Close()
	result := recycleStats{refs: string(data)}
	for _, r := range refs {
		switch r.Kind {
		case "book":
			result.Books++
		case "note":
			result.Notes++
		}
	}
	// 确认绑定到实际选择、后代和去重后的附件集合。预览之后任何批次变化都要求重新确认。
	h := sha256.New()
	h.Write(data)
	enc := json.NewEncoder(h)
	if err = enc.Encode(p.All); err != nil {
		return result, err
	}
	for rows.Next() {
		var kind, id string
		var rev int64
		var batch int
		if err = rows.Scan(&kind, &id, &rev, &batch); err != nil {
			return result, err
		}
		if err = enc.Encode([]any{kind, id, rev, batch}); err != nil {
			return result, err
		}
		result.Batches += batch
		switch kind {
		case "document":
			result.Documents++
		case "folder":
			result.Folders++
		case "attachment":
			result.Attachments++
		}
	}
	result.Token = hex.EncodeToString(h.Sum(nil))
	return result, rows.Err()
}

func purgeRecycle(tx *sql.Tx, p recycleInput) (recycleStats, error) {
	if p.Confirm != "永久删除" || p.Token == "" {
		return recycleStats{}, errInput
	}
	result, err := recycleImpact(tx, p)
	if err != nil {
		return recycleStats{}, err
	}
	if result.Token != p.Token {
		return recycleStats{}, errConflict
	}
	// 外键清理文档、历史、笔记关联。仅解除附件引用，让附件管理重新计保护期。
	for _, statement := range []string{
		"DELETE FROM kb_notes WHERE id IN notes",
		"DELETE FROM kb_documents WHERE node_id IN removed",
		"DELETE FROM kb_nodes WHERE id IN removed",
		"DELETE FROM kb_books WHERE id IN books",
	} {
		if _, err = tx.Exec(purgeSet+statement, result.refs); err != nil {
			return recycleStats{}, err
		}
	}
	_, err = storage.EnsureKnowledgeSearch(tx, false)
	return result, err
}
