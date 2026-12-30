CREATE TABLE link_items(
 id TEXT PRIMARY KEY NOT NULL, instance TEXT NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN ('project','goal','tag','inbox')),
 title TEXT NOT NULL, description TEXT NOT NULL, category TEXT NOT NULL,
 status TEXT NOT NULL, start TEXT NOT NULL, end TEXT NOT NULL,
 version INTEGER NOT NULL CHECK(version>0), created INTEGER NOT NULL, updated INTEGER NOT NULL,
 options TEXT NOT NULL CHECK(json_valid(options))
);
CREATE UNIQUE INDEX link_tag_names ON link_items(instance,lower(title)) WHERE kind='tag';
CREATE INDEX link_catalog ON link_items(instance,kind,status,updated);
CREATE TABLE link_edges(
 source TEXT NOT NULL, target TEXT NOT NULL, created INTEGER NOT NULL,
 PRIMARY KEY(source,target), CHECK(source<>target)
) WITHOUT ROWID;
CREATE INDEX link_reverse ON link_edges(target,source);
CREATE TABLE link_history(
 item TEXT NOT NULL REFERENCES link_items(id) ON DELETE CASCADE,
 version INTEGER NOT NULL, action TEXT NOT NULL, at INTEGER NOT NULL,
 current INTEGER NOT NULL, total INTEGER NOT NULL, memo TEXT NOT NULL,
 PRIMARY KEY(item,version)
) WITHOUT ROWID;
CREATE TABLE link_receipts(
 instance TEXT NOT NULL, request TEXT NOT NULL, fingerprint TEXT NOT NULL, result TEXT NOT NULL,
 PRIMARY KEY(instance,request)
) WITHOUT ROWID;
INSERT INTO prefs(key,value) VALUES ('links.schema','1');
