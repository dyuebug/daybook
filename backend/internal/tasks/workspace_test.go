package tasks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestWorkspaceSnapshots(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.db")
	db := openAlertDB(t, path)
	other := openAlertDB(t, path)
	get := func(query string, status int) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		ServeHTTP(db, w, httptest.NewRequest("GET", "/api/tasks?"+query, nil))
		if w.Code != status {
			t.Fatalf("GET %s: %d %s", query, w.Code, w.Body.String())
		}
		var data map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	const first = "limit=1&scope=active&sync="
	snapshot := func() string { return get(first+"new", 200)["snapshot"].(string) }
	before := snapshot()
	if same := get(first+before, 200); same["unchanged"] != true || same["items"] != nil {
		t.Fatal(same)
	}
	for _, q := range []string{"scope=active&limit=201", "scope=active&sort=title", "scope=active&q=x", "scope=any", "limit=1"} {
		get(q+"&sync="+before, 400)
	}
	for _, title := range []string{"甲", "乙"} {
		if _, err := Create(db, Task{Title: title}); err != nil {
			t.Fatal(err)
		}
	}
	page := get(first+before, 200)
	if page["more"] != true || page["snapshot"] == before {
		t.Fatal(page)
	}
	next := "limit=1&offset=1&compact=1&scope=active"
	if compact := get(next, 200); len(compact) != 3 || compact["snapshot"] != nil {
		t.Fatal(compact)
	}
	if get(next+"&sync=new", 200)["snapshot"] != page["snapshot"] {
		t.Fatal("read changed snapshot")
	}
	if _, err := other.Exec("UPDATE task_meta SET deleted_at=unixepoch() WHERE record_id=1"); err != nil {
		t.Fatal(err)
	}
	changed := get(next+"&sync=new", 200)
	if changed["snapshot"] == page["snapshot"] || len(changed["items"].([]any)) != 0 {
		t.Fatal(changed)
	}
	reload := get(first+page["snapshot"].(string), 200)
	if reload["items"].([]any)[0].(map[string]any)["title"] != "乙" {
		t.Fatal(reload)
	}
	db.SetMaxIdleConns(0)
	if snapshot() == snapshot() {
		t.Fatal("connection replacement reused token")
	}
}

func TestWorkspaceCancelQueuedRead(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, suffix := range []string{"?scope=active&sync=new", "/calendar?from=2026-01-01&until=2026-01-03"} {
		ctx, cancel := context.WithCancel(context.Background())
		r := httptest.NewRequestWithContext(ctx, "GET", "/api/tasks"+suffix, nil)
		done := make(chan int, 1)
		go func() { w := httptest.NewRecorder(); ServeHTTP(db, w, r); done <- w.Code }()
		cancel()
		select {
		case code := <-done:
			if code != http.StatusRequestTimeout {
				t.Fatal(suffix, code)
			}
		case <-time.After(time.Second):
			t.Fatal("cancelled read still waiting", suffix)
		}
	}
}
