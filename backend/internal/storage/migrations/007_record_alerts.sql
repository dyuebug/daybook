-- 每条提醒同时是站内通知。enabled=0 表示用户移除定义，生命周期暂停保留 enabled=1。
-- 旧 records.remind 和外部渠道的 deliveries 保持独立。
CREATE TABLE task_alerts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    record_id INTEGER NOT NULL REFERENCES task_meta(record_id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK(kind IN ('relative','fixed')),
    minutes INTEGER NOT NULL CHECK(minutes BETWEEN 0 AND 525600),
    fixed_at INTEGER NOT NULL DEFAULT 0,
    fire_at INTEGER NOT NULL,
    snoozed INTEGER NOT NULL DEFAULT 0,
    dirty INTEGER NOT NULL DEFAULT 0,
    enabled INTEGER NOT NULL DEFAULT 1,
    state TEXT NOT NULL CHECK(state IN ('pending','processing','sent','failed','cancelled')),
    sent_at INTEGER NOT NULL DEFAULT 0,
    is_read INTEGER NOT NULL DEFAULT 0,
    dismissed INTEGER NOT NULL DEFAULT 0,
    reason TEXT NOT NULL DEFAULT '',
    revision INTEGER NOT NULL DEFAULT 1,
    CHECK((kind='relative' AND fixed_at=0) OR (kind='fixed' AND minutes=0))
);
CREATE UNIQUE INDEX task_alerts_by_record ON task_alerts(record_id,kind,minutes,fixed_at) WHERE enabled=1;
CREATE INDEX task_alerts_owner ON task_alerts(record_id);
CREATE INDEX task_alerts_due ON task_alerts(fire_at) WHERE state='pending' AND dirty=0;
CREATE INDEX task_alerts_processing ON task_alerts(id) WHERE state='processing';
CREATE INDEX task_alerts_unread ON task_alerts(sent_at DESC,fire_at,id)
    WHERE state='sent' AND is_read=0 AND dismissed=0 AND enabled=1;
CREATE INDEX task_alerts_dirty ON task_alerts(id) WHERE dirty=1;

-- 时区换算由 Go 统一执行。改期与旧时间失效同事务完成，调度器不能按旧时间发送。
CREATE TRIGGER task_alerts_schedule AFTER UPDATE OF due_date,due_time ON task_meta
WHEN OLD.due_date<>NEW.due_date OR OLD.due_time<>NEW.due_time BEGIN
    UPDATE task_alerts SET revision=revision+1,snoozed=0,
        dirty=(NEW.due_date<>'' AND NEW.deleted_at IS NULL AND NEW.archived_at IS NULL AND NEW.status<>'done'),fire_at=0,
        sent_at=0,is_read=0,dismissed=0,reason='',
        state=CASE WHEN NEW.due_date='' OR NEW.deleted_at IS NOT NULL OR NEW.archived_at IS NOT NULL
          OR NEW.status='done' THEN 'cancelled' ELSE 'pending' END
    WHERE record_id=NEW.record_id AND enabled=1 AND kind='relative';
END;

CREATE TRIGGER task_alerts_lifecycle AFTER UPDATE OF status,archived_at,deleted_at ON task_meta
WHEN (OLD.status='done' OR OLD.deleted_at IS NOT NULL OR OLD.archived_at IS NOT NULL)
  <> (NEW.status='done' OR NEW.deleted_at IS NOT NULL OR NEW.archived_at IS NOT NULL) BEGIN
    UPDATE task_alerts SET state='cancelled',revision=revision+1,dirty=0
    WHERE record_id=NEW.record_id AND enabled=1 AND state IN ('pending','processing')
      AND (NEW.status='done' OR NEW.deleted_at IS NOT NULL OR NEW.archived_at IS NOT NULL);
    UPDATE task_alerts SET state='pending',revision=revision+1,dirty=(kind='relative' AND snoozed=0)
    WHERE record_id=NEW.record_id AND enabled=1 AND state='cancelled'
      AND (kind='fixed' OR NEW.due_date<>'')
      AND NEW.status<>'done' AND NEW.deleted_at IS NULL AND NEW.archived_at IS NULL;
END;

-- 相对提醒随个人时区移动。固定时刻、延后和已经发送的提醒不移动。
CREATE TRIGGER task_alerts_zone AFTER UPDATE OF value ON prefs
WHEN NEW.key='tasks.timezone' AND NEW.value<>OLD.value BEGIN
    UPDATE task_alerts SET dirty=1,revision=revision+1,state='pending',reason=''
    WHERE kind='relative' AND enabled=1 AND snoozed=0 AND dismissed=0
      AND (state='pending' OR (state='failed' AND fire_at=0 AND EXISTS(
        SELECT 1 FROM task_meta m WHERE m.record_id=task_alerts.record_id
          AND m.status<>'done' AND m.archived_at IS NULL AND m.deleted_at IS NULL)));
END;
