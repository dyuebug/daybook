-- task_migrations v8。保留 records 原列布局和 habit_entries 的正数日汇总。
-- 仅健康请求记录需要刷新的日期和习惯编号，旧请求号与摘要保持原样。
ALTER TABLE task_requests ADD COLUMN health_effects TEXT NOT NULL DEFAULT '';
ALTER TABLE habit_meta ADD COLUMN category TEXT NOT NULL DEFAULT '';
ALTER TABLE habit_meta ADD COLUMN pinned INTEGER NOT NULL DEFAULT 0 CHECK(pinned IN (0,1));
ALTER TABLE habit_meta ADD COLUMN step INTEGER NOT NULL DEFAULT 1000 CHECK(step>0);
ALTER TABLE habit_meta ADD COLUMN end_date TEXT NOT NULL DEFAULT '';
ALTER TABLE habit_meta ADD COLUMN deleted_at INTEGER;
ALTER TABLE habit_pauses ADD COLUMN reason TEXT NOT NULL DEFAULT 'archive' CHECK(reason IN ('archive','pause'));

-- 空类型保留旧版计次规则。目标与上限都用千分单位，零上限不能用旧 target 表达。
ALTER TABLE habit_goals ADD COLUMN direction TEXT NOT NULL DEFAULT 'build' CHECK(direction IN ('build','quit'));
ALTER TABLE habit_goals ADD COLUMN record_type TEXT NOT NULL DEFAULT ''
    CHECK(record_type IN ('','boolean','quantity','duration','limit','quit'));
ALTER TABLE habit_goals ADD COLUMN limit_value INTEGER
    CHECK((record_type IN ('limit','quit') AND limit_value IS NOT NULL AND limit_value>=0)
       OR (record_type NOT IN ('limit','quit') AND limit_value IS NULL));

-- v7 旧入口的触发器按全部列插入，改为明确列名以复用新增字段默认值。
DROP TRIGGER habit_created;
CREATE TRIGGER habit_created AFTER INSERT ON records WHEN NEW.kind='habit' BEGIN
    INSERT INTO habit_meta(record_id,sort_order) VALUES(NEW.id,NEW.id);
    INSERT INTO habit_goals(record_id,effective,kind,target,unit,weekdays)
        VALUES(NEW.id,'0001-01-01','daily',1000,'次',0);
END;

CREATE TABLE habit_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    record_id INTEGER NOT NULL REFERENCES habit_meta(record_id) ON DELETE CASCADE,
    date TEXT NOT NULL,
    action TEXT NOT NULL CHECK(action IN ('legacy_daily','check','set','confirm','skip')),
    amount INTEGER NOT NULL CHECK(amount>=0),
    note TEXT NOT NULL DEFAULT '',
    note_set INTEGER NOT NULL DEFAULT 1 CHECK(note_set IN (0,1)),
    occurred_at INTEGER,
    timezone TEXT NOT NULL DEFAULT '',
    updated INTEGER,
    version INTEGER NOT NULL DEFAULT 1 CHECK(version>0),
    revoked_at INTEGER
);
CREATE INDEX habit_events_day ON habit_events(record_id,date,id);
CREATE UNIQUE INDEX habit_events_legacy ON habit_events(record_id,date) WHERE action='legacy_daily';
CREATE INDEX habit_events_special ON habit_events(record_id,date,id)
    WHERE revoked_at IS NULL AND action IN ('confirm','skip');
-- 兼容日汇总只能保存正数量。显式零和跳过从最后一笔有效事件读取。
CREATE VIEW habit_special_days(record_id,date,action,note) AS
    SELECT e.record_id,e.date,e.action,e.note FROM habit_events e
    WHERE e.revoked_at IS NULL AND e.action IN ('confirm','skip')
    AND NOT EXISTS (SELECT 1 FROM habit_events newer WHERE newer.record_id=e.record_id
        AND newer.date=e.date AND newer.revoked_at IS NULL AND newer.id>e.id);

-- v7 已导入 checks，不能再将 checks 当作独立增量。未知发生时刻保留空值。
INSERT INTO habit_events(record_id,date,action,amount,note,updated)
    SELECT record_id,date,'legacy_daily',amount,note,updated FROM habit_entries;

