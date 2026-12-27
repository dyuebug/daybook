package tasks

import (
	"database/sql"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"daybook/backend/internal/webapi"
)

type habitResult struct {
	Home         *habitHome         `json:"home,omitempty"`
	WeekStart    int                `json:"weekStart"`
	Timezone     string             `json:"timezone"`
	Categories   []string           `json:"categories"`
	Events       []habitEvent       `json:"events"`
	Link         *habitLink         `json:"link,omitempty"`
	Links        []habitLink        `json:"links,omitempty"`
	GoalVersions []habitGoalVersion `json:"goalVersions,omitempty"`
	Instance     string             `json:"instance"`
	Today        string             `json:"today"`
	Date         string             `json:"date"`
	ID           int64              `json:"id"`
	Items        []*habit           `json:"items"`
	Month        []habitDay         `json:"month"`
	History      []habitDay         `json:"history"`
	More         bool               `json:"more"`
}

func habitHTTP(db *sql.DB, w http.ResponseWriter, r *http.Request, now time.Time) (any, error) {
	var req habitRequest
	var err error
	var notices, compact, categoryFilter bool
	var category, view string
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
			case "category":
				category, categoryFilter = vals[0], true
			case "view":
				view = vals[0]
				req.Home = view == "home"
				if !req.Home && view != "day" && view != "trash" {
					return nil, ErrInvalid
				}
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
	if view == "day" && req.ID <= 0 || view == "trash" && (req.ID != 0 || notices) || req.Date != "" && !ValidDate(req.Date) || req.Offset < 0 || req.Offset > 10000000 || req.DetailID != nil && *req.DetailID < 0 {
		return nil, ErrInvalid
	}
	if req.Home && notices {
		return nil, ErrInvalid
	}
	response, err := transaction(db, func(tx *sql.Tx) (any, error) {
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
		if view == "trash" {
			return habitTrash(tx, instance)
		}
		if notices {
			items, err := HabitNotices(tx)
			return map[string]any{"instance": instance, "notices": items}, err
		}
		if req.Date == "" {
			req.Date = habitISO(now)
		}
		opt := habitRead{today: habitISO(now), detailID: req.ID}
		if compact && view != "day" && !req.Home {
			opt.compactDate = req.Date
		}
		if req.DetailID != nil {
			opt.detailID = *req.DetailID
		}
		var selectedID int64
		if view == "day" {
			selectedID = req.ID
		}
		list, err := readHabitData(tx, selectedID, opt)
		if err != nil {
			return nil, err
		}
		result := habitResult{WeekStart: 1, Timezone: now.Location().String(), Events: []habitEvent{}, Categories: []string{}, Instance: instance, Today: habitISO(now), Date: req.Date, ID: req.ID, Items: []*habit{}, History: []habitDay{}, Month: []habitDay{}}
		categories := map[string]bool{}
		for _, h := range list {
			if h.Deleted {
				continue
			}
			if !categories[h.Category] {
				result.Categories = append(result.Categories, h.Category)
				categories[h.Category] = true
			}
			if categoryFilter && category != h.Category {
				continue
			}
			result.Items = append(result.Items, h)
			h.Day = h.day(req.Date)
			if req.Home && h.ID != opt.detailID {
				// 只在打开详情时下发习惯说明和提醒，卡片不带整段历史备注。
				h.Description, h.Reminders = "", []habitReminder{}
			} else if !compact || h.ID == opt.detailID {
				stats := h.stats(req.Date, result.Today)
				h.Stats = &stats
			}
			if h.ID == opt.detailID {
				if err = result.addDayDetails(tx, h); err != nil {
					return nil, err
				}
				result.Month = h.month(req.Date)
				result.History, result.More = h.history(req.Offset)
			}
		}
		slices.Sort(result.Categories)
		if req.ID != 0 && r.Method != http.MethodPost && len(result.Month) == 0 {
			return nil, ErrNotFound
		}
		if req.Home {
			result.Home, err = readHabitHome(tx, result.Date, now)
			if err != nil {
				return nil, err
			}
		}
		return result, nil
	})
	// 从同一个事务快照计算热力图和连续统计，避免长期占用单连接。
	if result, ok := response.(habitResult); ok && result.Home != nil {
		result.Home.populate(result)
	}
	return response, err
}

type habitGoalVersion struct {
	Effective string    `json:"effective"`
	Goal      habitGoal `json:"goal"`
}

func (r *habitResult) addDayDetails(tx *sql.Tx, h *habit) error {
	var err error
	r.Events, err = readDayEvents(tx, h.ID, r.Date)
	if err != nil {
		return err
	}
	for _, g := range h.goals {
		r.GoalVersions = append(r.GoalVersions, habitGoalVersion{g.since, g.habitGoal})
	}
	rows, err := tx.Query("SELECT metric,mode,valid_from,coalesce(valid_until,'') FROM habit_health_links WHERE record_id=? ORDER BY valid_from", h.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var l habitLink
		if err = rows.Scan(&l.Metric, &l.Mode, &l.From, &l.Until); err != nil {
			return err
		}
		r.Links = append(r.Links, l)
		if l.From <= r.Date && (l.Until == "" || r.Date < l.Until) {
			r.Link = &l
		}
	}
	return rows.Err()
}

func habitTrash(tx *sql.Tx, instance string) (any, error) {
	rows, err := tx.Query("SELECT h.record_id,r.title,h.version,h.deleted_at FROM habit_meta h JOIN records r ON r.id=h.record_id WHERE h.deleted_at IS NOT NULL ORDER BY h.deleted_at DESC,h.record_id DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, version, deleted int64
		var name string
		if err = rows.Scan(&id, &name, &version, &deleted); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"id": id, "name": name, "version": version, "deletedAt": deleted})
	}
	return map[string]any{"instance": instance, "items": items}, rows.Err()
}
