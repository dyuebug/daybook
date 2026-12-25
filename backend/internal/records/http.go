package records

import (
	"database/sql"
	"net/http"
	"strconv"
	"time"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/webapi"
)

// ServeHTTP 处理本机和配对设备共用的记录接口。
func ServeHTTP(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var result any
	var err error
	switch r.Method + " " + r.URL.Path {
	case "GET /api/list":
		offset, _ := strconv.Atoi(q.Get("offset"))
		result, err = list(db, Filter{q.Get("day"), q.Get("kind"), q.Get("q"), offset}, q.Get("direction"), q.Get("tag"))
	case "GET /api/metrics":
		result, err = Metrics(db, q.Get("from"), q.Get("to"))
	case "GET /api/ledger":
		result, err = Summary(db, q.Get("from"), q.Get("to"))
	case "POST /api/save":
		var rec Record
		if err = webapi.Decode(w, r, &rec); err == nil {
			if rec.Kind == "water" && rec.ID == 0 && rec.Time == "" {
				rec.Time = time.Now().Format("15:04")
			}
			err = Save(db, &rec)
			result = rec
		}
	case "POST /api/check":
		var p struct {
			ID   int64
			Date string
			Done bool
		}
		if err = webapi.Decode(w, r, &p); err == nil {
			err = Mark(db, p.ID, p.Date, p.Done)
		}
	case "POST /api/delete":
		var p struct{ ID int64 }
		if err = webapi.Decode(w, r, &p); err == nil {
			err = finance.DeleteRecord(db, p.ID)
		}

	default:
		webapi.Fail(w, 404, "接口不存在")
		return
	}
	webapi.Result(w, result, err)
}
