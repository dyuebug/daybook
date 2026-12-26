-- 笔记独立于目录。request_id 去重首次提交，document_id 固定第一次转换结果。
CREATE TABLE kb_notes(
    id TEXT PRIMARY KEY NOT NULL,
    request_id TEXT NOT NULL UNIQUE,
    body TEXT NOT NULL,
    pinned INTEGER NOT NULL DEFAULT 0 CHECK(pinned IN (0,1)),
    revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    deleted_at INTEGER,
    document_id TEXT UNIQUE REFERENCES kb_documents(node_id) ON DELETE SET NULL
);
CREATE INDEX kb_notes_timeline ON kb_notes(pinned DESC,created_at DESC,id) WHERE deleted_at IS NULL;
CREATE INDEX kb_notes_trash ON kb_notes(deleted_at DESC,id) WHERE deleted_at IS NOT NULL;
CREATE TABLE kb_note_tags(
    note_id TEXT NOT NULL REFERENCES kb_notes(id) ON DELETE CASCADE,
    tag_id TEXT NOT NULL REFERENCES kb_tags(id) ON DELETE CASCADE,
    PRIMARY KEY(note_id,tag_id)
);
CREATE INDEX kb_tag_notes ON kb_note_tags(tag_id,note_id);
CREATE TABLE kb_note_attachments(
    note_id TEXT NOT NULL REFERENCES kb_notes(id) ON DELETE CASCADE,
    attachment_id TEXT NOT NULL REFERENCES kb_attachments(id),
    lines TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY(note_id,attachment_id)
);
CREATE INDEX kb_attachment_notes ON kb_note_attachments(attachment_id,note_id);
CREATE TRIGGER kb_note_unlinked AFTER DELETE ON kb_note_attachments BEGIN
    UPDATE kb_attachments SET updated_at=CAST(unixepoch('subsec')*1000 AS INTEGER) WHERE id=OLD.attachment_id;
END;
