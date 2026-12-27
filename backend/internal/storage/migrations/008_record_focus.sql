-- task_migrations v6。会话和有效时间片段均使用 Unix 秒，个人时区只用于展示及自然日切分。
CREATE TABLE focus_settings (
    id INTEGER PRIMARY KEY CHECK(id=1),
    version INTEGER NOT NULL DEFAULT 0 CHECK(version>=0),
    work INTEGER NOT NULL DEFAULT 25 CHECK(work BETWEEN 1 AND 1440),
    short INTEGER NOT NULL DEFAULT 5 CHECK(short BETWEEN 1 AND 1440),
    long INTEGER NOT NULL DEFAULT 15 CHECK(long BETWEEN 1 AND 1440),
    rounds INTEGER NOT NULL DEFAULT 4 CHECK(rounds BETWEEN 1 AND 100),
    cycle INTEGER NOT NULL DEFAULT 0 CHECK(cycle>=0 AND cycle<rounds),
    notify INTEGER NOT NULL DEFAULT 0 CHECK(notify IN (0,1))
);
INSERT INTO focus_settings(id) VALUES(1);

CREATE TABLE focus_sessions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id INTEGER REFERENCES task_meta(record_id) ON DELETE SET NULL,
    title TEXT NOT NULL DEFAULT '',
    mode TEXT NOT NULL CHECK(mode IN ('pomodoro','countup','short','long')),
    planned INTEGER NOT NULL CHECK((mode='countup' AND planned=0) OR (mode!='countup' AND planned BETWEEN 60 AND 86400)),
    elapsed INTEGER NOT NULL DEFAULT 0 CHECK(elapsed>=0 AND (planned=0 OR elapsed<=planned)),
    started_at INTEGER NOT NULL,
    resumed_at INTEGER,
    target_at INTEGER,
    paused_at INTEGER,
    ended_at INTEGER,
    state TEXT NOT NULL CHECK(state IN ('running','paused','finished','discarded','skipped')),
    note TEXT NOT NULL DEFAULT '',
    notify INTEGER NOT NULL DEFAULT 0 CHECK(notify IN (0,1)),
    deleted_at INTEGER,
    CHECK((state='running')=(resumed_at IS NOT NULL)),
    CHECK((state='paused')=(paused_at IS NOT NULL)),
    CHECK((state='running' AND planned>0)=(target_at IS NOT NULL)),
    CHECK((state IN ('running','paused'))=(ended_at IS NULL)),
    CHECK(deleted_at IS NULL OR ended_at IS NOT NULL)
);
CREATE UNIQUE INDEX focus_single_active ON focus_sessions((1)) WHERE state IN ('running','paused');
CREATE INDEX focus_by_task ON focus_sessions(task_id,ended_at DESC) WHERE state='finished' AND deleted_at IS NULL;
CREATE INDEX focus_history ON focus_sessions(ended_at DESC,id DESC) WHERE state='finished' AND deleted_at IS NULL;

-- 仅保存专注的有效时间段。暂停、结束时封口，避免整段归入结束日或把暂停计入跨日统计。
CREATE TABLE focus_segments (
    id INTEGER PRIMARY KEY,
    session_id INTEGER NOT NULL REFERENCES focus_sessions(id) ON DELETE CASCADE,
    started_at INTEGER NOT NULL,
    ended_at INTEGER NOT NULL CHECK(ended_at>started_at)
);
CREATE INDEX focus_segment_session ON focus_segments(session_id);
CREATE INDEX focus_segment_end ON focus_segments(ended_at);
