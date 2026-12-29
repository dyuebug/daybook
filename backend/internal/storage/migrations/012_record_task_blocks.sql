-- task_migrations v10。计划执行区间使用 Unix 秒，与任务开始、截止和专注实绩独立。
-- 每个真实任务最多一段。软删、归档、完成均保留，实体清除时随父项删除。
CREATE TABLE task_time_blocks (
    record_id INTEGER PRIMARY KEY REFERENCES task_meta(record_id) ON DELETE CASCADE,
    start_at INTEGER NOT NULL CHECK(typeof(start_at)='integer'),
    end_at INTEGER NOT NULL CHECK(typeof(end_at)='integer' AND end_at>start_at),
    tzid TEXT NOT NULL CHECK(length(trim(tzid)) BETWEEN 1 AND 128),
    updated_at INTEGER NOT NULL
);
CREATE INDEX task_blocks_time ON task_time_blocks(start_at,end_at);
