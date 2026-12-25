-- 知识库时间统一用 Unix 毫秒。删除知识库只隐藏其内容，保留各节点的原始删除批次。
CREATE TABLE kb_books(
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL CHECK(length(trim(name)) > 0),
    description TEXT NOT NULL,
    icon TEXT NOT NULL,
    color TEXT NOT NULL,
    sort_order INTEGER NOT NULL CHECK(sort_order > 0),
    revision INTEGER NOT NULL CHECK(revision > 0),
    tree_revision INTEGER NOT NULL CHECK(tree_revision > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    deleted_at INTEGER
);
CREATE INDEX kb_books_order ON kb_books(deleted_at,sort_order,id);

CREATE TABLE kb_nodes(
    id TEXT PRIMARY KEY NOT NULL,
    book_id TEXT NOT NULL REFERENCES kb_books(id),
    parent_id TEXT CHECK(parent_id <> id),
    kind TEXT NOT NULL CHECK(kind IN ('folder','document')),
    title TEXT NOT NULL CHECK(length(trim(title)) > 0),
    sort_order INTEGER NOT NULL CHECK(sort_order > 0),
    revision INTEGER NOT NULL CHECK(revision > 0),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    deleted_at INTEGER,
    delete_batch TEXT,
    CHECK((deleted_at IS NULL) = (delete_batch IS NULL)),
    UNIQUE(book_id,id),
    -- 允许事务内分步移动整棵子树，提交时父子节点必须属于同一知识库。
    FOREIGN KEY(book_id,parent_id) REFERENCES kb_nodes(book_id,id) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX kb_nodes_order ON kb_nodes(book_id,parent_id,deleted_at,sort_order,id);
CREATE INDEX kb_nodes_batch ON kb_nodes(delete_batch) WHERE delete_batch IS NOT NULL;
CREATE INDEX kb_nodes_trash ON kb_nodes(book_id,deleted_at DESC,id)
    WHERE deleted_at IS NOT NULL AND delete_batch=id;

CREATE TABLE kb_documents(
    node_id TEXT PRIMARY KEY NOT NULL REFERENCES kb_nodes(id),
    body TEXT NOT NULL
);
