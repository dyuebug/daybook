-- 原日期随实例保留，改期后的实际窗口另建索引。
CREATE TABLE calendar_event_exceptions (
    event_id INTEGER NOT NULL REFERENCES calendar_events(id),
    original_key TEXT NOT NULL CHECK(length(original_key)=10),
    action TEXT NOT NULL CHECK(action IN ('cancel','override')),
    override_fields TEXT NOT NULL CHECK(json_valid(override_fields) AND json_type(override_fields)='object'),
    actual_start_at INTEGER,
    actual_end_at INTEGER,
    actual_start_date TEXT NOT NULL DEFAULT '',
    actual_end_date TEXT NOT NULL DEFAULT '',
    version INTEGER NOT NULL CHECK(version>0),
    PRIMARY KEY(event_id,original_key),
    CHECK ((action='cancel' AND override_fields='{}' AND actual_start_at IS NULL AND actual_end_at IS NULL
             AND actual_start_date='' AND actual_end_date='')
        OR (action='override' AND override_fields<>'{}' AND length(actual_start_date)=10 AND length(actual_end_date)=10
            AND ((actual_start_at IS NULL AND actual_end_at IS NULL AND actual_start_date<actual_end_date)
              OR (actual_start_at IS NOT NULL AND actual_end_at IS NOT NULL AND actual_start_at<actual_end_at))))
);
CREATE INDEX calendar_exception_dates ON calendar_event_exceptions(actual_start_date,actual_end_date)
    WHERE action='override' AND actual_start_at IS NULL;
CREATE INDEX calendar_exception_times ON calendar_event_exceptions(actual_start_at,actual_end_at)
    WHERE action='override' AND actual_start_at IS NOT NULL;
CREATE INDEX calendar_exception_keys ON calendar_event_exceptions(original_key,event_id);

CREATE TABLE calendar_occurrence_map (
    old_event_id INTEGER NOT NULL REFERENCES calendar_events(id),
    old_key TEXT NOT NULL CHECK(length(old_key)=10),
    new_event_id INTEGER NOT NULL REFERENCES calendar_events(id),
    new_key TEXT NOT NULL CHECK(length(new_key)=10),
    PRIMARY KEY(old_event_id,old_key),
    UNIQUE(new_event_id,new_key)
);
