package tasks

import (
	"database/sql"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"daybook/backend/internal/webapi"
)

type habitResult struct {
	Instance string     `json:"instance"`
	Today    string     `json:"today"`
	Date     string     `json:"date"`
	ID       int64      `json:"id"`
	Items    []*habit   `json:"items"`
	Month    []habitDay `json:"month"`
	History  []habitDay `json:"history"`
	More     bool       `json:"more"`
}

func habitHTTP(db *sql.DB, w http.ResponseWriter, r *http.Request, now time.Time) (any, error) {
	var req habitRequest
	var err error
	var notices, compact bool
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		q, e := url.ParseQuery(r.URL.RawQuery)
		if e != nil {
			return nil, ErrInvalid
		}
		for key, vals := range q {
			if len(vals) != 1 {
				return nil, ErrInvalid
			}
			switch key {
			case "instance":
				req.Instance = vals[0]
			case "date":
				req.Date = vals[0]
			case "compact":
				if vals[0] != "1" {
					return nil, ErrInvalid
				}
				compact = true
			case "notices":
				if vals[0] != "1" {
					return nil, ErrInvalid
				}
				notices = true
			case "id":
				req.ID, err = strconv.ParseInt(vals[0], 10, 64)
				if err != nil || req.ID < 0 {
					return nil, ErrInvalid
				}
			case "offset":
				req.Offset, err = strconv.Atoi(vals[0])
				if err != nil {
					return nil, ErrInvalid
				}
			default:
				return nil, ErrInvalid
			}
		}
	case http.MethodPost:
		if err = webapi.Decode(w, r, &req); err != nil {
			return nil, habitInvalid(err.Error())
		}
		notices = req.Action == "read" || req.Action == "dismiss"
		compact = req.DetailID != nil
	default:
		return nil, ErrNotFound
	}
	if req.Date != "" && !ValidDate(req.Date) || req.Offset < 0 || req.Offset > 10000000 || req.DetailID != nil && *req.DetailID < 0 {
		return nil, ErrInvalid
	}
	return transaction(db, func(tx *sql.Tx) (any, error) {
		instance, err := instanceID(tx)
		if err != nil {
			return nil, err
		}
		if req.Instance != "" && req.Instance != instance {
			return nil, ErrConflict
		}
		if r.Method == http.MethodPost {
			req.ID, err = req.save(tx, now)
			if err != nil {
				return nil, err
			}
		}
		if notices {
			items, err := HabitNotices(tx)
			return map[string]any{"instance": instance, "notices": items}, err
		}
		if req.Date == "" {
			req.Date = habitISO(now)
		}
		opt := habitRead{today: habitISO(now), detailID: req.ID}
		if compact {
			opt.compactDate = req.Date
			if req.DetailID != nil {
				opt.detailID = *req.DetailID
			}
		}
		list, err := readHabitData(tx, 0, opt)
		if err != nil {
			return nil, err
		}
		result := habitResult{Instance: instance, Today: habitISO(now), Date: req.Date, ID: req.ID, Items: list, History: []habitDay{}, Month: []habitDay{}}
		for _, h := range list {
			h.Day = h.day(req.Date)
			if !compact || h.ID == opt.detailID {
				stats := h.stats(req.Date, result.Today)
				h.Stats = &stats
			}
			if h.ID == opt.detailID {
				result.Month = h.month(req.Date)
				result.History, result.More = h.history(req.Offset)
			}
		}
		if req.ID != 0 && r.Method != http.MethodPost && len(result.Month) == 0 {
			return nil, ErrNotFound
		}
		return result, nil
	})
}
