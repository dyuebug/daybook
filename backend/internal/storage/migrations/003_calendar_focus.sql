-- 计划与实绩只保存关联。日程软删除不清除历史，专注会话物理删除时一并清理。
CREATE TABLE focus_event_links(
 session_id INTEGER PRIMARY KEY REFERENCES focus_sessions(id) ON DELETE CASCADE,
 event_id INTEGER NOT NULL REFERENCES calendar_events(id),
 original_key TEXT NOT NULL
);
CREATE INDEX focus_event_occurrence ON focus_event_links(event_id,original_key);
