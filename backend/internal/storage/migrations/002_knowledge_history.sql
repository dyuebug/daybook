-- 日序以一个数据库对应一位所有者。草稿标识独立于授权凭证，重新配对时保持不变。
CREATE TABLE kb_scope(
    id INTEGER PRIMARY KEY CHECK(id=1),
    instance_id TEXT NOT NULL,
    user_id TEXT NOT NULL
);
INSERT INTO kb_scope(id,instance_id,user_id) VALUES(1,lower(hex(randomblob(16))),lower(hex(randomblob(16))));

-- 复合主键同时支持单篇按修订号倒序列举、读取指定版本和清理最旧版本。
CREATE TABLE kb_versions(
    node_id TEXT NOT NULL REFERENCES kb_documents(node_id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK(revision > 0),
    created_at INTEGER NOT NULL,
    reason TEXT NOT NULL CHECK(reason IN ('initial','manual','auto','rename','before_save','before_restore','restore')),
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    PRIMARY KEY(node_id,revision)
);
