-- 规则属于日程，覆盖所有有效实例。停用规则保留身份，重新开启不会重复发送同一触发点。
CREATE TABLE calendar_event_reminders(
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 event_id INTEGER NOT NULL REFERENCES calendar_events(id),
 offset_value INTEGER NOT NULL CHECK(offset_value BETWEEN 0 AND 43200),
 offset_unit TEXT NOT NULL CHECK(offset_unit IN ('minute','hour','day')),
 local_clock TEXT NOT NULL,
 channel TEXT NOT NULL CHECK(length(channel)>0),
 enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
 active_from INTEGER NOT NULL
);
CREATE UNIQUE INDEX calendar_reminders_event ON calendar_event_reminders(event_id,offset_value,offset_unit,local_clock,channel);

CREATE TABLE calendar_deliveries(
 event_id INTEGER NOT NULL REFERENCES calendar_events(id),
 original_key TEXT NOT NULL,
 rule_id INTEGER NOT NULL REFERENCES calendar_event_reminders(id),
 channel TEXT NOT NULL,
 fire_at INTEGER NOT NULL,
 event_version INTEGER NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('queued','sending','sent','failed','expired','cancelled','unknown')),
 attempts INTEGER NOT NULL DEFAULT 0,
 next_at INTEGER NOT NULL DEFAULT 0,
 lease_id TEXT NOT NULL DEFAULT '',
 lease_until INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(event_id,original_key,rule_id,channel,fire_at)
);
CREATE INDEX calendar_delivery_queue ON calendar_deliveries(state,next_at);

-- 渠道重绑可能更换收件人。INSERT OR REPLACE 默认不触发删除钩子。
CREATE TRIGGER calendar_channel_delete AFTER DELETE ON channels
WHEN EXISTS(SELECT 1 FROM calendar_event_reminders WHERE channel=OLD.kind AND enabled=1)
BEGIN
 UPDATE calendar_events SET version=version+1,updated_at=unixepoch()
 WHERE id IN (SELECT event_id FROM calendar_event_reminders WHERE channel=OLD.kind AND enabled=1);
 UPDATE calendar_event_reminders SET enabled=0 WHERE channel=OLD.kind AND enabled=1;
 UPDATE calendar_deliveries SET state='cancelled' WHERE channel=OLD.kind AND state='queued';
END;
CREATE TRIGGER calendar_channel_replace BEFORE INSERT ON channels
WHEN EXISTS(SELECT 1 FROM calendar_event_reminders WHERE channel=NEW.kind AND enabled=1)
BEGIN
 UPDATE calendar_events SET version=version+1,updated_at=unixepoch()
 WHERE id IN (SELECT event_id FROM calendar_event_reminders WHERE channel=NEW.kind AND enabled=1);
 UPDATE calendar_event_reminders SET enabled=0 WHERE channel=NEW.kind AND enabled=1;
 UPDATE calendar_deliveries SET state='cancelled' WHERE channel=NEW.kind AND state='queued';
END;
