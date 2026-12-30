-- task_migrations v11。原表仅镜像编号最小的分段，旧单段写入仍同步到明细。
CREATE TABLE task_segments (
    block_id INTEGER PRIMARY KEY AUTOINCREMENT,
    record_id INTEGER NOT NULL REFERENCES task_meta(record_id) ON DELETE CASCADE,
    start_at INTEGER NOT NULL CHECK(typeof(start_at)='integer'),
    end_at INTEGER NOT NULL CHECK(typeof(end_at)='integer' AND end_at>start_at),
    tzid TEXT NOT NULL CHECK(length(trim(tzid)) BETWEEN 1 AND 128),
    updated_at INTEGER NOT NULL
);
CREATE INDEX task_segments_time ON task_segments(start_at,end_at);
CREATE INDEX task_segments_owner ON task_segments(record_id,block_id);
INSERT INTO task_segments(record_id,start_at,end_at,tzid,updated_at)
 SELECT record_id,start_at,end_at,tzid,updated_at FROM task_time_blocks ORDER BY record_id;
CREATE TRIGGER task_first_segment AFTER INSERT ON task_time_blocks BEGIN
 INSERT INTO task_segments(record_id,start_at,end_at,tzid,updated_at)
 VALUES(NEW.record_id,NEW.start_at,NEW.end_at,NEW.tzid,NEW.updated_at);
END;
CREATE TRIGGER task_sync_segment AFTER UPDATE ON task_time_blocks BEGIN
 UPDATE task_segments SET start_at=NEW.start_at,end_at=NEW.end_at,tzid=NEW.tzid,updated_at=NEW.updated_at
 WHERE block_id=(SELECT min(block_id) FROM task_segments WHERE record_id=NEW.record_id);
END;
CREATE TRIGGER task_clear_segment AFTER DELETE ON task_time_blocks BEGIN
 SELECT RAISE(ABORT,'multiple task segments') WHERE EXISTS(SELECT 1 FROM task_meta WHERE record_id=OLD.record_id)
 AND (SELECT count(*) FROM task_segments WHERE record_id=OLD.record_id)>1;
 DELETE FROM task_segments WHERE record_id=OLD.record_id;
END;

-- 一次任务版本只保留最后一次元数据快照，避免创建触发器的默认估时成为原始估时。
CREATE TABLE task_activity (
 record_id INTEGER NOT NULL REFERENCES task_meta(record_id) ON DELETE CASCADE,
 version INTEGER NOT NULL, at INTEGER NOT NULL, status TEXT NOT NULL,
 estimate INTEGER NOT NULL, due_date TEXT NOT NULL, action TEXT NOT NULL,
 PRIMARY KEY(record_id,version)
);
INSERT INTO task_activity SELECT record_id,version,unixepoch(),status,estimate_minutes,due_date,'baseline' FROM task_meta;
CREATE TRIGGER task_activity_create AFTER INSERT ON task_meta BEGIN
 INSERT INTO task_activity VALUES(NEW.record_id,NEW.version,unixepoch(),NEW.status,NEW.estimate_minutes,NEW.due_date,'create');
END;
CREATE TRIGGER task_activity_change AFTER UPDATE ON task_meta BEGIN
 INSERT INTO task_activity VALUES(NEW.record_id,NEW.version,unixepoch(),NEW.status,NEW.estimate_minutes,NEW.due_date,
 CASE WHEN NEW.deleted_at IS NOT OLD.deleted_at THEN 'delete'
      WHEN NEW.archived_at IS NOT OLD.archived_at THEN 'archive'
      WHEN NEW.status<>OLD.status THEN 'status'
      WHEN NEW.due_date<>OLD.due_date OR NEW.due_time<>OLD.due_time THEN 'due'
      WHEN NEW.estimate_minutes<>OLD.estimate_minutes THEN 'estimate'
      ELSE 'edit' END)
 ON CONFLICT(record_id,version) DO UPDATE SET status=excluded.status,estimate=excluded.estimate,due_date=excluded.due_date;
END;

-- 文档恢复会产生新实例。跨域引用不级联删除知识库数据。
CREATE TABLE task_documents (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 record_id INTEGER NOT NULL REFERENCES task_meta(record_id) ON DELETE CASCADE,
 instance TEXT NOT NULL, document_id TEXT NOT NULL,
 UNIQUE(record_id,instance,document_id)
);