CREATE TABLE health_metrics (
    code TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL,
    unit TEXT NOT NULL,
    aggregation TEXT NOT NULL CHECK(aggregation IN ('sum','measurement','pair','sleep','med')),
    trend TEXT NOT NULL DEFAULT 'observe' CHECK(trend IN ('observe','higher','lower','range')),
    sort_order INTEGER NOT NULL DEFAULT 0,
    hidden INTEGER NOT NULL DEFAULT 0 CHECK(hidden IN (0,1)),
    minimum REAL,
    maximum REAL,
    version INTEGER NOT NULL DEFAULT 1 CHECK(version>0),
    CHECK(minimum<=maximum)
);
INSERT INTO health_metrics(code,name,unit,aggregation) VALUES
    ('water','饮水','mL','sum'),('weight','体重','kg','measurement'),
    ('sport','运动时长','分钟','sum'),('distance','运动距离','km','sum'),('kcal','运动消耗','kcal','sum'),
    ('med','用药','次','med'),('height','身高','cm','measurement'),('bodyFat','体脂率','%','measurement'),
    ('waist','腰围','cm','measurement'),('bloodPressure','血压','mmHg','pair'),
    ('heartRate','心率','bpm','measurement'),('glucose','血糖','mmol/L','measurement'),
    ('steps','步数','步','sum'),('sleep','睡眠','分钟','sleep');

CREATE TABLE health_details (
    record_id INTEGER PRIMARY KEY REFERENCES records(id) ON DELETE CASCADE,
    metric TEXT NOT NULL REFERENCES health_metrics(code),
    measured_at INTEGER,
    timezone TEXT NOT NULL DEFAULT '',
    end_at INTEGER,
    secondary REAL,
    version INTEGER NOT NULL DEFAULT 1 CHECK(version>0),
    notice_read_version INTEGER NOT NULL DEFAULT 0 CHECK(notice_read_version BETWEEN 0 AND version),
    deleted_at INTEGER,
    CHECK(end_at IS NULL OR (measured_at IS NOT NULL AND end_at>measured_at)),
    CHECK(metric!='bloodPressure' OR secondary IS NOT NULL),
    CHECK(metric!='sleep' OR end_at IS NOT NULL)
);
CREATE INDEX health_details_time ON health_details(metric,measured_at,record_id) WHERE deleted_at IS NULL;
-- 关联累计的正数已有 habit_entries，只有显式零需要单独按日期查原件。
CREATE INDEX health_zero_date ON records(date) WHERE kind='health' AND amount=0;
-- 历史记录只提供民用日期和可空时分，不能从写入时间推测时区或测量瞬间。
INSERT INTO health_details(record_id,metric)
    SELECT id,kind FROM records WHERE kind IN ('water','weight','sport','med');

CREATE TABLE habit_health_links (
    record_id INTEGER NOT NULL REFERENCES habit_meta(record_id) ON DELETE CASCADE,
    valid_from TEXT NOT NULL,
    valid_until TEXT,
    metric TEXT NOT NULL REFERENCES health_metrics(code),
    mode TEXT NOT NULL CHECK(mode IN ('sum','exists')),
    PRIMARY KEY(record_id,valid_from),
    CHECK(valid_until IS NULL OR valid_until>valid_from)
) WITHOUT ROWID;
CREATE INDEX habit_health_metric ON habit_health_links(metric,valid_from,valid_until);
CREATE UNIQUE INDEX habit_health_open ON habit_health_links(record_id) WHERE valid_until IS NULL;

-- 同一习惯在任意自然日只能有一个原始来源。半开区间允许同日切换来源。
CREATE TRIGGER habit_health_insert BEFORE INSERT ON habit_health_links
WHEN EXISTS(SELECT 1 FROM habit_health_links WHERE record_id=NEW.record_id
    AND (NEW.valid_until IS NULL OR valid_from<NEW.valid_until)
    AND (valid_until IS NULL OR NEW.valid_from<valid_until)) BEGIN
    SELECT RAISE(ABORT,'习惯健康关联区间重叠');
END;
CREATE TRIGGER habit_health_update BEFORE UPDATE ON habit_health_links
WHEN EXISTS(SELECT 1 FROM habit_health_links WHERE record_id=NEW.record_id
    AND (record_id,valid_from)!=(OLD.record_id,OLD.valid_from)
    AND (NEW.valid_until IS NULL OR valid_from<NEW.valid_until)
    AND (valid_until IS NULL OR NEW.valid_from<valid_until)) BEGIN
    SELECT RAISE(ABORT,'习惯健康关联区间重叠');
END;
