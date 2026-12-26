CREATE TABLE kb_tags(
    id TEXT PRIMARY KEY NOT NULL,
    name TEXT NOT NULL CHECK(length(name)>0),
    normalized TEXT NOT NULL UNIQUE,
    color TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);
CREATE TABLE kb_document_tags(
    node_id TEXT NOT NULL REFERENCES kb_documents(node_id) ON DELETE CASCADE,
    tag_id TEXT NOT NULL REFERENCES kb_tags(id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    PRIMARY KEY(node_id,tag_id)
);
CREATE INDEX kb_tag_documents ON kb_document_tags(tag_id,node_id);

-- 持久整数键不依赖 VACUUM 可能改变的隐含 rowid。无 FTS 的环境同样保留变更。
CREATE TABLE kb_search_rows(
    seq INTEGER PRIMARY KEY,
    node_id TEXT NOT NULL UNIQUE,
    dirty INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX kb_search_pending ON kb_search_rows(seq) WHERE dirty=1;
INSERT INTO kb_search_rows(node_id) SELECT node_id FROM kb_documents;
CREATE TRIGGER kb_index_insert AFTER INSERT ON kb_documents BEGIN
    INSERT INTO kb_search_rows(node_id) VALUES(NEW.node_id)
      ON CONFLICT(node_id) DO UPDATE SET dirty=1;
END;
CREATE TRIGGER kb_index_body AFTER UPDATE OF body ON kb_documents WHEN NEW.body<>OLD.body BEGIN
    UPDATE kb_search_rows SET dirty=1 WHERE node_id=NEW.node_id;
END;
CREATE TRIGGER kb_index_title AFTER UPDATE OF title ON kb_nodes WHEN NEW.title<>OLD.title BEGIN
    UPDATE kb_search_rows SET dirty=1 WHERE node_id=NEW.id;
END;
CREATE TRIGGER kb_index_delete AFTER DELETE ON kb_documents BEGIN
    UPDATE kb_search_rows SET dirty=1 WHERE node_id=OLD.node_id;
END;
