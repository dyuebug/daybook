package knowledge

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

type homeResponse struct {
	Count, Bytes                      int
	Edited, Recent, Pinned, Favorites []homeItem
}

func personalClient(t *testing.T, db *sql.DB) (func(string, any, int) string, func() homeResponse) {
	t.Helper()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeHTTP(db, "", w, r) })
	call := func(path string, data any, status int) string {
		t.Helper()
		body := ""
		if data != nil {
			b, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			body = string(b)
		}
		return testutil.Request(t, handler, "/api/knowledge/"+path, body, status).Body.String()
	}
	home := func() homeResponse {
		t.Helper()
		var h homeResponse
		res := call("home", nil, 200)
		if err := json.Unmarshal([]byte(res), &h); err != nil || h.Recent == nil || h.Edited == nil || h.Favorites == nil || h.Pinned == nil || strings.Contains(res, `"body":`) {
			t.Fatalf("首页应返回列表且不包含正文 %s %v", res, err)
		}
		return h
	}
	return call, home
}

func TestPersonalFavoritesAndPinOrder(t *testing.T) {
	db := testutil.Open(t)
	call, home := personalClient(t, db)
	if h := home(); h.Count != 0 || h.Bytes != 0 {
		t.Fatalf("空首页 %+v", h)
	}
	a, b, c := makeDocument(t, db), makeDocument(t, db), makeDocument(t, db)
	if _, err := db.Exec(`INSERT INTO kb_attachments(id,name,ext,mime,size,sha256,width,height,created_at,updated_at)
		VALUES('test','a.txt','txt','text/plain',123,'',0,0,1,1)`); err != nil {
		t.Fatal(err)
	}
	favorite := func(id, kind string, enabled bool) {
		call("favorites/set", map[string]any{"id": id, "kind": kind, "enabled": enabled}, 200)
	}
	for range 2 {
		favorite(a.ID, "document", true)
		favorite(b.BookID, "book", true)
		for _, d := range []Document{a, b, c} {
			call("pins/set", map[string]any{"id": d.ID, "enabled": true}, 200)
		}
	}
	if h := home(); h.Count != 3 || h.Bytes != 123 || len(h.Favorites) != 2 || len(h.Pinned) != 3 || h.Pinned[0].ID != a.ID {
		t.Fatalf("收藏、置顶未去重或统计错误 %+v", h)
	}
	var status readingState
	if err := json.Unmarshal([]byte(call("personal?id="+a.ID, nil, 200)), &status); err != nil || !status.Favorite || !status.Pinned {
		t.Fatalf("文档状态不正确 %+v %v", status, err)
	}
	call("pins/set", map[string]any{"id": b.BookID, "enabled": true}, 404)
	call("favorites/set", map[string]any{"id": a.ID, "kind": "document"}, 400)
	for _, ids := range [][]string{{c.ID, c.ID, b.ID}, {a.ID, b.ID}, {b.ID, c.ID, b.BookID}} {
		call("pins/reorder", pinOrder{IDs: ids}, 409)
	}
	if home().Pinned[0].ID != a.ID {
		t.Fatal("无效排序不应部分提交")
	}
	hidden := mustRun(t, db, bookVisibility(false), change{b.BookID, 1})
	if h := home(); h.Count != 2 || len(h.Favorites) != 1 || h.Favorites[0].ID != a.ID || len(h.Pinned) != 2 {
		t.Fatalf("已删知识库仍显示 %+v", h)
	}
	call("pins/reorder", pinOrder{IDs: []string{c.ID, a.ID}}, 200)
	mustRun(t, db, bookVisibility(true), change{hidden.ID, hidden.Revision})
	if h := home(); len(h.Pinned) != 3 || h.Pinned[0].ID != c.ID || h.Pinned[1].ID != b.ID || h.Pinned[2].ID != a.ID {
		t.Fatalf("恢复后的置顶顺序 %+v", h.Pinned)
	}
	favorite(a.ID, "document", false)
	favorite(b.BookID, "book", false)
	call("pins/set", map[string]any{"id": c.ID, "enabled": false}, 200)
	if h := home(); len(h.Favorites) != 0 || len(h.Pinned) != 2 {
		t.Fatalf("收藏与置顶相互影响 %+v", h)
	}
}

func TestPersonalLegacyPosition(t *testing.T) {
	db := testutil.Open(t)
	d := makeDocument(t, db)
	legacy, top := 0.75, 0.0
	open := visitInput{ID: d.ID, InitialPosition: &legacy}
	first := mustRun(t, db, recordVisit, open)
	if first.Position != legacy {
		t.Fatal("首次访问没有迁移旧进度")
	}
	mustRun(t, db, recordVisit, visitInput{ID: d.ID, VisitedAt: first.VisitedAt, Position: &top})
	if mustRun(t, db, recordVisit, open).Position != 0 {
		t.Fatal("后续访问不应覆盖另一设备的零进度")
	}
}

