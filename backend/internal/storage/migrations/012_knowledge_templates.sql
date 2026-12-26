-- 内置正文随程序发布。只保存用户模板及所有类型的收藏。
CREATE TABLE kb_templates(
    id TEXT PRIMARY KEY NOT NULL CHECK(id NOT GLOB 'builtin-*'),
    name TEXT NOT NULL CHECK(length(trim(name)) BETWEEN 1 AND 200),
    category TEXT NOT NULL CHECK(length(trim(category)) BETWEEN 1 AND 200),
    body TEXT NOT NULL CHECK(length(CAST(body AS BLOB))<=2097152),
    revision INTEGER NOT NULL DEFAULT 1 CHECK(revision>0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE INDEX kb_templates_recent ON kb_templates(updated_at DESC,id);
CREATE TABLE kb_template_favorites(
    template_id TEXT PRIMARY KEY NOT NULL
);
CREATE TRIGGER kb_template_unfavorite AFTER DELETE ON kb_templates BEGIN
    DELETE FROM kb_template_favorites WHERE template_id=OLD.id;
END;
CREATE TABLE kb_template_attachments(
    template_id TEXT NOT NULL REFERENCES kb_templates(id) ON DELETE CASCADE,
    attachment_id TEXT NOT NULL REFERENCES kb_attachments(id),
    lines TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY(template_id,attachment_id)
);
CREATE INDEX kb_attachment_templates ON kb_template_attachments(attachment_id,template_id);
CREATE TRIGGER kb_template_unlinked AFTER DELETE ON kb_template_attachments BEGIN
    UPDATE kb_attachments SET updated_at=CAST(unixepoch('subsec')*1000 AS INTEGER) WHERE id=OLD.attachment_id;
END;
