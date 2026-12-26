-- 文件保存在数据目录中，路径只由随机 ID 和已校验扩展名生成。
CREATE TABLE kb_attachments(
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL,
    ext TEXT NOT NULL,
    mime TEXT NOT NULL,
    size INTEGER NOT NULL CHECK(size>0),
    sha256 TEXT NOT NULL,
    width INTEGER NOT NULL,
    height INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    deleted_at INTEGER,
    path TEXT GENERATED ALWAYS AS ('assets/' || id || '.' || ext) VIRTUAL UNIQUE
);
CREATE INDEX kb_attachment_time ON kb_attachments(created_at,id);
CREATE INDEX kb_attachment_size ON kb_attachments(size,id);

-- 仅保留已清理的随机路径，防止离线草稿稍后写入失效链接。
CREATE TABLE kb_removed_attachments(
    path TEXT PRIMARY KEY NOT NULL,
    deleted_at INTEGER NOT NULL
);
CREATE TRIGGER kb_record_removed BEFORE DELETE ON kb_attachments BEGIN
    INSERT INTO kb_removed_attachments(path,deleted_at)
    VALUES(OLD.path,coalesce(OLD.deleted_at,CAST(unixepoch('subsec')*1000 AS INTEGER)));
END;

CREATE TABLE kb_document_attachments(
    node_id TEXT NOT NULL REFERENCES kb_documents(node_id) ON DELETE CASCADE,
    attachment_id TEXT NOT NULL REFERENCES kb_attachments(id),
    lines TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY(node_id,attachment_id)
);
CREATE INDEX kb_attachment_docs ON kb_document_attachments(attachment_id,node_id);

CREATE TABLE kb_version_attachments(
    node_id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    attachment_id TEXT NOT NULL REFERENCES kb_attachments(id),
    lines TEXT NOT NULL,
    PRIMARY KEY(node_id,revision,attachment_id),
    FOREIGN KEY(node_id,revision) REFERENCES kb_versions(node_id,revision) ON DELETE CASCADE
);
CREATE INDEX kb_attachment_versions ON kb_version_attachments(attachment_id,node_id,revision);

-- 即便历史快照通过外键级联裁剪，也重新开始保护期。
CREATE TRIGGER kb_doc_unlinked AFTER DELETE ON kb_document_attachments BEGIN
    UPDATE kb_attachments SET updated_at=CAST(unixepoch('subsec')*1000 AS INTEGER) WHERE id=OLD.attachment_id;
END;
CREATE TRIGGER kb_version_unlinked AFTER DELETE ON kb_version_attachments BEGIN
    UPDATE kb_attachments SET updated_at=CAST(unixepoch('subsec')*1000 AS INTEGER) WHERE id=OLD.attachment_id;
END;
