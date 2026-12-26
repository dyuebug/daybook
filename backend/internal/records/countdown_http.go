package records

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"daybook/backend/internal/webapi"
)

func serveCountdowns(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	var result any
	var err error
	category := strings.HasPrefix(r.URL.Path, "/api/countdowns/categories/")
	switch r.Method + " " + r.URL.Path {
	case "GET /api/countdowns":
		result, err = countdowns(db)
	case "POST /api/countdowns/work-calendar":
		var calendar workCalendar
		if err = webapi.Decode(w, r, &calendar); err == nil {
			err = saveWorkCalendar(db, &calendar)
			result = calendar
		}
	case "POST /api/countdowns/milestones":
		var req struct{ Enabled *bool }
		if err = webapi.Decode(w, r, &req); err == nil {
			err = setMilestoneSwitch(db, req.Enabled)
			result = map[string]any{"milestonesEnabled": req.Enabled}
		}
	case "POST /api/countdowns/milestones/save":
		var req struct {
			ID         int64
			Milestones *MilestoneOptions
		}
		if err = webapi.Decode(w, r, &req); err == nil {
			err = saveMilestones(db, req.ID, req.Milestones)
			result = map[string]any{"id": req.ID, "milestones": req.Milestones}
		}
	case "GET /api/countdowns/image":
		if err = serveCountdownImage(db, w, r); err == nil {
			return
		}
	case "POST /api/countdowns/save":
		var event countdown
		var pic *countdownImage
		if pic, err = decodeCountdown(w, r, &event); err == nil {
			err = saveCountdown(db, &event, pic)
			result = event
		}
	case "POST /api/countdowns/categories/save":
		var c countdownCategory
		if err = webapi.Decode(w, r, &c); err == nil {
			err = saveCountdownCategory(db, &c)
			result = c
		}
	case "POST /api/countdowns/delete", "POST /api/countdowns/categories/delete":
		var req struct{ ID int64 }
		if err = webapi.Decode(w, r, &req); err == nil {
			err = deleteCountdown(db, req.ID, category)
		}
	case "POST /api/countdowns/reorder", "POST /api/countdowns/categories/reorder":
		var req struct{ IDs []int64 }
		if err = webapi.Decode(w, r, &req); err == nil {
			err = reorderCountdowns(db, req.IDs, category)
		}
	default:
		webapi.Fail(w, 404, "接口不存在")
		return
	}
	var dbErr interface{ Code() int }
	switch {
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, errCountdownMissing):
		webapi.Fail(w, 404, errCountdownMissing.Error())
	case errors.Is(err, errCountdownOrder), errors.Is(err, errCategoryName):
		webapi.Fail(w, 409, err.Error())
	case errors.Is(err, errImageSize):
		webapi.Fail(w, 413, err.Error())
	// database/sql 的列转换和已关闭连接池错误没有公开的哨兵值。
	case errors.As(err, &dbErr), errors.Is(err, sql.ErrConnDone), errors.Is(err, sql.ErrTxDone),
		err != nil && strings.HasPrefix(err.Error(), "sql: "):
		webapi.Fail(w, 500, "数据库操作失败，请稍后重试")
	default:
		webapi.Result(w, result, err)
	}
}
