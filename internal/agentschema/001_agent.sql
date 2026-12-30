CREATE TABLE assistant_plans(
 id TEXT PRIMARY KEY NOT NULL,
 scope TEXT NOT NULL,
 conversation TEXT NOT NULL,
 version INTEGER NOT NULL CHECK(version>0),
 payload TEXT NOT NULL CHECK(json_valid(payload))
);
CREATE INDEX assistant_history ON assistant_plans(scope,conversation);
CREATE TABLE assistant_actions(
 scope TEXT NOT NULL,
 request TEXT NOT NULL,
 fingerprint TEXT NOT NULL,
 plan TEXT NOT NULL REFERENCES assistant_plans(id),
 version INTEGER NOT NULL,
 operation TEXT NOT NULL,
 state TEXT NOT NULL,
 created INTEGER NOT NULL,
 PRIMARY KEY(scope,request),
 UNIQUE(plan,version)
);
INSERT INTO prefs(key,value) VALUES('agent.schema','1');
