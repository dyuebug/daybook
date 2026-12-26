-- task_migrations v2。凭证只保存请求摘要及结果编号，避免重复保存标题和正文。
CREATE TABLE task_requests (
    request_id TEXT PRIMARY KEY,
    fingerprint BLOB NOT NULL,
    result_id INTEGER NOT NULL,
    result_version INTEGER NOT NULL
) WITHOUT ROWID;

INSERT INTO prefs(key,value) VALUES('tasks.instance',lower(hex(randomblob(16))));
