package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
)

func (p *integrityReport) checkIndexes(ctx context.Context, tx *sql.Tx) error {
	err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM kb_documents),
 (SELECT count(*) FROM kb_search_rows WHERE dirty=1),(SELECT count(*) FROM kb_link_pending),
 EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='kb_document_fts')`).
		Scan(&p.Documents, &p.PendingSearch, &p.PendingLinks, &p.FTSAvailable)
	if err != nil {
		return err
	}
	if p.PendingSearch > 0 {
		p.add("warning", "pending_search", "index", "", "存在尚未同步的搜索记录")
	}
	if p.PendingLinks > 0 {
		p.add("warning", "pending_links", "index", "", "存在尚未同步的双向链接")
	}
	// 不触发同步或重建。FTS 无正文副本，只核对持久映射、待更新标记及索引行双向覆盖。
	checks := []struct{ code, kind, message, query string }{
		{"invalid_tag", "document", "文档标签指向不存在的文档或标签", `SELECT DISTINCT r.node_id FROM kb_document_tags r
 LEFT JOIN kb_documents d USING(node_id) LEFT JOIN kb_tags t ON t.id=r.tag_id WHERE t.id IS NULL OR d.node_id IS NULL`},
		{"invalid_tag", "note", "笔记标签指向不存在的笔记或标签", `SELECT DISTINCT r.note_id FROM kb_note_tags r
 LEFT JOIN kb_notes n ON n.id=r.note_id LEFT JOIN kb_tags t ON t.id=r.tag_id WHERE t.id IS NULL OR n.id IS NULL`},
		{"foreign_key", "table", "知识库表存在失效外键", `SELECT DISTINCT s.name FROM sqlite_schema s
 CROSS JOIN pragma_foreign_key_check(s.name) f WHERE s.type='table' AND s.name GLOB 'kb_*'
 AND s.name NOT IN ('kb_document_tags','kb_note_tags')`},
		{"history_future", "document", "历史版本超出当前修订号", `SELECT DISTINCT n.id FROM kb_versions v JOIN kb_nodes n ON n.id=v.node_id WHERE v.revision>n.revision`},
		// 首次编辑才产生历史，移动也会改变 revision。仅在有已记录的编辑事件时检查历史是否全部丢失。
		{"history_missing", "document", "有正文或标题编辑记录，却没有任何历史版本", `SELECT d.node_id FROM kb_documents d
 WHERE EXISTS(SELECT 1 FROM kb_edit_events e WHERE e.node_id=d.node_id)
 AND NOT EXISTS(SELECT 1 FROM kb_versions v WHERE v.node_id=d.node_id)`},
		{"missing_edit", "document", "文档缺少最后编辑记录", `SELECT d.node_id FROM kb_documents d LEFT JOIN kb_document_edits e USING(node_id) WHERE e.node_id IS NULL`},
		{"search_mapping", "document", "搜索映射与文档不一致", `SELECT node_id FROM kb_documents LEFT JOIN kb_search_rows USING(node_id) WHERE seq IS NULL
 UNION ALL SELECT r.node_id FROM kb_search_rows r LEFT JOIN kb_documents d USING(node_id) WHERE r.dirty=0 AND d.node_id IS NULL`},
	}
	if p.FTSAvailable {
		err = p.issueRows(ctx, tx, "error", "fts_mismatch", "document", "搜索倒排索引与映射行不一致", `SELECT r.node_id FROM kb_search_rows r
 LEFT JOIN kb_document_fts f ON f.rowid=r.seq WHERE r.dirty=0 AND f.rowid IS NULL
 UNION ALL SELECT '' FROM kb_document_fts f LEFT JOIN kb_search_rows r ON r.seq=f.rowid WHERE r.seq IS NULL`)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			p.FTSAvailable = false
			p.add("warning", "fts_unreadable", "index", "", "搜索索引无法读取，请检查当前驱动或索引状态")
		}
	} else {
		p.add("warning", "fts_unavailable", "index", "", "未启用全文索引，仅检查搜索映射")
	}
	for _, check := range checks {
		if err = p.issueRows(ctx, tx, "error", check.code, check.kind, check.message, check.query); err != nil {
			return err
		}
	}
	// 标题重名、目标被删除均可留下失效链接。它们需要人工核对，不等同于数据库损坏。
	return p.issueRows(ctx, tx, "warning", "broken_link", "document", "有未绑定或指向不可见文档的内部链接", `SELECT DISTINCT l.source_id FROM kb_document_links l
 JOIN kb_visible_edits v ON v.id=l.source_id LEFT JOIN kb_visible_edits dest ON dest.id=l.target_id
 WHERE dest.id IS NULL AND NOT EXISTS(SELECT 1 FROM kb_link_pending p WHERE p.node_id=l.source_id)`)
}

func (p *integrityReport) issueRows(ctx context.Context, tx *sql.Tx, level, code, kind, message, query string) error {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		p.add(level, code, kind, id, message)
	}
	return rows.Err()
}

// 对每个有标记或已有关系的正文只传输一次，不在 Go 中保留全库正文或执行逐篇查询。
// 关联子查询按已有的复合主键读取，SQLite 逐行构造本篇的关系摘要。
const integrityRefs = `SELECT 'document',d.node_id,d.body,
 (SELECT json_group_object(attachment_id,lines) FROM kb_document_attachments WHERE node_id=d.node_id),
 (SELECT json_group_array(json_object('Offset',byte_offset,'ID',coalesce(target_id,''),'Raw',raw,
   'Label',label,'Section',section,'Line',line,'Context',context) ORDER BY byte_offset)
   FROM kb_document_links WHERE source_id=d.node_id),
 (SELECT json_group_object(name,coalesce(target_id,'')) FROM kb_link_aliases WHERE source_id=d.node_id),
 EXISTS(SELECT 1 FROM kb_link_pending WHERE node_id=d.node_id)
 FROM kb_documents d WHERE instr(body,'[[')>0 OR instr(body,'assets/')>0
 OR EXISTS(SELECT 1 FROM kb_document_attachments WHERE node_id=d.node_id)
 OR EXISTS(SELECT 1 FROM kb_document_links WHERE source_id=d.node_id)
 UNION ALL SELECT 'version',v.node_id,v.body,
 (SELECT json_group_object(attachment_id,lines) FROM kb_version_attachments WHERE node_id=v.node_id AND revision=v.revision),
 '[]','{}',0 FROM kb_versions v WHERE instr(body,'assets/')>0
 OR EXISTS(SELECT 1 FROM kb_version_attachments WHERE node_id=v.node_id AND revision=v.revision)
 UNION ALL SELECT 'note',n.id,n.body,(SELECT json_group_object(attachment_id,lines) FROM kb_note_attachments WHERE note_id=n.id),
 '[]','{}',0 FROM kb_notes n WHERE instr(body,'assets/')>0 OR EXISTS(SELECT 1 FROM kb_note_attachments WHERE note_id=n.id)
 UNION ALL SELECT 'template',t.id,t.body,(SELECT json_group_object(attachment_id,lines) FROM kb_template_attachments WHERE template_id=t.id),
 '[]','{}',0 FROM kb_templates t WHERE instr(body,'assets/')>0 OR EXISTS(SELECT 1 FROM kb_template_attachments WHERE template_id=t.id)`

func (p *integrityReport) checkReferences(ctx context.Context, tx *sql.Tx, assets map[string]integrityAsset) error {
	rows, err := tx.QueryContext(ctx, integrityRefs)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, id, body string
		var lines, links, aliases []byte
		var pending bool
		if err = rows.Scan(&kind, &id, &body, &lines, &links, &aliases, &pending); err != nil {
			return err
		}
		if kind == "document" && !pending && !consistentLinks(body, links, aliases) {
			p.add("error", "link_mismatch", kind, id, "双向链接与 Markdown 或已绑定的标题不一致")
		}
		if strings.Contains(body, "assets/") || len(lines) > 2 {
			p.checkAttachmentRefs(kind, id, body, lines, assets)
		}
	}
	return rows.Err()
}

func consistentLinks(body string, links, aliases []byte) bool {
	var stored []sourceLink
	var names map[string]string
	if json.Unmarshal(links, &stored) != nil || json.Unmarshal(aliases, &names) != nil {
		return false
	}
	parsed := parseLinks(body)
	if len(parsed) != len(stored) {
		return false
	}
	for i, l := range parsed {
		if l.Name != "" {
			target, ok := names[l.Name]
			if !ok {
				return false
			}
			l.Name, l.ID = "", target
		}
		if l != stored[i] {
			return false
		}
	}
	return true
}

func (p *integrityReport) checkAttachmentRefs(kind, id, body string, lines []byte, assets map[string]integrityAsset) {
	var stored map[string]string
	invalid := json.Unmarshal(lines, &stored) != nil
	unknown := false
	for path, want := range attachmentPositions(body) {
		asset, ok := assets[strings.TrimPrefix(path, "assets/")]
		if !ok {
			unknown = true
			continue
		}
		var got []int
		if asset.removing || json.Unmarshal([]byte(stored[asset.id]), &got) != nil || !slices.Equal(got, want) {
			invalid = true
		}
		delete(stored, asset.id)
	}
	if invalid || len(stored) > 0 {
		p.add("error", "attachment_mismatch", kind, id, "附件关联、引用行号或删除状态不一致")
	}
	if unknown {
		p.add("warning", "unknown_asset", kind, id, "存在未登记的附件路径，也可能是 Markdown 示例")
	}
}
