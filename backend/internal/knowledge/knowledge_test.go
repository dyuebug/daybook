package knowledge

import (
	"database/sql"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestTitleAndBodyLimits(t *testing.T) {
	if !validTitle(strings.Repeat("文", 200)) || validTitle(strings.Repeat("文", 201)) || validTitle("a\nb") || validTitle("") {
		t.Fatal("按字符验证非空单行标题")
	}
	s := strings.Repeat("文", maxBody/3) + "ab"
	if len(s) != maxBody || validateBody(s) != nil || validateBody(s+"x") != errSize || validateBody("a\x00b") != errInput {
		t.Fatal("正文限制应按 UTF-8 字节计算")
	}
}

func mustRun[P, R any](t *testing.T, db *sql.DB, fn func(*sql.Tx, P) (R, error), p P) R {
	t.Helper()
	v, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return fn(tx, p) })
	if err != nil {
		t.Fatal(err)
	}
	return v.(R)
}

func TestDepthAndCycle(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "层级"})
	var root, last Node
	for i := 1; i <= maxDepth; i++ {
		last = mustRun(t, db, createFolder, createInput{b.ID, last.ID, "目录"})
		if i == 1 {
			root = last
		}
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = createFolder(tx, createInput{b.ID, last.ID, "超限"}); err != errDepth {
		t.Fatalf("层级限制: %v", err)
	}
	for _, parent := range []string{root.ID, last.ID} {
		if _, err = move(tx, moveInput{change: change{root.ID, root.Revision}, BookID: b.ID, ParentID: parent}); err != errCycle {
			t.Fatalf("未拒绝循环: %v", err)
		}
	}
	other, err := createFolder(tx, createInput{b.ID, "", "另一个根"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = move(tx, moveInput{change: change{root.ID, root.Revision}, BookID: b.ID, ParentID: other.ID}); err != errDepth {
		t.Fatalf("移动应计算整棵子树高度: %v", err)
	}
}

func TestMoveRollbackAndRestore(t *testing.T) {
	db := testutil.Open(t)
	a := mustRun(t, db, saveBook, bookInput{Name: "来源"})
	b := mustRun(t, db, saveBook, bookInput{Name: "目标"})
	folder := mustRun(t, db, createFolder, createInput{a.ID, "", "资料"})
	doc := mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{a.ID, folder.ID, "原文"}, Body: "引用 ' ? % 中文"})
	deleted := mustRun(t, db, deleteNode, change{doc.ID, doc.Revision})
	readBook := func(tx *sql.Tx, id string) (Book, error) { return book(tx, id, false) }
	a = mustRun(t, db, readBook, a.ID)
	// 确认后代已写入目标库之后再使根节点更新失败。
	_, err := db.Exec(`CREATE TEMP TRIGGER fail_root BEFORE UPDATE OF book_id ON kb_nodes
 WHEN OLD.parent_id IS NULL AND EXISTS(SELECT 1 FROM kb_nodes WHERE parent_id=OLD.id AND book_id=NEW.book_id)
 BEGIN SELECT RAISE(ABORT,'fail_root'); END`)
	if err != nil {
		t.Fatal(err)
	}
	p := moveInput{change: change{folder.ID, folder.Revision}, BookID: b.ID}
	_, err = execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return move(tx, p) })
	if err == nil || !strings.Contains(err.Error(), "fail_root") {
		t.Fatalf("未触发预期故障: %v", err)
	}
	for _, want := range []Book{a, b} {
		if got := mustRun(t, db, readBook, want.ID); got != want {
			t.Fatalf("失败后库版本变化: %+v", got)
		}
	}
	trash := mustRun(t, db, deletedNodes, a.ID)
	if len(trash) != 1 || trash[0].ID != doc.ID || trash[0].Revision != deleted.Revision || trash[0].ParentID != folder.ID {
		t.Fatalf("后代未回滚: %+v", trash)
	}
	if _, err = db.Exec("DROP TRIGGER fail_root"); err != nil {
		t.Fatal(err)
	}
	folder = mustRun(t, db, move, p)
	trash = mustRun(t, db, deletedNodes, b.ID)
	if len(trash) != 1 || trash[0].ID != doc.ID || trash[0].Revision != deleted.Revision+1 {
		t.Fatalf("回收列表未随父节点移动: %+v", trash)
	}
	other := mustRun(t, db, createFolder, createInput{b.ID, folder.ID, "占用旧位置"})
	dir := mustRun(t, db, deleteNode, change{folder.ID, folder.Revision})
	restore := change{doc.ID, trash[0].Revision}
	if _, err = execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return restoreNode(tx, restore) }); err != errRestore {
		t.Fatalf("父目录隐藏时应拒绝恢复: %v", err)
	}
	mustRun(t, db, restoreNode, change{dir.ID, dir.Revision})
	mustRun(t, db, restoreNode, restore)
	got := mustRun(t, db, document, doc.ID)
	if got.Body != doc.Body || got.BookID != b.ID || got.ParentID != folder.ID || got.SortOrder <= other.SortOrder {
		t.Fatalf("恢复错误: %+v", got)
	}
}

func TestInsertionAndDocumentRevision(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "混排"})
	doc := mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{b.ID, "", "引号 ' 测试"}, Body: "原文"})
	before := doc.ID
	for range 14 {
		n := mustRun(t, db, createFolder, createInput{b.ID, "", "插到首位"})
		moved := mustRun(t, db, move, moveInput{change: change{n.ID, n.Revision}, BookID: b.ID, BeforeID: before})
		before = moved.ID
	}
	level := mustRun(t, db, func(tx *sql.Tx, id string) (Tree, error) { return tree(tx, id, "") }, b.ID)
	if len(level.Nodes) != 15 || level.Nodes[0].ID != before || level.Nodes[14].ID != doc.ID {
		t.Fatalf("重新编号后顺序错误: %+v", level)
	}
	for i := 1; i < len(level.Nodes); i++ {
		if level.Nodes[i].SortOrder <= level.Nodes[i-1].SortOrder {
			t.Fatalf("排序值重复: %+v", level)
		}
	}
	body := doc.Body
	p := saveDocumentInput{renameInput: renameInput{change{doc.ID, doc.Revision}, doc.Title}, Body: &body}
	same := mustRun(t, db, saveDocument, p)
	if same.Revision != doc.Revision {
		t.Fatal("正文未变化时不应推进版本")
	}
	body = ""
	cleared := mustRun(t, db, saveDocument, p)
	if cleared.Revision != doc.Revision+1 || mustRun(t, db, document, doc.ID).Body != "" {
		t.Fatal("显式清空正文失败")
	}
}
