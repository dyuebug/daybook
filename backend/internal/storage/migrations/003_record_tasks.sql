-- task_migrations v1。在 initRecordMetadata 的事务内执行，不改变 records 的列布局。
CREATE TABLE task_folders (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL CHECK(trim(name)<>''),
    sort_order INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE task_lists (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    folder_id INTEGER REFERENCES task_folders(id) ON DELETE SET NULL,
    name TEXT NOT NULL CHECK(trim(name)<>''),
    color TEXT NOT NULL DEFAULT '#12654e',
    icon TEXT NOT NULL DEFAULT 'list',
    sort_order INTEGER NOT NULL DEFAULT 0,
    archived_at INTEGER,
    system_key TEXT UNIQUE,
    CHECK((id=1 AND system_key IS 'inbox' AND archived_at IS NULL AND folder_id IS NULL)
          OR (id<>1 AND system_key IS NULL))
);
CREATE INDEX task_lists_by_folder ON task_lists(folder_id,sort_order);
INSERT INTO task_lists(id,name,icon,system_key) VALUES(1,'收集箱','inbox','inbox');
CREATE TRIGGER task_keep_inbox BEFORE DELETE ON task_lists WHEN OLD.id=1 BEGIN
    SELECT RAISE(ABORT,'不能删除收集箱');
END;
CREATE TABLE task_sections (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    list_id INTEGER NOT NULL REFERENCES task_lists(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK(trim(name)<>''),
    sort_order INTEGER NOT NULL DEFAULT 0,
    UNIQUE(list_id,id)
);
CREATE TABLE task_tags (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL COLLATE NOCASE UNIQUE CHECK(trim(name)<>''),
    color TEXT NOT NULL DEFAULT '#12654e'
);

-- 日期及 HH:mm 为个人时区下的本地日历值，空字符串表示未指定。事件时间为 Unix 秒。
CREATE TABLE task_meta (
    record_id INTEGER PRIMARY KEY REFERENCES records(id) ON DELETE CASCADE,
    list_id INTEGER NOT NULL DEFAULT 1 REFERENCES task_lists(id),
    section_id INTEGER,
    parent_id INTEGER REFERENCES task_meta(record_id) ON DELETE SET NULL CHECK(parent_id<>record_id),
    priority INTEGER NOT NULL DEFAULT 0 CHECK(priority BETWEEN 0 AND 3),
    status TEXT NOT NULL DEFAULT 'todo' CHECK(status IN ('todo','doing','done')),
    start_date TEXT NOT NULL DEFAULT '',
    start_time TEXT NOT NULL DEFAULT '',
    due_date TEXT NOT NULL DEFAULT '',
    due_time TEXT NOT NULL DEFAULT '',
    all_day INTEGER NOT NULL DEFAULT 0 CHECK(all_day IN (0,1)),
    sort_order INTEGER NOT NULL DEFAULT 0,
    estimate_minutes INTEGER NOT NULL DEFAULT 0 CHECK(estimate_minutes>=0),
    series_id INTEGER,
    created_at INTEGER,
    completed_at INTEGER,
    archived_at INTEGER,
    deleted_at INTEGER,
    version INTEGER NOT NULL DEFAULT 1 CHECK(version>0),
    FOREIGN KEY(list_id,section_id) REFERENCES task_sections(list_id,id)
);
CREATE INDEX task_by_list ON task_meta(list_id,sort_order);
CREATE INDEX task_by_order ON task_meta(sort_order) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX task_by_parent ON task_meta(parent_id,sort_order) WHERE parent_id IS NOT NULL;
CREATE INDEX task_by_due ON task_meta(due_date,due_time) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX task_by_status ON task_meta(status,sort_order) WHERE deleted_at IS NULL AND archived_at IS NULL;
CREATE INDEX task_by_deleted ON task_meta(deleted_at) WHERE deleted_at IS NOT NULL;
CREATE INDEX task_by_archived ON task_meta(archived_at) WHERE archived_at IS NOT NULL;
CREATE INDEX task_by_completed ON task_meta(completed_at) WHERE completed_at IS NOT NULL;
CREATE TABLE task_tag_links (
    record_id INTEGER NOT NULL REFERENCES task_meta(record_id) ON DELETE CASCADE,
    tag_id INTEGER NOT NULL REFERENCES task_tags(id) ON DELETE CASCADE,
    PRIMARY KEY(record_id,tag_id)
) WITHOUT ROWID;
CREATE INDEX task_by_tag ON task_tag_links(tag_id);

-- 原记录只提供最后编辑时间，不能用它推断历史创建或完成时间。
INSERT INTO task_meta(record_id,priority,status,due_date,due_time,all_day,sort_order)
SELECT id, CASE tag WHEN '重要' THEN 3 WHEN '中优先级' THEN 2 WHEN '低优先级' THEN 1 ELSE 0 END,
       CASE WHEN done THEN 'done' ELSE 'todo' END, date,time,date<>'' AND time='',id
FROM records WHERE kind='task';
INSERT INTO task_tags(name)
SELECT trim(tag) FROM records WHERE kind='task' AND trim(tag)<>''
  AND tag NOT IN ('普通','重要','中优先级','低优先级')
ON CONFLICT(name) DO NOTHING;
INSERT INTO task_tag_links(record_id,tag_id)
SELECT r.id,t.id FROM records r JOIN task_tags t ON t.name=trim(r.tag)
WHERE r.kind='task' AND r.tag NOT IN ('普通','重要','中优先级','低优先级');

-- 旧客户端仍按原字段插入。新服务在同一事务内补写更精确的任务属性。
CREATE TRIGGER task_created AFTER INSERT ON records WHEN NEW.kind='task' BEGIN
    INSERT INTO task_meta(record_id,priority,status,due_date,due_time,all_day,sort_order,created_at,completed_at)
    VALUES(NEW.id, CASE NEW.tag WHEN '重要' THEN 3 WHEN '中优先级' THEN 2 WHEN '低优先级' THEN 1 ELSE 0 END,
           CASE WHEN NEW.done THEN 'done' ELSE 'todo' END, NEW.date,NEW.time,NEW.date<>'' AND NEW.time='',
           NEW.id,NEW.updated,CASE WHEN NEW.done THEN NEW.updated END);
    INSERT INTO task_tags(name)
    SELECT trim(NEW.tag) WHERE trim(NEW.tag)<>'' AND NEW.tag NOT IN ('普通','重要','中优先级','低优先级')
    ON CONFLICT(name) DO NOTHING;
    INSERT INTO task_tag_links(record_id,tag_id)
    SELECT NEW.id,id FROM task_tags WHERE name=trim(NEW.tag) AND NEW.tag NOT IN ('普通','重要','中优先级','低优先级');
END;
INSERT INTO prefs(key,value) VALUES('tasks.timezone','Local') ON CONFLICT(key) DO NOTHING;
