package tasks

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

type awardRead struct {
	Instance  string `json:"instance"`
	RequestID string `json:"requestId"`
	Action    string `json:"action"`
	ID        int64  `json:"id"`
	HabitID   int64  `json:"habitId"`
	Date      string `json:"date"`
}

type pendingHabit struct {
	HabitID   int64    `json:"habitId"`
	HabitName string   `json:"habitName"`
	Icon      string   `json:"icon"`
	Color     string   `json:"color"`
	Date      string   `json:"date"`
	Read      bool     `json:"read"`
	Day       habitDay `json:"day"`
}

type awardHeader struct {
	Instance string `json:"instance"`
	Today    string `json:"today"`
	Timezone string `json:"timezone"`
	Unread   int    `json:"unread"`
}

type awardResult struct {
	awardHeader
	Awards  []habitAward   `json:"awards"`
	Pending []pendingHabit `json:"pending"`
}

func serveHabitAwards(db *sql.DB, w http.ResponseWriter, r *http.Request) (any, error) {
	var req awardRead
	var compact bool
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			return nil, ErrInvalid
		}
		for k, v := range q {
			if len(v) != 1 || v[0] == "" {
				return nil, ErrInvalid
			}
			switch k {
			case "instance":
				req.Instance = v[0]
			case "compact":
				if v[0] != "1" {
					return nil, ErrInvalid
				}
				compact = true
			default:
				return nil, ErrInvalid
			}
		}
	case http.MethodPost:
		if r.URL.RawQuery != "" || webapi.Decode(w, r, &req) != nil || req.Instance == "" || !requestKey.MatchString(req.RequestID) ||
			(req.Action != "read" && req.Action != "readAll") {
			return nil, ErrInvalid
		}
	default:
		return nil, ErrNotFound
	}
	return transactionContext(r.Context(), db, func(tx *sql.Tx) (any, error) {
		return awardsInTx(tx, req, compact, time.Now())
	})
}

// InitHabitAwards 在开放服务前处理首次升级的历史。失败时 legacy 标记与结果一起回滚。
func InitHabitAwards(db *sql.DB) error {
	_, err := transaction(db, func(tx *sql.Tx) (any, error) {
		var marker string
		if err := tx.QueryRow("SELECT value FROM prefs WHERE key='tasks.awards.snapshot'").Scan(&marker); err != nil || marker != "legacy" {
			return nil, err
		}
		return awardsInTx(tx, awardRead{}, true, time.Now())
	})
	return err
}

// 习惯修改、健康投影、关联及生命周期变更都更新 habit_meta.version。
// 快照命中时只读本周的进度，避免每次读角标重复全量回算。版本和日期同事务确认。
func awardHabits(tx *sql.Tx, now time.Time) ([]*habit, error) {
	today := habitISO(now)
	var old, versions string
	err := tx.QueryRow(`SELECT value,(SELECT coalesce(group_concat(record_id||':'||version,','),'')
		FROM (SELECT record_id,version FROM habit_meta WHERE deleted_at IS NULL ORDER BY record_id))
		FROM prefs WHERE key='tasks.awards.snapshot'`).Scan(&old, &versions)
	if err != nil {
		return nil, err
	}
	snapshot := fmt.Sprintf("%d/%s/%x", awardRuleVersion, today, sha256.Sum256([]byte(versions)))
	first := habitISO(habitMonday(habitDate(today)))
	if old != snapshot {
		first = firstHabitGoal
	}
	list, err := readHabitData(tx, 0, habitRead{today: today, periods: []habitEntryRange{{first, today}}})
	if err != nil || old == snapshot {
		return list, err
	}
	if err = syncAwards(tx, computeAwards(list, today), old == "legacy", now.Unix()); err != nil {
		return nil, err
	}
	_, err = tx.Exec("UPDATE prefs SET value=? WHERE key='tasks.awards.snapshot'", snapshot)
	return list, err
}

