package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

const kbPrefix = "/api/knowledge/"

// 只依赖 HTTP 契约，避免生产结构变化时测试跟着改动而漏掉接口回归。
type kbResult struct {
	ID, BookID, ParentID, Kind, Title, Name, Description, Body string
	InstanceID, UserID                                         string
	Revision, TreeRevision, SortOrder                          int64
	Nodes                                                      []kbResult
}

type kbPayload map[string]any

func (r kbResult) ref() kbPayload {
	return kbPayload{"id": r.ID, "revision": r.Revision}
}

func kbJSON(t *testing.T, in kbPayload) string {
	t.Helper()
	if in == nil {
		return ""
	}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func kbCall(t *testing.T, api http.Handler, path string, in kbPayload) kbResult {
	t.Helper()
	w := testutil.Request(t, api, kbPrefix+path, kbJSON(t, in), 200)
	var out kbResult
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	if strings.HasPrefix(path, "tree?") {
		if out.Nodes == nil || out.TreeRevision < 1 || strings.Contains(w.Body.String(), `"body":`) {
			t.Fatalf("目录必须有数组和版本，且不含正文字段: %s", w.Body)
		}
	} else if out.ID == "" || out.Revision < 1 {
		t.Fatalf("%s 缺少 ID 或版本: %s", path, w.Body)
	}
	return out
}

func kbTree(t *testing.T, api http.Handler, bookID, parentID string, ids ...string) int64 {
	t.Helper()
	got := kbCall(t, api, "tree?bookId="+bookID+"&parentId="+parentID, nil)
	if len(got.Nodes) != len(ids) {
		t.Fatalf("目录 %s: 得到 %+v，预期 %v", parentID, got.Nodes, ids)
	}
	for i, n := range got.Nodes {
		if n.ID != ids[i] || n.BookID != bookID || n.ParentID != parentID || (i > 0 && n.SortOrder <= got.Nodes[i-1].SortOrder) {
			t.Fatalf("目录位置或排序错误: %+v，预期 %v", got.Nodes, ids)
		}
	}
	return got.TreeRevision
}

func TestKnowledgeAccessAndBooks(t *testing.T) {
	a := testApp(t)
	local, remote := a.routes(), newApp(a.db, false).routes()
	const save = kbPrefix + "books/save"
	const body = `{"name":"学习","description":"技术笔记"}`
	testutil.Request(t, local, save, body, 403, "X-Daybook", "")
	testutil.Request(t, local, save, body, 403, "Origin", "https://other.invalid")
	testutil.Request(t, remote, save, body, 401)
	auth := "Bearer " + storage.Pref(a.db, "pair")
	testutil.Request(t, remote, save, body, 200, "Authorization", auth)
	testutil.Request(t, local, "/api/settings", `{"action":"pair"}`, 200)
	testutil.Request(t, remote, kbPrefix+"books", "", 401, "Authorization", auth)
	books := func() []kbResult {
		t.Helper()
		var list []kbResult
		w := testutil.Request(t, local, kbPrefix+"books", "", 200)
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || list == nil {
			t.Fatalf("知识库列表: %s %v", w.Body, err)
		}
		return list
	}
	list := books()
	if len(list) != 1 || list[0].Name != "学习" {
		t.Fatalf("本机与配对端数据不一致: %+v", list)
	}
	b := kbCall(t, local, "book?id="+list[0].ID, nil)
	if b.Description != "技术笔记" {
		t.Fatalf("详情: %+v", b)
	}
	update := b.ref()
	update["name"] = "学习资料"
	edited := kbCall(t, local, "books/save", update)
	if edited.ID != b.ID || edited.Name != "学习资料" || edited.Revision <= b.Revision {
		t.Fatalf("编辑: %+v", edited)
	}
	testutil.Request(t, local, save, kbJSON(t, update), 409)
	doc := kbCall(t, local, "documents/create", kbPayload{"bookId": b.ID, "title": "记录", "body": "保留正文"})
	edited = kbCall(t, local, "book?id="+b.ID, nil)
	deleted := kbCall(t, local, "books/delete", edited.ref())
	if len(books()) != 0 {
		t.Fatal("已删除知识库仍然可见")
	}
	var hidden []kbResult
	w := testutil.Request(t, local, kbPrefix+"books?deleted=1", "", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &hidden); err != nil || len(hidden) != 1 || hidden[0].ID != b.ID || hidden[0].Revision != deleted.Revision {
		t.Fatalf("已删除库的恢复入口错误: %s", w.Body)
	}
	testutil.Request(t, local, kbPrefix+"document?id="+doc.ID, "", 404)
	kbCall(t, local, "books/restore", deleted.ref())
	if len(books()) != 1 || kbCall(t, local, "document?id="+doc.ID, nil).Body != "保留正文" {
		t.Fatal("知识库恢复后内容缺失")
	}
}

func TestKnowledgeTreeAndMove(t *testing.T) {
	api := testApp(t).routes()
	a := kbCall(t, api, "books/save", kbPayload{"name": "来源"})
	b := kbCall(t, api, "books/save", kbPayload{"name": "目标"})
	dir := kbCall(t, api, "folders/create", kbPayload{"bookId": a.ID, "title": "原目录"})
	rename := dir.ref()
	rename["title"] = "新目录"
	kbCall(t, api, "nodes/rename", rename)
	dir = kbCall(t, api, "node?id="+dir.ID, nil)
	if dir.Title != "新目录" || dir.Kind != "folder" {
		t.Fatalf("重命名: %+v", dir)
	}
	rootDoc := kbCall(t, api, "documents/create", kbPayload{"bookId": a.ID, "title": "首页", "body": "目录不应返回此正文"})
	child := kbCall(t, api, "folders/create", kbPayload{"bookId": a.ID, "parentId": dir.ID, "title": "第二层"})
	nested := kbCall(t, api, "documents/create", kbPayload{"bookId": a.ID, "parentId": child.ID, "title": "第三层", "body": "原始内容"})
	destDoc := kbCall(t, api, "documents/create", kbPayload{"bookId": b.ID, "title": "目标文档", "body": "内容"})
	rev := kbTree(t, api, a.ID, "", dir.ID, rootDoc.ID)
	reorder := kbPayload{"bookId": a.ID, "treeRevision": rev, "ids": []string{rootDoc.ID, dir.ID}}
	testutil.Request(t, api, kbPrefix+"nodes/reorder", kbJSON(t, reorder), 200)
	testutil.Request(t, api, kbPrefix+"nodes/reorder", kbJSON(t, reorder), 409)
	rev = kbTree(t, api, a.ID, "", rootDoc.ID, dir.ID)
	dir = kbCall(t, api, "node?id="+dir.ID, nil)
	move := dir.ref()
	move["bookId"], move["parentId"] = a.ID, child.ID
	testutil.Request(t, api, kbPrefix+"nodes/move", kbJSON(t, move), 400)
	if kbTree(t, api, a.ID, "", rootDoc.ID, dir.ID) != rev {
		t.Fatal("被拒绝的移动改变了目录版本")
	}
	kbTree(t, api, a.ID, dir.ID, child.ID)
	delete(move, "parentId")
	move["bookId"], move["beforeId"] = b.ID, destDoc.ID
	kbCall(t, api, "nodes/move", move)
	kbTree(t, api, a.ID, "", rootDoc.ID)
	kbTree(t, api, b.ID, "", dir.ID, destDoc.ID)
	kbTree(t, api, b.ID, dir.ID, child.ID)
	kbTree(t, api, b.ID, child.ID, nested.ID)
	got := kbCall(t, api, "document?id="+nested.ID, nil)
	if got.BookID != b.ID || got.Body != "原始内容" {
		t.Fatalf("跨库移动丢失内容: %+v", got)
	}
}

func TestKnowledgeSubtreeRestore(t *testing.T) {
	api := testApp(t).routes()
	b := kbCall(t, api, "books/save", kbPayload{"name": "项目"})
	dir := kbCall(t, api, "folders/create", kbPayload{"bookId": b.ID, "title": "目录"})
	doc := func(title string) kbResult {
		t.Helper()
		return kbCall(t, api, "documents/create", kbPayload{"bookId": b.ID, "parentId": dir.ID, "title": title, "body": title})
	}
	first, second := doc("先单独删除"), doc("随目录删除")
	first = kbCall(t, api, "nodes/delete", first.ref())
	dir = kbCall(t, api, "node?id="+dir.ID, nil)
	deleted := kbCall(t, api, "nodes/delete", dir.ref())
	kbTree(t, api, b.ID, "")
	var trash []kbResult
	w := testutil.Request(t, api, kbPrefix+"trash?bookId="+b.ID, "", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &trash); err != nil || len(trash) != 2 || strings.Contains(w.Body.String(), `"body":`) {
		t.Fatalf("回收列表应仅含两个删除批次的根节点元数据: %s", w.Body)
	}
	for _, n := range trash {
		if n.ID != first.ID && n.ID != dir.ID {
			t.Fatalf("回收列表不应单列随父目录删除的节点: %s", n.ID)
		}
	}
	testutil.Request(t, api, kbPrefix+"document?id="+second.ID, "", 404)
	kbCall(t, api, "nodes/restore", deleted.ref())
	kbTree(t, api, b.ID, dir.ID, second.ID)
	testutil.Request(t, api, kbPrefix+"document?id="+first.ID, "", 404)
	kbCall(t, api, "nodes/restore", first.ref())
	if kbCall(t, api, "document?id="+first.ID, nil).Body != "先单独删除" || kbCall(t, api, "document?id="+second.ID, nil).Body != "随目录删除" {
		t.Fatal("恢复正文不完整")
	}
}

func TestKnowledgeConcurrentSave(t *testing.T) {
	api := testApp(t).routes()
	b := kbCall(t, api, "books/save", kbPayload{"name": "并发"})
	doc := kbCall(t, api, "documents/create", kbPayload{"bookId": b.ID, "title": "原文", "body": "初稿"})
	// 两个请求读取同一份 revision，只允许一个成功，旧请求不得改写已保存的标题或正文。
	replies := make(chan *httptest.ResponseRecorder, 2)
	for _, title := range []string{"电脑修改", "手机修改"} {
		in := doc.ref()
		in["title"], in["body"] = title, title+"正文"
		r := httptest.NewRequest("POST", kbPrefix+"documents/save", strings.NewReader(kbJSON(t, in)))
		r.Host = "127.0.0.1:8765"
		r.Header.Set("X-Daybook", "1")
		go func() {
			w := httptest.NewRecorder()
			api.ServeHTTP(w, r)
			replies <- w
		}()
	}
	success, conflict := <-replies, <-replies
	if success.Code == 409 {
		success, conflict = conflict, success
	}
	var saved kbResult
	var problem struct{ Error string }
	if success.Code != 200 || conflict.Code != 409 || json.Unmarshal(success.Body.Bytes(), &saved) != nil || json.Unmarshal(conflict.Body.Bytes(), &problem) != nil || problem.Error == "" {
		t.Fatalf("并发结果 %d %s, %d %s", success.Code, success.Body, conflict.Code, conflict.Body)
	}
	got := kbCall(t, api, "document?id="+doc.ID, nil)
	if got.Revision != doc.Revision+1 || got.Revision != saved.Revision || got.Title != saved.Title || got.Body != got.Title+"正文" {
		t.Fatalf("保存结果: %+v 实际读取: %+v", saved, got)
	}
	testutil.Request(t, api, kbPrefix+"nodes/delete", kbJSON(t, doc.ref()), 409)
}

func TestKnowledgeInvalidInput(t *testing.T) {
	api := testApp(t).routes()
	for _, body := range []string{`{"name":"  "}`, `{"name":"知识库","unknown":1}`, `{"name":"知识库"}{}`} {
		testutil.Request(t, api, kbPrefix+"books/save", body, 400)
	}
	b := kbCall(t, api, "books/save", kbPayload{"name": "读写"})
	doc := kbCall(t, api, "documents/create", kbPayload{"bookId": b.ID, "title": "正文", "body": strings.Repeat("大", 50000)})
	invalid := kbPayload{"bookId": b.ID, "parentId": doc.ID, "title": "文档下不能新建目录"}
	testutil.Request(t, api, kbPrefix+"folders/create", kbJSON(t, invalid), 400)
	edit := doc.ref()
	edit["title"] = "漏传正文"
	testutil.Request(t, api, kbPrefix+"documents/save", kbJSON(t, edit), 400)
	edit["body"] = nil
	testutil.Request(t, api, kbPrefix+"documents/save", kbJSON(t, edit), 400)
	edit["body"] = strings.Repeat("x", (2<<20)+1)
	testutil.Request(t, api, kbPrefix+"documents/save", kbJSON(t, edit), 413)
	testutil.Request(t, api, kbPrefix+"books/save", kbJSON(t, kbPayload{"name": strings.Repeat("a", 130<<10)}), 413)
	got := kbCall(t, api, "document?id="+doc.ID, nil)
	if got.Title != doc.Title || got.Revision != doc.Revision || got.Body != strings.Repeat("大", 50000) {
		t.Fatal("漏传正文时原文必须保持不变")
	}
	dir := kbCall(t, api, "folders/create", kbPayload{"bookId": b.ID, "title": "目录"})
	revision := kbTree(t, api, b.ID, "", doc.ID, dir.ID)
	duplicate := kbPayload{"bookId": b.ID, "treeRevision": revision, "ids": []string{dir.ID, dir.ID}}
	testutil.Request(t, api, kbPrefix+"nodes/reorder", kbJSON(t, duplicate), 400)
	if kbTree(t, api, b.ID, "", doc.ID, dir.ID) != revision {
		t.Fatal("排序失败后目录版本必须保持不变")
	}
}
