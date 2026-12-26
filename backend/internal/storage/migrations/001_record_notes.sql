-- 保留 records 的列顺序和原有 ID，账本投影、助手及日历仍读同一份正文。
CREATE TABLE IF NOT EXISTS note_folders (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL COLLATE NOCASE UNIQUE
);
CREATE TABLE IF NOT EXISTS note_meta (
    record_id INTEGER PRIMARY KEY REFERENCES records(id) ON DELETE CASCADE,
    created INTEGER NOT NULL,
    folder_id INTEGER REFERENCES note_folders(id) ON DELETE SET NULL,
    pinned INTEGER NOT NULL DEFAULT 0 CHECK (pinned IN (0,1)),
    version INTEGER NOT NULL DEFAULT 1,
    subsecond INTEGER NOT NULL DEFAULT 0,
    request_id TEXT UNIQUE
);
CREATE INDEX IF NOT EXISTS note_by_folder ON note_meta(folder_id);

-- 旧版仅有最后修改时间。只补缺失项，重新启动或回退旧版后也不会重置分类。
INSERT INTO note_meta(record_id,created)
SELECT id,updated FROM records WHERE kind='note'
ON CONFLICT(record_id) DO NOTHING;