func TestPersonalVisitsAndEditing(t *testing.T) {
	db := testutil.Open(t)
	call, home := personalClient(t, db)
	d := makeDocument(t, db)
	open := func() visitState {
		var state visitState
		if err := json.Unmarshal([]byte(call("recent/visit", map[string]any{"id": d.ID}, 200)), &state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	save := func(visit int64, position float64, status int) {
		call("recent/visit", visitInput{ID: d.ID, Position: &position, VisitedAt: visit}, status)
	}
	first := open()
	save(0, 0.5, 400)
	save(first.VisitedAt, 1.1, 400)
	save(first.VisitedAt, 0.4, 200)
	next := open()
	if next.VisitedAt <= first.VisitedAt || next.Position != 0.4 {
		t.Fatal("重复访问丢失阅读进度", next)
	}
	save(next.VisitedAt, 0.6, 200)
	save(first.VisitedAt, 0.1, 200)
	if h := home(); len(h.Recent) != 1 || h.Recent[0].VisitedAt != next.VisitedAt || h.Recent[0].Position != 0.6 {
		t.Fatalf("访问记录重复或被旧页面覆盖 %+v", h)
	}
	if current := mustRun(t, db, document, d.ID); current.Revision != d.Revision || current.UpdatedAt != d.UpdatedAt {
		t.Fatal("访问改变了文档时间或版本")
	}
	// 人为设置早于当前时钟的编辑时间，避免同一毫秒内误通过。
	if _, err := db.Exec("UPDATE kb_document_edits SET edited_at=1 WHERE node_id=?", d.ID); err != nil {
		t.Fatal(err)
	}
	other := mustRun(t, db, saveBook, bookInput{Name: "新库"})
	moved := mustRun(t, db, move, moveInput{change: change{d.ID, d.Revision}, BookID: other.ID})
	trash := mustRun(t, db, deleteNode, change{moved.ID, moved.Revision})
	if h := home(); len(h.Recent) != 0 || len(h.Edited) != 0 {
		t.Fatal("回收站文档应隐藏", h)
	}
	call("recent/visit", map[string]any{"id": d.ID}, 404)
	mustRun(t, db, restoreNode, change{trash.ID, trash.Revision})
	if h := home(); len(h.Recent) != 1 || h.Recent[0].BookID != other.ID || h.Recent[0].UpdatedAt != 1 || h.Recent[0].Position != 0.6 {
		t.Fatal("移动、回收与恢复应保留编辑时间和阅读位置", h)
	}
	d = mustRun(t, db, document, d.ID)
	d = editDocument(t, db, d, "新正文", false)
	if h := home(); h.Edited[0].UpdatedAt != d.UpdatedAt || h.Recent[0].VisitedAt != next.VisitedAt {
		t.Fatal("编辑时间和访问时间应独立更新", h)
	}
	call("recent/clear", struct{}{}, 200)
	save(next.VisitedAt, 0.8, 200)
	if h := home(); len(h.Recent) != 0 || len(h.Edited) != 1 {
		t.Fatal("迟到的进度不能重建记录", h)
	}
	reopened := open()
	save(next.VisitedAt, 0.8, 200)
	if reopened.VisitedAt <= next.VisitedAt || reopened.Position != 0 || home().Recent[0].Position != 0 {
		t.Fatal("清空后应从头阅读，迟到的旧进度不能写入新记录")
	}
}

func TestPersonalRenameAndFolder(t *testing.T) {
	db := testutil.Open(t)
	call, home := personalClient(t, db)
	d := makeDocument(t, db)
	folder := mustRun(t, db, createFolder, createInput{BookID: d.BookID, Title: "目录"})
	call("personal", nil, 400)
	call("personal?id="+folder.ID, nil, 404)
	call("favorites/set", map[string]any{"id": folder.ID, "kind": "document", "enabled": true}, 400)
	call("pins/set", map[string]any{"id": folder.ID, "enabled": true}, 400)
	call("recent/visit", map[string]any{"id": folder.ID}, 400)
	if _, err := db.Exec("UPDATE kb_document_edits SET edited_at=1 WHERE node_id=?", d.ID); err != nil {
		t.Fatal(err)
	}
	renamed := mustRun(t, db, rename, renameInput{change{d.ID, d.Revision}, "更新标题"})
	h := home()
	if h.Count != 1 || len(h.Edited) != 1 || h.Edited[0].Title != renamed.Title || h.Edited[0].UpdatedAt != renamed.UpdatedAt ||
		len(h.Pinned)+len(h.Favorites)+len(h.Recent) != 0 {
		t.Fatalf("目录不能进入个人列表，重命名应独立记录编辑时间 %+v", h)
	}
}

func TestPersonalHomeListLimit(t *testing.T) {
	db := testutil.Open(t)
	call, home := personalClient(t, db)
	for range 22 {
		d := makeDocument(t, db)
		call("recent/visit", map[string]any{"id": d.ID}, 200)
		call("pins/set", map[string]any{"id": d.ID, "enabled": true}, 200)
		call("favorites/set", map[string]any{"id": d.ID, "kind": "document", "enabled": true}, 200)
	}
	h := home()
	if h.Count != 22 || len(h.Recent) != 20 || len(h.Edited) != 20 || len(h.Pinned) != 22 || len(h.Favorites) != 22 {
		t.Fatal("首页列表上限错误")
	}
}
