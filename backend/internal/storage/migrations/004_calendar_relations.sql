-- 只保存日程实例到内容的关联。内容由原业务管理，删除或更换实例后由读取方过滤。
CREATE TABLE calendar_event_relations(
 event_id INTEGER NOT NULL REFERENCES calendar_events(id),
 original_key TEXT NOT NULL CHECK(length(trim(original_key))>0),
 target_kind TEXT NOT NULL CHECK(target_kind IN ('note','knowledge')),
 target_instance TEXT NOT NULL CHECK(length(trim(target_instance))>0),
 target_id TEXT NOT NULL CHECK(length(trim(target_id))>0),
 PRIMARY KEY(event_id,original_key,target_kind,target_instance,target_id)
);
CREATE INDEX calendar_relation_target ON calendar_event_relations(target_kind,target_instance,target_id);
