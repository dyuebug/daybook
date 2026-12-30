-- 任务迁移 v11 的独立增量。完成/归档不删除关系，永久删除时由外键清理。
CREATE TABLE task_dependencies (
    record_id INTEGER NOT NULL REFERENCES task_meta(record_id) ON DELETE CASCADE,
    predecessor_id INTEGER NOT NULL REFERENCES task_meta(record_id) ON DELETE CASCADE,
    PRIMARY KEY(record_id, predecessor_id),
    CHECK(record_id <> predecessor_id)
) WITHOUT ROWID;
CREATE INDEX task_dependents ON task_dependencies(predecessor_id, record_id);

-- 模板为用户明确保存的结构快照，删除源任务后仍能独立使用。
CREATE TABLE task_templates (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL CHECK(length(name) BETWEEN 1 AND 120),
    kind TEXT NOT NULL CHECK(kind IN ('task', 'list')),
    content TEXT NOT NULL CHECK(json_valid(content)),
    created_at INTEGER NOT NULL
);
