-- 日期是单人实例的业务键。更改默认知识库、标题或父目录不更改日期关联。
CREATE TABLE kb_daily_notes (
    day TEXT PRIMARY KEY NOT NULL CHECK(length(day)=10),
    node_id TEXT NOT NULL UNIQUE REFERENCES kb_documents(node_id) ON DELETE CASCADE
);
CREATE TABLE kb_daily_settings (
    id INTEGER PRIMARY KEY CHECK(id=1),
    book_id TEXT REFERENCES kb_books(id) ON DELETE SET NULL,
    timezone TEXT NOT NULL DEFAULT '',
    template TEXT,
    revision INTEGER NOT NULL DEFAULT 1
);
INSERT INTO kb_daily_settings(id) VALUES(1);
