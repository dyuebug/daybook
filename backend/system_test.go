package backend

import (
	"context"
	"daybook/internal/site"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
	"daybook/internal/buildinfo"
)

func TestSystemDiagnostics(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	remote := newApp(a.db, false).routes()
	auth := "Bearer " + storage.Pref(a.db, "pair")
	a.jobs.Finance.Start(time.Now())
	a.jobs.Finance.Finish(time.Now(), errors.New("private-merchant"))
	for _, path := range []string{"/api/system/status", "/api/system/version", "/api/system/jobs", "/api/system/storage"} {
		for _, tc := range []struct {
			shared     bool
			status     int
			key, value string
		}{
			{false, 403, "Origin", "https://other.invalid"},
			{false, 403, "Host", "other.invalid:8765"},
			{false, 403, "X-Daybook", ""},
			{true, 401, "Authorization", ""},
			{true, 403, "Authorization", auth},
		} {
			handler := h
			if tc.shared {
				handler = remote
			}
			w := testutil.Request(t, handler, path, "", tc.status, tc.key, tc.value)
			if !strings.Contains(w.Body.String(), `"code":"FORBIDDEN"`) {
				t.Fatal(path, w.Body.String())
			}
		}
		testutil.Request(t, h, path, "{}", 405)
		w := testutil.Request(t, h, path, "", 200)
		if w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private-merchant") {
			t.Fatal(path)
		}
		switch path {
		case "/api/system/version":
			var info buildinfo.Info
			if json.Unmarshal(w.Body.Bytes(), &info) != nil || info.Version != buildinfo.Current().Version || info.BuildID == "" {
				t.Fatal(info)
			}
		case "/api/system/jobs":
			var v struct {
				Jobs []struct{ Name, State, ErrorCode string }
			}
			if json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Jobs) != 7 || v.Jobs[2].ErrorCode != "INTERNAL" || v.Jobs[6].Name != "automation" {
				t.Fatal(v)
			}
		case "/api/system/status":
			if !strings.Contains(w.Body.String(), `"failedJobs":1`) {
				t.Fatal(w.Body.String())
			}
		}
	}
	testutil.Request(t, h, "/api/system/other", "", 404)
	w := testutil.Request(t, h, "/api/info", "", 403, "X-Daybook", "")
	if strings.Contains(w.Body.String(), "code") {
		t.Fatal("旧协议意外改变")
	}
}

func TestSystemMethodsAndBusyPool(t *testing.T) {
	a := testApp(t)
	direct := a.routes()
	conn, err := a.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, h := range []http.Handler{direct, site.Handler(fstest.MapFS{}, direct, true)} {
		for _, method := range []string{"PUT", "DELETE", "PATCH", "OPTIONS", "GET"} {
			r := httptest.NewRequest(method, "http://127.0.0.1:8765/api/system/status", nil)
			r.Header.Set("X-Daybook", "1")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if method == "GET" {
				if w.Code != 200 || !strings.Contains(w.Body.String(), `"inUse":1`) {
					t.Error("主池占用时诊断不可用")
				}
				continue
			}
			if w.Code != 405 || w.Header().Get("Allow") != "GET" || !strings.Contains(w.Body.String(), `"code":"INVALID"`) || w.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%s %d %s", method, w.Code, w.Body.String())
			}
		}
	}
}

func TestSettingsStorageSummary(t *testing.T) {
	a := testApp(t)
	h := a.routes()
	get := func() storageSummary {
		t.Helper()
		w := testutil.Request(t, h, "/api/system/storage", "", 200)
		var v storageSummary
		if json.Unmarshal(w.Body.Bytes(), &v) != nil || strings.Contains(w.Body.String(), "private") {
			t.Fatal("容量信息格式或脱敏错误")
		}
		return v
	}
	before := get()
	if before.DatabaseBytes == 0 || before.SQLite == "" || before.TaskVersion < 1 ||
		before.CalendarVersion < 1 || before.KnowledgeVersion < 1 || before.FinanceVersion < 1 ||
		before.AttachmentCount != 0 || before.ReceiptCount != 0 {
		t.Fatalf("意外的空库统计 %+v", before)
	}
	if _, err := a.db.Exec(`INSERT INTO kb_attachments
		(id,name,ext,mime,size,sha256,width,height,created_at,updated_at)
		VALUES('private-id','private-name','txt','text/plain',1234,'private-checksum',0,0,1,1)`); err != nil {
		t.Fatal(err)
	}
	if after := get(); after.AttachmentBytes != 1234 || after.AttachmentCount != 1 {
		t.Fatal("附件登记大小不符")
	}
	if _, err := a.db.Exec(`INSERT INTO finance_transactions
		(kind,day,clock,amount,fee,interest,account,stats,budget,info,source,request)
		VALUES('expense','2024-01-01','10:00',100,0,0,1,1,1,'{}','private','test');
		INSERT INTO finance_attachments(tx,image) VALUES(last_insert_rowid(),'private-image')`); err != nil {
		t.Fatal(err)
	}
	if after := get(); after.ReceiptCount != 1 || after.ReceiptBytes != 13 {
		t.Fatal("凭证登记大小不符")
	}
	// 旧账尚未迁移时只能展示已有模块，不能显示虚假的财务版本。
	if _, err := a.db.Exec("ALTER TABLE finance_migrations RENAME TO private_legacy"); err != nil {
		t.Fatal(err)
	}
	if after := get(); after.FinanceVersion != 0 || after.AttachmentBytes != 1234 {
		t.Fatal("待迁移账本导致其它模块显示异常")
	}
}

func TestSettingsStorageBusy(t *testing.T) {
	a := testApp(t)
	a.sharing = shareStatus{Enabled: true, Port: 43109, Web: true}
	h := a.routes()
	conn, err := a.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	r := httptest.NewRequest("GET", "http://127.0.0.1:8765/api/system/storage", nil).WithContext(ctx)
	r.Header.Set("X-Daybook", "1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 504 || !strings.Contains(w.Body.String(), `"code":"TIMEOUT"`) {
		t.Fatalf("未报告连接等待超时，状态 %d", w.Code)
	}
	var v struct{ Sharing shareStatus }
	w = testutil.Request(t, h, "/api/system/status", "", 200)
	if json.Unmarshal(w.Body.Bytes(), &v) != nil || v.Sharing != a.sharing {
		t.Fatal("主连接繁忙时共享状态不可读")
	}
}
