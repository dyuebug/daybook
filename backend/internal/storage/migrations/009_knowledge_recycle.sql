-- 删除批次内的节点保存删除时的路径。整库隐藏时节点不可被直接改名或移动。
CREATE TABLE kb_recycle_paths(
    node_id TEXT PRIMARY KEY NOT NULL REFERENCES kb_nodes(id) ON DELETE CASCADE,
    book_name TEXT NOT NULL,
    path TEXT NOT NULL
);

-- 升级前未保存路径，只能按仍在数据库中的目录结构回填。
WITH RECURSIVE tree(id,title,path,depth) AS (
    SELECT id,title,'',1 FROM kb_nodes WHERE parent_id IS NULL
    UNION ALL
    SELECT n.id,n.title,CASE WHEN t.path='' THEN t.title ELSE t.path || ' / ' || t.title END,t.depth+1
    FROM kb_nodes n JOIN tree t ON n.parent_id=t.id WHERE t.depth<64
)
INSERT INTO kb_recycle_paths(node_id,book_name,path)
SELECT n.id,b.name,t.path FROM kb_nodes n JOIN kb_books b ON b.id=n.book_id JOIN tree t ON t.id=n.id
WHERE n.deleted_at IS NOT NULL;
