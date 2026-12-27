-- task_migrations v7。继续使用原习惯记录 ID。目标版本与每日数量独立存储。
CREATE TABLE habit_meta (
    record_id INTEGER PRIMARY KEY REFERENCES records(id) ON DELETE CASCADE,
    task_id INTEGER REFERENCES task_meta(record_id) ON DELETE SET NULL,
    icon TEXT NOT NULL DEFAULT 'check',
    color TEXT NOT NULL DEFAULT '#26836b',
    sort_order INTEGER NOT NULL,
    version INTEGER NOT NULL DEFAULT 1 CHECK(version>0),
    archived_at INTEGER,
    reminders TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(reminders)),
    remind_from INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX habit_task ON habit_meta(task_id) WHERE task_id IS NOT NULL;
CREATE INDEX habit_remind ON habit_meta(record_id) WHERE archived_at IS NULL AND reminders!='[]';

-- 数量使用千分之一单位整数。最早目标覆盖所有可选开始日。
CREATE TABLE habit_goals (
    record_id INTEGER REFERENCES habit_meta(record_id) ON DELETE CASCADE,
    effective TEXT NOT NULL,
    kind TEXT NOT NULL CHECK(kind IN ('daily','weekdays','weekly','quantity')),
    target INTEGER NOT NULL CHECK(target>0),
    unit TEXT NOT NULL,
    weekdays INTEGER NOT NULL CHECK(weekdays BETWEEN 0 AND 127),
    PRIMARY KEY(record_id,effective)
) WITHOUT ROWID;

CREATE TABLE habit_entries (
    record_id INTEGER REFERENCES habit_meta(record_id) ON DELETE CASCADE,
    date TEXT NOT NULL,
    amount INTEGER NOT NULL CHECK(amount>0),
    note TEXT NOT NULL DEFAULT '',
    updated INTEGER,
    PRIMARY KEY(record_id,date)
) WITHOUT ROWID;
CREATE TABLE habit_pauses (
    record_id INTEGER REFERENCES habit_meta(record_id) ON DELETE CASCADE,
    since TEXT NOT NULL,
    until_day TEXT,
    PRIMARY KEY(record_id,since)
) WITHOUT ROWID;

CREATE TABLE habit_notices (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    record_id INTEGER NOT NULL REFERENCES habit_meta(record_id) ON DELETE CASCADE,
    date TEXT NOT NULL,
    time TEXT NOT NULL,
    fire_at INTEGER NOT NULL,
    state TEXT NOT NULL DEFAULT 'unread' CHECK(state IN ('unread','read','dismissed','cancelled')),
    UNIQUE(record_id,date,time)
);
CREATE INDEX habit_unread ON habit_notices(fire_at DESC) WHERE state='unread';

INSERT INTO habit_meta(record_id,sort_order) SELECT id,id FROM records WHERE kind='habit';
INSERT INTO habit_goals SELECT record_id,'0001-01-01','daily',1000,'次',0 FROM habit_meta;
INSERT INTO habit_entries(record_id,date,amount)
 SELECT c.record,c.date,1000 FROM checks c JOIN habit_meta h ON h.record_id=c.record;

CREATE TRIGGER habit_created AFTER INSERT ON records WHEN NEW.kind='habit' BEGIN
    INSERT INTO habit_meta(record_id,sort_order) VALUES(NEW.id,NEW.id);
    INSERT INTO habit_goals VALUES(NEW.id,'0001-01-01','daily',1000,'次',0);
END;
CREATE TRIGGER habit_edited AFTER UPDATE OF title,date,time,body,remind ON records WHEN NEW.kind='habit' BEGIN
    UPDATE habit_meta SET version=version+1 WHERE record_id=NEW.id;
END;
CREATE TRIGGER habit_unlinked AFTER UPDATE OF task_id ON habit_meta
WHEN OLD.task_id IS NOT NULL AND NEW.task_id IS NULL AND NEW.version=OLD.version BEGIN
    UPDATE habit_meta SET version=version+1 WHERE record_id=NEW.record_id;
END;
