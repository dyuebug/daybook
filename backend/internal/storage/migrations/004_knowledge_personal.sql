-- 每个日序实例只有一位所有者。收藏和置顶互不影响，软删除不移除标记。
CREATE TABLE kb_favorites(
    node_id TEXT UNIQUE REFERENCES kb_documents(node_id) ON DELETE CASCADE,
    book_id TEXT UNIQUE REFERENCES kb_books(id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    CHECK((node_id IS NULL) <> (book_id IS NULL))
);
CREATE INDEX kb_favorites_time ON kb_favorites(created_at DESC);

CREATE TABLE kb_pins(
    node_id TEXT PRIMARY KEY NOT NULL REFERENCES kb_documents(node_id) ON DELETE CASCADE,
    sort_order INTEGER NOT NULL CHECK(sort_order>0)
);
CREATE INDEX kb_pins_order ON kb_pins(sort_order);

CREATE TABLE kb_recent_views(
    node_id TEXT PRIMARY KEY NOT NULL REFERENCES kb_documents(node_id) ON DELETE CASCADE,
    visited_at INTEGER NOT NULL,
    position REAL NOT NULL DEFAULT 0 CHECK(position BETWEEN 0 AND 1)
);
CREATE INDEX kb_recent_views_time ON kb_recent_views(visited_at DESC);

-- 同毫秒打开、清空后立刻重开也不能复用旧标签页的访问时间戳。
CREATE TABLE kb_visit_clock(
    id INTEGER PRIMARY KEY CHECK(id=1),
    last_ms INTEGER NOT NULL
);
INSERT INTO kb_visit_clock VALUES(1,0);

-- 旧数据仅留有节点更新时间。迁移后独立跟踪标题和正文，排除移动、软删除及恢复。
CREATE TABLE kb_document_edits(
    node_id TEXT PRIMARY KEY NOT NULL REFERENCES kb_documents(node_id) ON DELETE CASCADE,
    edited_at INTEGER NOT NULL
);
CREATE INDEX kb_document_edits_time ON kb_document_edits(edited_at DESC);
INSERT INTO kb_document_edits SELECT n.id,n.updated_at FROM kb_nodes n JOIN kb_documents d ON d.node_id=n.id;
CREATE TRIGGER kb_edit_create AFTER INSERT ON kb_documents BEGIN
    INSERT INTO kb_document_edits SELECT id,updated_at FROM kb_nodes WHERE id=NEW.node_id;
END;
CREATE TRIGGER kb_edit_title AFTER UPDATE OF title ON kb_nodes WHEN NEW.title<>OLD.title BEGIN
    UPDATE kb_document_edits SET edited_at=NEW.updated_at WHERE node_id=NEW.id;
END;
CREATE TRIGGER kb_edit_body AFTER UPDATE OF body ON kb_documents WHEN NEW.body<>OLD.body BEGIN
    UPDATE kb_document_edits SET edited_at=(SELECT updated_at FROM kb_nodes WHERE id=NEW.node_id)
    WHERE node_id=NEW.node_id;
END;

-- 首页各列表和置顶重排只读元数据，同时排除整个知识库和单独节点的软删除。
CREATE VIEW kb_visible_edits AS
    SELECT n.id,n.book_id,b.name AS book,n.title,n.kind,e.edited_at
    FROM kb_document_edits e
    JOIN kb_nodes n ON n.id=e.node_id
    JOIN kb_books b ON b.id=n.book_id
    WHERE n.deleted_at IS NULL AND b.deleted_at IS NULL;
