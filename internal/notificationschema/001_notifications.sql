CREATE TABLE notification_marks(
 id TEXT PRIMARY KEY, is_read INTEGER NOT NULL, deleted INTEGER NOT NULL,
 until_at INTEGER NOT NULL, revision INTEGER NOT NULL
);
CREATE TABLE automation_rules(
 id TEXT PRIMARY KEY, version INTEGER NOT NULL, enabled INTEGER NOT NULL,
 config TEXT NOT NULL, since INTEGER NOT NULL, binding TEXT NOT NULL
);
CREATE TABLE automation_runs(
 id INTEGER PRIMARY KEY AUTOINCREMENT, rule_id TEXT NOT NULL, version INTEGER NOT NULL,
 cycle TEXT NOT NULL, template TEXT NOT NULL, at INTEGER NOT NULL, state TEXT NOT NULL,
 message TEXT NOT NULL, error TEXT NOT NULL, channel TEXT NOT NULL, attempts INTEGER NOT NULL,
 next_at INTEGER NOT NULL, UNIQUE(rule_id,cycle)
);
CREATE INDEX automation_history ON automation_runs(rule_id,id DESC);
INSERT INTO prefs(key,value) VALUES('notifications.schema','1');
