package knowledge

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestDuplicateSubtree(t *testing.T) {
	db := testutil.Open(t)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeHTTP(db, t.TempDir(), w, r) })
	b := mustRun(t, db, saveBook, bookInput{Name: "资料"})
	src := mustRun(t, db, createFolder, createInput{b.ID, "", "源目录"})
	folder := mustRun(t, db, createFolder, createInput{b.ID, src.ID, "子目录"})
	other := linkDoc(t, db, b.ID, folder.ID, "链接目标", "正文")
	hidden := linkDoc(t, db, b.ID, src.ID, "回收站", "文档")
	mustRun(t, db, deleteNode, change{hidden.ID, hidden.Revision})
	asset := strings.Repeat("b", 32)
	if _, err := db.Exec(`INSERT INTO kb_attachments(id,name,ext,mime,size,sha256,width,height,created_at,updated_at)
 VALUES(?,'资料.txt','txt','text/plain',10,'digest',0,0,1,1)`, asset); err != nil {
		t.Fatal(err)
	}
	doc := linkDoc(t, db, b.ID, src.ID, "阅读笔记", "[[链接目标]] [附件](assets/"+asset+".txt)")
	tag := mustRun(t, db, saveTag, tagInput{Name: "重点"})
	on := true
	mustRun(t, db, setTag, tagLink{doc.ID, tag.ID, &on})
	payload := func(n Node) string {
		x, err := treeVersionForCopy(db, b.ID)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`{"id":"%s","title":"副本","revision":%d,"treeRevision":%d}`, n.ID, n.Revision, x)
	}
	req := payload(src)
	const route = "/api/knowledge/nodes/copy"
	doCopy := func(req string) Node {
		res := testutil.Request(t, handler, route, req, 200)
		var n Node
		if err := json.Unmarshal(res.Body.Bytes(), &n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	dst := doCopy(req)
	if !dst.HasChildren || dst.ID == src.ID || dst.Title != "副本" {
		t.Fatal(dst)
	}
	testutil.Request(t, handler, route, req, 409)
	var ok bool
	if err := db.QueryRow(`SELECT (SELECT count(*) FROM kb_nodes WHERE parent_id=?1)=2
 AND EXISTS(SELECT 1 FROM kb_nodes a JOIN kb_nodes b ON b.parent_id=a.parent_id AND b.sort_order>a.sort_order
 JOIN kb_documents d ON d.node_id=b.id JOIN kb_document_tags dt ON dt.node_id=b.id
 JOIN kb_document_attachments da ON da.node_id=b.id JOIN kb_document_links l ON l.source_id=b.id
 WHERE a.parent_id=?1 AND a.title='子目录' AND b.title='阅读笔记' AND d.body=?2 AND dt.tag_id=?3 AND da.attachment_id=?4 AND l.target_id=?5)
 AND (SELECT count(*) FROM kb_nodes WHERE title='链接目标')=2`, dst.ID, doc.Body, tag.ID, asset, other.ID).Scan(&ok); err != nil || !ok {
		t.Fatal("副本层级、顺序或引用错误", err)
	}
	fresh := doCopy(payload(doc.Node))
	if curr := mustRun(t, db, document, fresh.ID); curr.Body != doc.Body || curr.ParentID != src.ID || curr.Revision != 1 {
		t.Fatal(curr)
	}
	if _, err := db.Exec("CREATE TRIGGER fail_copy BEFORE INSERT ON kb_document_tags BEGIN SELECT RAISE(ABORT,'test'); END"); err != nil {
		t.Fatal(err)
	}
	retry := payload(src)
	testutil.Request(t, handler, route, retry, 500)
	if retry != payload(src) {
		t.Fatal("中断后树版本未回滚")
	}
	testutil.Request(t, handler, route, payload(hidden.Node), 404)
}

func treeVersionForCopy(db *sql.DB, id string) (int64, error) {
	var version int64
	err := db.QueryRow("SELECT tree_revision FROM kb_books WHERE id=?", id).Scan(&version)
	return version, err
}
