-- 日历有独立版本序列。缺少版本记录时不得覆盖已有同名对象。
CREATE TABLE calendar_migrations(
 version INTEGER PRIMARY KEY CHECK(version>0), applied_at INTEGER NOT NULL
);
CREATE TABLE calendars(
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 name TEXT NOT NULL CHECK(length(trim(name))>0),
 color TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
 sort_order INTEGER NOT NULL DEFAULT 0, archived_at INTEGER,
 version INTEGER NOT NULL DEFAULT 1 CHECK(version>0),
 created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE INDEX calendar_order ON calendars(archived_at,sort_order,id);

CREATE TABLE calendar_preferences(
 id INTEGER PRIMARY KEY CHECK(id=1),
 default_calendar_id INTEGER NOT NULL REFERENCES calendars(id) ON DELETE RESTRICT,
 timezone TEXT NOT NULL CHECK(length(trim(timezone))>0),
 work_week INTEGER NOT NULL CHECK(work_week BETWEEN 1 AND 127),
 work_start TEXT NOT NULL, work_end TEXT NOT NULL CHECK(work_end>work_start),
 default_minutes INTEGER NOT NULL CHECK(default_minutes BETWEEN 1 AND 1440),
 version INTEGER NOT NULL DEFAULT 1 CHECK(version>0)
);
CREATE TRIGGER calendar_keep_default BEFORE UPDATE OF archived_at ON calendars
WHEN NEW.archived_at IS NOT NULL AND EXISTS(
 SELECT 1 FROM calendar_preferences WHERE default_calendar_id=OLD.id
) BEGIN SELECT RAISE(ABORT,'cannot archive default calendar'); END;
CREATE TRIGGER calendar_default_active BEFORE UPDATE OF default_calendar_id ON calendar_preferences
WHEN NOT EXISTS(SELECT 1 FROM calendars WHERE id=NEW.default_calendar_id AND archived_at IS NULL)
BEGIN SELECT RAISE(ABORT,'inactive default calendar'); END;

CREATE TABLE calendar_events(
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 uid TEXT NOT NULL UNIQUE CHECK(length(uid)>0),
 calendar_id INTEGER NOT NULL REFERENCES calendars(id) ON DELETE RESTRICT,
 title TEXT NOT NULL CHECK(length(trim(title))>0),
 description TEXT NOT NULL DEFAULT '', location TEXT NOT NULL DEFAULT '', color TEXT NOT NULL DEFAULT '',
 busy INTEGER NOT NULL CHECK(busy IN (0,1)), all_day INTEGER NOT NULL CHECK(all_day IN (0,1)),
 start_date TEXT NOT NULL CHECK(length(start_date)=10),
 end_date TEXT NOT NULL CHECK(length(end_date)=10),
 start_time TEXT NOT NULL DEFAULT '', end_time TEXT NOT NULL DEFAULT '', tzid TEXT NOT NULL DEFAULT '',
 start_offset INTEGER, end_offset INTEGER, start_at INTEGER, end_at INTEGER,
 rule TEXT NOT NULL DEFAULT '{"frequency":"none"}'
  CHECK(json_valid(rule) AND coalesce(json_extract(rule,'$.frequency'),'') IN ('none','daily','weekly','monthly','yearly')),
 version INTEGER NOT NULL DEFAULT 1 CHECK(version>0),
 created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER,
 CHECK((all_day=1 AND end_date>start_date AND start_time='' AND end_time='' AND tzid=''
         AND start_at IS NULL AND end_at IS NULL AND start_offset IS NULL AND end_offset IS NULL)
    OR (all_day=0 AND length(start_time)=5 AND length(end_time)=5 AND tzid<>''
         AND start_at IS NOT NULL AND end_at IS NOT NULL AND end_at>start_at
         AND start_offset IS NOT NULL AND end_offset IS NOT NULL))
);
CREATE INDEX calendar_events_calendar ON calendar_events(calendar_id) WHERE deleted_at IS NULL;
CREATE INDEX calendar_events_start ON calendar_events(calendar_id,start_at)
 WHERE deleted_at IS NULL AND all_day=0;
CREATE INDEX calendar_events_end ON calendar_events(calendar_id,end_at)
 WHERE deleted_at IS NULL AND all_day=0;
CREATE INDEX calendar_events_dates ON calendar_events(calendar_id,start_date,end_date)
 WHERE deleted_at IS NULL AND all_day=1;
CREATE INDEX calendar_events_series ON calendar_events(calendar_id,start_date)
 WHERE deleted_at IS NULL AND json_extract(rule,'$.frequency')<>'none';
CREATE TABLE calendar_requests(
 instance TEXT NOT NULL, request_id TEXT NOT NULL, operation TEXT NOT NULL, fingerprint TEXT NOT NULL,
 result_id INTEGER NOT NULL CHECK(result_id>0), result_version INTEGER NOT NULL CHECK(result_version>0),
 receipt TEXT NOT NULL, created_at INTEGER NOT NULL,
 PRIMARY KEY(instance,request_id)
);

INSERT INTO calendars(name,color,created_at,updated_at) VALUES('个人','#236aa8',unixepoch(),unixepoch());
INSERT INTO calendar_preferences(id,default_calendar_id,timezone,work_week,work_start,work_end,default_minutes)
 VALUES(1,1,coalesce((SELECT value FROM prefs WHERE key='tasks.timezone'),'Local'),31,'09:00','18:00',60);
