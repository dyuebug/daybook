package ical

import (
	"net/http/httptest"
	"strings"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/tasks"
	"daybook/backend/internal/testutil"
)

type switchingFeedWriter struct {
	*httptest.ResponseRecorder
	onWrite func()
}

func (w *switchingFeedWriter) Write(p []byte) (int, error) {
	if w.onWrite != nil {
		w.onWrite()
		w.onWrite = nil
	}
	return w.ResponseRecorder.Write(p)
}

func TestFeedKeepsTaskTimezoneAcrossBatches(t *testing.T) {
	db := testutil.Open(t)
	if err := tasks.SetTimezone(db, "UTC"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<130)
	 INSERT INTO records(kind,title,date,time,body,tag,amount,distance,kcal,done,remind,updated)
	 SELECT 'task','跨页','2026-03-01','12:00','','',0,0,0,0,0,1 FROM seq`); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/calendar", nil)
	r.SetPathValue("token", storage.Pref(db, "feed"))
	w := &switchingFeedWriter{httptest.NewRecorder(), func() {
		if err := tasks.SetTimezone(db, "Asia/Shanghai"); err != nil {
			t.Fatal(err)
		}
	}}
	ServeFeed(db, w, r)
	if n := strings.Count(w.Body.String(), "DTSTART:20260301T120000Z"); n != 130 {
		t.Fatalf("按初始时区输出 %d/130 条", n)
	}
	next := httptest.NewRecorder()
	ServeFeed(db, next, r)
	if n := strings.Count(next.Body.String(), "DTSTART:20260301T040000Z"); n != 130 {
		t.Fatalf("按新时区输出 %d/130 条", n)
	}
}
