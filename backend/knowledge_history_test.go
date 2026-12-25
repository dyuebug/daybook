package backend

import (
	"encoding/json"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestKnowledgeHistoryHTTP(t *testing.T) {
	a := testApp(t)
	api := a.routes()
	b := kbCall(t, api, "books/save", kbPayload{"name": "记录"})
	first := kbCall(t, api, "documents/create", kbPayload{"bookId": b.ID, "title": "原题", "body": "旧正文\r\n"})
	current := kbCall(t, api, "document?id="+first.ID, nil)
	if first.InstanceID == "" || first.UserID == "" || first.InstanceID != current.InstanceID || first.UserID != current.UserID {
		t.Fatal("文档响应必须携带稳定的草稿归属标识")
	}
	history := kbPrefix + "history?id=" + first.ID
	version := kbPrefix + "version?id=" + first.ID + "&revision="
	restore := kbPrefix + "documents/restore-version"
	testutil.Request(t, newApp(a.db, false).routes(), history, "", 401)
	testutil.Request(t, api, version+"0", "", 400)
	testutil.Request(t, api, version+"bad", "", 400)
	testutil.Request(t, api, version+"2", "", 404)
	input := kbPayload{"id": first.ID, "revision": first.Revision, "title": "新题", "body": "在线编辑", "auto": true,
		"instanceId": first.InstanceID, "userId": first.UserID}
	second := kbCall(t, api, "documents/save", input)
	if second.InstanceID != first.InstanceID || second.UserID != first.UserID || second.Revision != 2 {
		t.Fatalf("自动保存响应错误: %+v", second)
	}
	want := second.ref()
	want["instanceId"], want["userId"], want["version"] = first.InstanceID, first.UserID, 1
	third := kbCall(t, api, "documents/restore-version", want)
	if third.Title != first.Title || third.Body != first.Body || third.Revision != 3 || third.InstanceID != first.InstanceID || third.UserID != first.UserID {
		t.Fatalf("恢复结果错误: %+v", third)
	}
	stale := testutil.Request(t, api, restore, kbJSON(t, want), 409)
	if !strings.Contains(stale.Body.String(), "REVISION_CONFLICT") {
		t.Fatalf("旧版本恢复请求未报告冲突: %s", stale.Body)
	}
	rename := third.ref()
	rename["title"] = "目录新标题"
	fourth := kbCall(t, api, "nodes/rename", rename)
	testutil.Request(t, api, kbPrefix+"documents/save", kbJSON(t, input), 409)
	var versions []struct {
		Revision, CreatedAt int64
		Reason, Title       string
	}
	w := testutil.Request(t, api, history, "", 200)
	if strings.Contains(w.Body.String(), `"body":`) || json.Unmarshal(w.Body.Bytes(), &versions) != nil || len(versions) != 4 {
		t.Fatalf("历史列表数量或字段不正确: %s", w.Body)
	}
	for i, reason := range []string{"rename", "restore", "before_restore", "initial"} {
		v := versions[i]
		if v.Reason != reason || v.Revision != int64(4-i) || v.CreatedAt <= 0 || v.Title == "" {
			t.Fatalf("历史顺序或内容不正确: %+v", versions)
		}
	}
	var record kbResult
	w = testutil.Request(t, api, version+"2", "", 200)
	if json.Unmarshal(w.Body.Bytes(), &record) != nil || record.Title != second.Title || record.Body != second.Body || record.Revision != 2 {
		t.Fatalf("恢复前的自动保存数据缺失: %s", w.Body)
	}
	deleted := kbCall(t, api, "nodes/delete", fourth.ref())
	testutil.Request(t, api, history, "", 404)
	testutil.Request(t, api, version+"2", "", 404)
	testutil.Request(t, api, restore, kbJSON(t, want), 404)
	kbCall(t, api, "nodes/restore", deleted.ref())
	testutil.Request(t, api, version+"2", "", 200)
	kbCall(t, api, "books/delete", b.ref())
	testutil.Request(t, api, history, "", 404)
	testutil.Request(t, api, version+"2", "", 404)
}

func TestKnowledgeScopeConflict(t *testing.T) {
	api := testApp(t).routes()
	b := kbCall(t, api, "books/save", kbPayload{"name": "文档"})
	d := kbCall(t, api, "documents/create", kbPayload{"bookId": b.ID, "title": "原题", "body": "原文"})
	for path, p := range map[string]kbPayload{
		"create":          {"bookId": b.ID, "title": "副本", "body": "副本"},
		"save":            {"id": d.ID, "revision": d.Revision, "title": d.Title, "body": "替换"},
		"restore-version": {"id": d.ID, "revision": d.Revision, "version": 1},
	} {
		for _, key := range []string{"instanceId", "userId"} {
			p["instanceId"], p["userId"] = d.InstanceID, d.UserID
			p[key] = "other"
			w := testutil.Request(t, api, kbPrefix+"documents/"+path, kbJSON(t, p), 409)
			if !strings.Contains(w.Body.String(), "SCOPE_CONFLICT") {
				t.Fatalf("身份变化未报告冲突: %s", w.Body)
			}
		}
	}
	kbTree(t, api, b.ID, "", d.ID)
	if got := kbCall(t, api, "document?id="+d.ID, nil); got.Body != d.Body || got.Revision != d.Revision {
		t.Fatal("身份冲突修改了文档")
	}
}
