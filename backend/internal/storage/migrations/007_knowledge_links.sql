-- 原始 Markdown 保留不变。来源文档内的标题首次绑定后不会因重命名或恢复历史而改投同名文档。
CREATE TABLE kb_link_aliases(
    source_id TEXT NOT NULL REFERENCES kb_documents(node_id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    target_id TEXT,
    PRIMARY KEY(source_id,name)
);
CREATE INDEX kb_link_titles ON kb_nodes(title) WHERE kind='document' AND deleted_at IS NULL;

-- target_id 允许指向不存在的 ID，避免硬删除或外部导入时丢掉失效引用。
CREATE TABLE kb_document_links(
    source_id TEXT NOT NULL REFERENCES kb_documents(node_id) ON DELETE CASCADE,
    byte_offset INTEGER NOT NULL,
    target_id TEXT,
    raw TEXT NOT NULL,
    label TEXT NOT NULL,
    section TEXT NOT NULL,
    line INTEGER NOT NULL,
    context TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY(source_id,byte_offset)
);
CREATE INDEX kb_links_target ON kb_document_links(target_id,source_id);

CREATE TABLE kb_link_pending(
    node_id TEXT PRIMARY KEY NOT NULL REFERENCES kb_documents(node_id) ON DELETE CASCADE
);
INSERT INTO kb_link_pending SELECT node_id FROM kb_documents WHERE instr(body,'[[')>0;
CREATE TRIGGER kb_links_insert AFTER INSERT ON kb_documents WHEN instr(NEW.body,'[[')>0 BEGIN
    INSERT OR IGNORE INTO kb_link_pending VALUES(NEW.node_id);
END;
CREATE TRIGGER kb_links_update AFTER UPDATE OF body ON kb_documents
    WHEN NEW.body<>OLD.body AND (instr(NEW.body,'[[')>0 OR instr(OLD.body,'[[')>0) BEGIN
    INSERT OR IGNORE INTO kb_link_pending VALUES(NEW.node_id);
END;
