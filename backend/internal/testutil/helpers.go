// Package testutil 为各模块提供隔离的临时数据库与同源请求。
package testutil

import (
	"database/sql"
	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func Open(t testing.TB) *sql.DB {
	t.Helper()
	db, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func Save(t testing.TB, db *sql.DB, r records.Record) records.Record {
	t.Helper()
	if err := records.Save(db, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func Request(t testing.TB, handler http.Handler, path, body string, want int, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:8765"
	req.Header.Set("X-Daybook", "1")
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s %s: status %d, want %d", method, strings.Split(path, "/")[1], w.Code, want)
	}
	return w
}