func awardsInTx(tx *sql.Tx, req awardRead, compact bool, now time.Time) (any, error) {
	instance, err := instanceID(tx)
	if err != nil {
		return nil, err
	}
	if req.Instance != "" && req.Instance != instance {
		return nil, ErrConflict
	}
	loc, err := Location(tx)
	if err != nil {
		return nil, err
	}
	now = now.In(loc)
	today := habitISO(now)
	list, err := awardHabits(tx, now)
	if err != nil {
		return nil, err
	}
	result := awardResult{awardHeader: awardHeader{Instance: instance, Today: today, Timezone: loc.String()}, Pending: []pendingHabit{}}
	for _, h := range list {
		d := h.day(today)
		if !h.Archived && d.Planned && !d.Done {
			result.Pending = append(result.Pending, pendingHabit{HabitID: h.ID, HabitName: h.Name, Icon: h.Icon, Color: h.Color, Date: today, Day: d})
		}
	}
	if req.Action != "" {
		if err = req.save(tx, today, result.Pending, now.Unix()); err != nil {
			return nil, err
		}
	}
	reads, err := storage.Query(tx, "SELECT record_id FROM habit_pending_reads WHERE date=?", func(rows *sql.Rows, id *int64) error { return rows.Scan(id) }, today)
	if err != nil {
		return nil, err
	}
	seen := map[int64]bool{}
	for _, id := range reads {
		seen[id] = true
	}
	for i, p := range result.Pending {
		result.Pending[i].Read = seen[p.HabitID]
		if !seen[p.HabitID] {
			result.Unread++
		}
	}
	if compact {
		var count int
		err = tx.QueryRow("SELECT count(*) FROM habit_achievements WHERE active=1 AND read_at IS NULL").Scan(&count)
		result.Unread += count
		return result.awardHeader, err
	}
	result.Awards, err = storage.Query(tx, `SELECT a.id,coalesce(a.record_id,0),coalesce(r.title,'全部习惯'),
		coalesce(h.icon,'sparkle'),coalesce(h.color,'#b87920'),a.code,a.name,a.condition,a.earned_date,a.read_at IS NOT NULL,a.rule_version
		FROM habit_achievements a LEFT JOIN habit_meta h ON h.record_id=a.record_id LEFT JOIN records r ON r.id=a.record_id
		WHERE a.active=1 ORDER BY a.earned_date DESC,a.id DESC`, func(rows *sql.Rows, a *habitAward) error {
		return rows.Scan(&a.ID, &a.HabitID, &a.HabitName, &a.Icon, &a.Color, &a.Code, &a.Name, &a.Condition, &a.Date, &a.Read, &a.RuleVersion)
	})
	if err != nil {
		return nil, err
	}
	for _, a := range result.Awards {
		if !a.Read {
			result.Unread++
		}
	}
	return result, nil
}

func (r awardRead) save(tx *sql.Tx, today string, pending []pendingHabit, now int64) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(append([]byte("awards:"), raw...))
	var seen []byte
	err = tx.QueryRow("SELECT fingerprint FROM task_requests WHERE request_id=?", r.RequestID).Scan(&seen)
	if err == nil {
		if !bytes.Equal(seen, sum[:]) {
			return ErrConflict
		}
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	switch {
	case r.Action == "read" && r.ID > 0 && r.HabitID == 0 && r.Date == "":
		err = checkChange(tx.Exec("UPDATE habit_achievements SET read_at=coalesce(read_at,?) WHERE id=? AND active=1", now, r.ID))
	case r.Action == "read" && r.ID == 0 && r.HabitID > 0, r.Action == "readAll" && r.ID == 0 && r.HabitID == 0:
		if !ValidDate(r.Date) {
			return ErrInvalid
		}
		if r.Date != today {
			return ErrConflict
		}
		found := false
		for _, p := range pending {
			if r.HabitID != 0 && p.HabitID != r.HabitID {
				continue
			}
			found = true
			if _, e := tx.Exec("INSERT INTO habit_pending_reads(record_id,date,read_at) VALUES(?,?,?) ON CONFLICT DO NOTHING", p.HabitID, today, now); e != nil {
				return e
			}
		}
		if r.Action == "readAll" {
			_, err = tx.Exec("UPDATE habit_achievements SET read_at=? WHERE active=1 AND read_at IS NULL", now)
		} else if !found {
			return ErrConflict
		} else {
			err = nil
		}
	default:
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES(?,?,?,0)", r.RequestID, sum[:], r.ID)
	return err
}
