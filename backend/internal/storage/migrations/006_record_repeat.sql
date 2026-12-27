-- 重复规则及未来模板仅保留一份。head_id 清空后不从旧完成记录重新生成。
CREATE TABLE task_series (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    head_id INTEGER REFERENCES task_meta(record_id) ON DELETE SET NULL,
    rule TEXT NOT NULL CHECK(json_valid(rule)),
    template TEXT NOT NULL CHECK(json_valid(template)),
    anchor_day INTEGER NOT NULL CHECK(anchor_day BETWEEN 1 AND 31),
    first_index INTEGER NOT NULL CHECK(first_index>0),
    stopped INTEGER NOT NULL DEFAULT 0 CHECK(stopped IN (0,1))
);
CREATE UNIQUE INDEX task_series_head ON task_series(head_id) WHERE head_id IS NOT NULL;

-- ordinal 是逻辑槽位。按完成日计算时允许不同实例落在同一自然日。
CREATE TABLE task_occurrences (
    record_id INTEGER PRIMARY KEY REFERENCES task_meta(record_id) ON DELETE CASCADE,
    series_id INTEGER NOT NULL REFERENCES task_series(id),
    ordinal INTEGER NOT NULL CHECK(ordinal>0),
    planned_day TEXT NOT NULL,
    rule TEXT NOT NULL CHECK(json_valid(rule)),
    skipped INTEGER NOT NULL DEFAULT 0 CHECK(skipped IN (0,1)),
    UNIQUE(series_id,ordinal)
);
CREATE TRIGGER task_series_cleanup AFTER DELETE ON task_occurrences
WHEN NOT EXISTS(SELECT 1 FROM task_occurrences WHERE series_id=OLD.series_id)
BEGIN
    DELETE FROM task_series WHERE id=OLD.series_id;
END;
