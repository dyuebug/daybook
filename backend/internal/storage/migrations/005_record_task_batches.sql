-- task_migrations v3。旧任务及单项幂等凭证保持原样。
CREATE TABLE task_batches (
    request_id TEXT PRIMARY KEY REFERENCES task_requests(request_id) ON DELETE CASCADE,
    receipt TEXT NOT NULL
) WITHOUT ROWID;

-- 只有同一次删除的父子版本都还有效时，才随父任务恢复。
CREATE TABLE task_cascades (
    child_id INTEGER PRIMARY KEY REFERENCES task_meta(record_id) ON DELETE CASCADE,
    parent_id INTEGER NOT NULL REFERENCES task_meta(record_id) ON DELETE CASCADE,
    child_version INTEGER NOT NULL,
    parent_version INTEGER NOT NULL
);
CREATE INDEX task_cascade_parent ON task_cascades(parent_id);

-- 短时撤销不存正文和标题。令牌在事务内消费，成功后可凭原请求号重放结果。
CREATE TABLE task_undo (
    token TEXT PRIMARY KEY,
    request_id TEXT UNIQUE,
    expires_at INTEGER NOT NULL,
    snapshot TEXT NOT NULL
) WITHOUT ROWID;
CREATE INDEX task_undo_expiry ON task_undo(expires_at);
