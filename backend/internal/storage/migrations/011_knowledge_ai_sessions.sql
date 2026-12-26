-- 仅记录用户主动保留的问答。每条消息是一轮完整问答，不保存失败或中断的半条回复。
CREATE TABLE kb_ai_sessions(
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL CHECK(length(trim(name)) BETWEEN 1 AND 200),
    updated_at INTEGER NOT NULL CHECK(updated_at > 0)
);
CREATE INDEX kb_ai_sessions_recent ON kb_ai_sessions(updated_at DESC,id);

CREATE TABLE kb_ai_messages(
    id INTEGER PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES kb_ai_sessions(id) ON DELETE CASCADE,
    turn TEXT NOT NULL CHECK(length(CAST(turn AS BLOB)) BETWEEN 1 AND 7340032)
);
CREATE INDEX kb_ai_messages_session ON kb_ai_messages(session_id,id);

-- 保存发送时的证据，文档移动或删除后仍可辨认历史来源。只随会话删除级联清除。
CREATE TABLE kb_ai_message_sources(
    message_id INTEGER NOT NULL REFERENCES kb_ai_messages(id) ON DELETE CASCADE,
    number INTEGER NOT NULL CHECK(number BETWEEN 1 AND 8),
    chunk_id TEXT NOT NULL,
    node_id TEXT NOT NULL,
    book_id TEXT NOT NULL,
    book_name TEXT NOT NULL,
    title TEXT NOT NULL,
    section TEXT NOT NULL,
    excerpt TEXT NOT NULL CHECK(length(CAST(excerpt AS BLOB)) BETWEEN 1 AND 1048576),
    revision INTEGER NOT NULL CHECK(revision > 0),
    updated_at INTEGER NOT NULL,
    ordinal INTEGER NOT NULL CHECK(ordinal >= 0),
    PRIMARY KEY(message_id,number)
);

CREATE TABLE kb_ai_book_policies(
    book_id TEXT PRIMARY KEY NOT NULL REFERENCES kb_books(id) ON DELETE CASCADE,
    mode TEXT NOT NULL CHECK(mode IN ('deny','local','selected'))
);

-- 授权绑定到本机具体服务和模型，不进入可下载的知识库逻辑备份。
CREATE TABLE kb_ai_book_grants(
    book_id TEXT NOT NULL REFERENCES kb_ai_book_policies(book_id) ON DELETE CASCADE,
    model_id TEXT NOT NULL,
    destination TEXT NOT NULL CHECK(length(destination)=64),
    PRIMARY KEY(book_id,model_id)
);
