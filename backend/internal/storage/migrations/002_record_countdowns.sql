-- 不修改 records 列布局。所有日期始终为原始日历日期，不存剩余天数。
CREATE TABLE IF NOT EXISTS countdown_categories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL COLLATE NOCASE UNIQUE,
    color TEXT NOT NULL,
    sort_order INTEGER NOT NULL
);
-- 即使用户删除了全部分类也不再次初始化。
WITH defaults(name,color,pos) AS (
    VALUES ('生活','#267665',1),('工作','#46699b',2),('学习','#896535',3),
           ('生日','#b55272',4),('纪念日','#895692',5),('节假日','#bb5c30',6),('其他','#64736e',7)
)
INSERT INTO countdown_categories(name,color,sort_order)
SELECT name,color,pos FROM defaults
WHERE NOT EXISTS(SELECT 1 FROM prefs WHERE key='countdown.seeded')
  AND NOT EXISTS(SELECT 1 FROM countdown_categories);
INSERT OR IGNORE INTO prefs(key,value) VALUES('countdown.seeded','1');

CREATE TABLE IF NOT EXISTS countdown_meta (
    record_id INTEGER PRIMARY KEY REFERENCES records(id) ON DELETE CASCADE,
    created INTEGER NOT NULL DEFAULT 0,
    category_id INTEGER REFERENCES countdown_categories(id) ON DELETE SET NULL,
    event_type TEXT NOT NULL DEFAULT 'normal',
    icon TEXT NOT NULL DEFAULT '',
    color TEXT NOT NULL DEFAULT '#267665',
    background TEXT NOT NULL DEFAULT 'soft',
    pinned INTEGER NOT NULL DEFAULT 0,
    archived INTEGER NOT NULL DEFAULT 0,
    sort_order INTEGER NOT NULL,
    start_date TEXT NOT NULL DEFAULT '',
    show_progress INTEGER NOT NULL DEFAULT 0,
    include_start_day INTEGER NOT NULL DEFAULT 0,
    repeat_type TEXT NOT NULL DEFAULT 'none',
    repeat_interval INTEGER NOT NULL DEFAULT 1,
    reminder_days INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS countdown_by_category ON countdown_meta(category_id);
CREATE INDEX IF NOT EXISTS countdown_by_order ON countdown_meta(sort_order,record_id);
CREATE TABLE IF NOT EXISTS countdown_images (
    record_id INTEGER PRIMARY KEY REFERENCES countdown_meta(record_id) ON DELETE CASCADE,
    photo BLOB NOT NULL,
    thumb BLOB NOT NULL
);
-- 老数据没有创建时间，以 0 标记未知。触发器覆盖仍在使用 /api/save 的旧客户端。
INSERT INTO countdown_meta(record_id,sort_order)
SELECT id,id FROM records WHERE kind='count' ON CONFLICT(record_id) DO NOTHING;
CREATE TRIGGER IF NOT EXISTS countdown_created AFTER INSERT ON records WHEN NEW.kind='count' BEGIN
    INSERT INTO countdown_meta(record_id,created,sort_order)
    VALUES(NEW.id,NEW.updated,coalesce((SELECT max(sort_order) FROM countdown_meta),0)+1);
END;
