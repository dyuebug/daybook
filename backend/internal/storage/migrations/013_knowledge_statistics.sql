-- 归档只影响分组。保留原有知识库字段，旧逻辑备份可以按原列布局读回。
CREATE TABLE kb_book_archives(
    book_id TEXT PRIMARY KEY NOT NULL REFERENCES kb_books(id) ON DELETE CASCADE,
    archived_at INTEGER NOT NULL
);

-- 旧版本没有完整编辑事件。明确记录采集起点，不能从最后修改时间倒推。
CREATE TABLE kb_edit_coverage(
    id INTEGER PRIMARY KEY CHECK(id=1),
    since INTEGER NOT NULL CHECK(since>0),
    incomplete INTEGER NOT NULL DEFAULT 0 CHECK(incomplete IN (0,1))
);
INSERT INTO kb_edit_coverage(id,since) VALUES(1,CAST(unixepoch('subsec')*1000 AS INTEGER));
CREATE TABLE kb_edit_events(
    node_id TEXT NOT NULL REFERENCES kb_documents(node_id) ON DELETE CASCADE,
    edited_at INTEGER NOT NULL CHECK(edited_at>0)
);
CREATE INDEX kb_events_by_date ON kb_edit_events(edited_at,node_id);
CREATE INDEX kb_events_by_document ON kb_edit_events(node_id);

-- 按需缓存，仅在统计查询时读取正文。版本不符时忽略缓存；恢复或彻底删除后级联清空。
CREATE TABLE kb_body_metrics(
    node_id TEXT PRIMARY KEY NOT NULL REFERENCES kb_documents(node_id) ON DELETE CASCADE,
    revision INTEGER NOT NULL,
    characters INTEGER NOT NULL CHECK(characters>=0),
    digest BLOB NOT NULL CHECK(length(digest)=32)
);
CREATE INDEX kb_metrics_duplicates ON kb_body_metrics(digest,node_id) WHERE characters>0;
CREATE INDEX kb_created_documents ON kb_nodes(created_at,book_id) WHERE kind='document' AND deleted_at IS NULL;
CREATE INDEX kb_links_source_target ON kb_document_links(source_id,target_id);
