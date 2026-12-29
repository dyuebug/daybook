package tasks

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestFocusLegacyCommandReplay(t *testing.T) {
	db := openAlertDB(t, filepath.Join(t.TempDir(), "legacy.db"))
	now := time.Date(2028, 3, 1, 10, 0, 0, 0, time.UTC)
	s := focusRead(t, db, now, "")
	// 固定升级前的编码顺序和字段，避免新增可选关联使历史请求号变成冲突。
	old := fmt.Sprintf(`focus:{"instance":%q,"requestId":"legacy","version":0,"action":"start","id":0,"mode":"pomodoro","taskId":0,"minutes":0,"note":"","settings":null}`, s.Instance)
	digest := sha256.Sum256([]byte(old))
	_, err := db.Exec(`INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES('legacy',?,0,1)`, digest[:])
	alertCheck(t, err)
	got, err := focusCall(db, now, "", &focusCommand{Action: "start", Instance: s.Instance, RequestID: "legacy", Mode: "pomodoro", Version: &s.Version})
	alertCheck(t, err)
	if got.(focusResult).Active != nil {
		t.Fatal("重放旧请求不应再次启动")
	}
}

func TestFocusLinkedBreak(t *testing.T) {
	db := openAlertDB(t, filepath.Join(t.TempDir(), "linked.db"))
	now := time.Date(2028, 3, 1, 10, 0, 0, 0, time.UTC)
	_, err := db.Exec(`INSERT INTO calendar_events(uid,calendar_id,title,busy,all_day,start_date,end_date,created_at,updated_at)
		VALUES('linked',1,'阅读',1,1,'2028-03-01','2028-03-02',1,1)`)
	alertCheck(t, err)
	s := focusRead(t, db, now, "")
	s = focusWrite(t, db, now, s, focusCommand{Action: "start", Mode: "pomodoro", Minutes: 1,
		Event: &focusEvent{ID: "1", OccurrenceID: "single", Version: 1}})
	if s.Active == nil || s.Active.EventID != "1" {
		t.Fatal(s)
	}
	s = focusRead(t, db, now.Add(time.Minute), "")
	if s.Active == nil || s.Active.Mode != "short" || s.Active.EventID != "" || s.Active.OccurrenceID != "" ||
		len(s.Records) != 1 || s.Records[0].EventID != "1" || s.Records[0].Elapsed != 60 {
		t.Fatal(s)
	}
}
