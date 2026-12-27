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
	var offset int
	var notices bool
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
				offset, err = strconv.Atoi(vals[0])
				if err != nil || offset < 0 || offset > 10000000 {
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
	default:
		return nil, ErrNotFound
	}
	if req.Date != "" && !ValidDate(req.Date) {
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
		list, err := readHabits(tx, 0)
		if err != nil {
			return nil, err
		}
		result := habitResult{Instance: instance, Today: habitISO(now), Date: req.Date, ID: req.ID, Items: list, History: []habitDay{}, Month: []habitDay{}}
		for _, h := range list {
			h.Day = h.day(req.Date)
			h.Stats = h.stats(req.Date, result.Today)
			if h.ID == req.ID {
				result.Month = h.month(req.Date)
				result.History, result.More = h.history(offset)
			}
		}
		if req.ID != 0 && r.Method != http.MethodPost && len(result.Month) == 0 {
			return nil, ErrNotFound
		}
		return result, nil
	})
}
