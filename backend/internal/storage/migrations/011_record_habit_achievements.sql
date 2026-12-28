-- task_migrations v9。勋章仅为可重算的结果，不复制打卡或健康原件。
CREATE TABLE habit_achievements (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    record_id INTEGER REFERENCES habit_meta(record_id) ON DELETE CASCADE,
    code TEXT NOT NULL,
    rule_version INTEGER NOT NULL CHECK(rule_version>0),
    name TEXT NOT NULL,
    condition TEXT NOT NULL,
    earned_date TEXT NOT NULL,
    precision TEXT NOT NULL DEFAULT 'date' CHECK(precision='date'),
    created_at INTEGER NOT NULL,
    active INTEGER NOT NULL DEFAULT 1 CHECK(active IN (0,1)),
    read_at INTEGER,
    UNIQUE(record_id,code)
);
-- SQLite 中两个 NULL 不冲突，全局勋章另设条件唯一索引。
CREATE UNIQUE INDEX habit_achievements_global ON habit_achievements(code) WHERE record_id IS NULL;
CREATE INDEX habit_achievements_visible ON habit_achievements(active,earned_date DESC,id DESC);

-- 未完成事项根据当日计划推导。只保存用户已读的日期，不生成重复提醒。
CREATE TABLE habit_pending_reads (
    record_id INTEGER NOT NULL REFERENCES habit_meta(record_id) ON DELETE CASCADE,
    date TEXT NOT NULL,
    read_at INTEGER NOT NULL,
    PRIMARY KEY(date,record_id)
) WITHOUT ROWID;

-- 首次打开旧库时在提供服务之前调用 Go 的统一规则，历史回算不产生新消息。
INSERT INTO prefs(key,value)
SELECT 'tasks.awards.snapshot',CASE WHEN EXISTS(SELECT 1 FROM habit_meta) THEN 'legacy' ELSE '' END;
