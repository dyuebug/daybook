-- 仅保留用户确认保存的摘要。正文更新时保留原 revision 供界面提示过期。
CREATE TABLE kb_ai_summaries(
    node_id TEXT PRIMARY KEY NOT NULL REFERENCES kb_documents(node_id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK(revision > 0),
    content TEXT NOT NULL CHECK(length(CAST(content AS BLOB)) BETWEEN 1 AND 98304),
    model TEXT NOT NULL CHECK(length(model) BETWEEN 1 AND 200),
    generated_at INTEGER NOT NULL CHECK(generated_at BETWEEN 1 AND 8640000000000000)
);

-- 只存用户指令，系统预设来自客户端。模型配置与密钥仍在受保护的 prefs。
CREATE TABLE kb_ai_templates(
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL CHECK(length(name) BETWEEN 1 AND 80),
    content TEXT NOT NULL CHECK(length(CAST(content AS BLOB)) BETWEEN 1 AND 16384)
);
