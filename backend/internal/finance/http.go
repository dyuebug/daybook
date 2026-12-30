package finance

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func idQuery(q url.Values) (int64, error) { return strconv.ParseInt(q.Get("id"), 10, 64) }
func send(w http.ResponseWriter, v any, e error) {
	if e != nil {
		message := e.Error()
		if strings.Contains(message, "constraint failed") {
			message = "名称或记录重复，或存在关联数据，请检查后重试"
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(400)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}
func decode(r *http.Request, v any) error {
	maxBytes := int64(128 << 10)
	if strings.HasSuffix(r.URL.Path, "import/preview") || strings.HasSuffix(r.URL.Path, "import/commit") {
		maxBytes = 12 << 20
	}
	if r.URL.Path == "/api/finance/save" {
		maxBytes = 4 << 20
	}
	if strings.HasSuffix(r.URL.Path, "restore-backup") {
		maxBytes = 86 << 20
	}
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBytes))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(&struct{}{}) != io.EOF {
		return invalid
	}
	return nil
}

type batchItem struct{ ID, Version int64 }

// 删除先处理退款和归还，恢复先处理原交易，整个选择集共用一个事务。
func changeBatch(tx *sql.Tx, items []batchItem, deleted bool) error {
	var first, last []batchItem
	for _, item := range items {
		var linked bool
		if err := tx.QueryRow("SELECT original IS NOT NULL OR loan IS NOT NULL FROM finance_transactions WHERE id=?", item.ID).Scan(&linked); err != nil {
			return stale
		}
		if linked == deleted {
			first = append(first, item)
		} else {
			last = append(last, item)
		}
	}
	for _, item := range append(first, last...) {
		if err := change(tx, item.ID, item.Version, deleted); err != nil {
			return err
		}
	}
	return nil
}

func ServeHTTP(db *sql.DB, local bool, w http.ResponseWriter, r *http.Request) {
	if !Ready(db) && r.URL.Path != "/api/finance/migrate" {
		send(w, nil, ErrMigration)
		return
	}
	q := r.URL.Query()
	var result any
	var e error
	switch r.Method + " " + r.URL.Path {
	case "GET /api/finance/choices":
		serveChoices(db, w, r)
		return
	case "GET /api/finance/subscriptions":
		w.Header().Set("Cache-Control", "no-store")
		result, e = Subscriptions(db)
	case "POST /api/finance/subscriptions/save":
		var v Schedule
		if e = decode(r, &v); e == nil {
			result, e = saveSubscription(db, v)
		}
	case "POST /api/finance/subscriptions/resolve":
		var v subscriptionResolution
		if e = decode(r, &v); e == nil {
			e = resolveSubscription(db, v)
			result = map[string]bool{"ok": true}
		}
	case "GET /api/finance/savings":
		w.Header().Set("Cache-Control", "no-store")
		result, e = Savings(db)
	case "GET /api/finance/savings/history":
		w.Header().Set("Cache-Control", "no-store")
		var id int64
		if id, e = idQuery(q); e == nil {
			result, e = savingHistory(db, id)
		}
	case "POST /api/finance/savings/save":
		var p goalInput
		if e = decode(r, &p); e == nil {
			result, e = saveGoal(db, p)
		}
	case "POST /api/finance/savings/move":
		var p savingMove
		if e = decode(r, &p); e == nil {
			result, e = moveSaving(db, p)
		}
	case "GET /api/finance/state":
		result, e = GetState(db)
	case "GET /api/finance/transactions":
		e = write(db, func(tx *sql.Tx) error { var err error; result, err = list(tx, q, false); return err })
	case "GET /api/finance/transaction":
		var id int64
		id, e = idQuery(q)
		if e == nil {
			result, e = Get(db, id)
		}
	case "GET /api/finance/report":
		result, e = Report(db, q.Get("from"), q.Get("to"))
	case "POST /api/finance/save":
		var t Transaction
		if e = decode(r, &t); e == nil {
			result, e = Save(db, t, "web")
		}
	case "POST /api/finance/delete", "POST /api/finance/restore":
		var p struct{ ID, Version int64 }
		if e = decode(r, &p); e == nil {
			e = Change(db, p.ID, p.Version, r.URL.Path == "/api/finance/delete")
			result = map[string]bool{"ok": true}
		}
	case "POST /api/finance/batch":
		var p struct {
			Action     string
			Items      []batchItem
			CategoryID int64
		}
		if e = decode(r, &p); e == nil {
			e = writeFunds(db, func(tx *sql.Tx) error {
				if len(p.Items) == 0 {
					return invalid
				}
				if p.Action == "delete" || p.Action == "restore" {
					return changeBatch(tx, p.Items, p.Action == "delete")
				}
				if p.Action != "category" {
					return invalid
				}
				for _, item := range p.Items {
					v, x := get(tx, item.ID, false)
					if x != nil || v.Version != item.Version || v.Deleted || !oneOf(v.Type, "expense income") {
						return stale
					}
					v.CategoryID = p.CategoryID
					if _, x = post(tx, v, "web", 0); x != nil {
						return x
					}
				}
				return nil
			})
			result = map[string]bool{"ok": true}
		}
	case "POST /api/finance/account/save":
		var a Account
		if e = decode(r, &a); e == nil {
			e = writeFunds(db, func(tx *sql.Tx) error { return saveAccount(tx, a) })
			result = map[string]bool{"ok": true}
		}
	case "POST /api/finance/account/adjust":
		var p adjustment
		if e = decode(r, &p); e == nil {
			result, e = adjust(db, p)
		}
	case "POST /api/finance/category/save":
		var c Category
		if e = decode(r, &c); e == nil {
			var id int64
			e = write(db, func(tx *sql.Tx) error { var x error; id, x = saveCategory(tx, c); return x })
			result = map[string]int64{"id": id}
		}
	case "POST /api/finance/category/merge":
		var p struct{ ID, TargetID int64 }
		if e = decode(r, &p); e == nil {
			e = write(db, func(tx *sql.Tx) error { return merge(tx, p.ID, p.TargetID) })
			result = map[string]bool{"ok": true}
		}
	case "POST /api/finance/rule/save":
		var v Rule
		if e = decode(r, &v); e == nil {
			e = write(db, func(tx *sql.Tx) error { return saveRule(tx, v) })
			result = map[string]bool{"ok": true}
		}
	case "POST /api/finance/rule/delete", "POST /api/finance/budget/delete", "POST /api/finance/template/delete", "POST /api/finance/schedule/delete":
		var p struct{ ID int64 }
		if e = decode(r, &p); e == nil {
			table := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/finance/"), "/")[0] + "s"

			e = write(db, func(tx *sql.Tx) error { return updated(tx.Exec("DELETE FROM finance_"+table+" WHERE id=?", p.ID)) })
			result = map[string]bool{"ok": true}
		}
	case "POST /api/finance/budget/save":
		var v Budget
		if e = decode(r, &v); e == nil {
			e = write(db, func(tx *sql.Tx) error { return saveBudget(tx, v) })
			result = map[string]bool{"ok": true}
		}
	case "POST /api/finance/template/save":
		var v Template
		if e = decode(r, &v); e == nil {
			e = write(db, func(tx *sql.Tx) error { return saveTemplate(tx, v) })
			result = map[string]bool{"ok": true}
		}
	case "POST /api/finance/schedule/save":
		var v Schedule
		if e = decode(r, &v); e == nil {
			e = write(db, func(tx *sql.Tx) error { return saveSchedule(tx, v) })
			result = map[string]bool{"ok": true}
		}
	case "POST /api/finance/settings":
		if !local {
			e = errors.New("请在电脑端修改财务设置")
		} else {
			var v Settings
			if e = decode(r, &v); e == nil {
				e = write(db, func(tx *sql.Tx) error { return saveSettings(tx, v) })
				result = map[string]bool{"ok": true}
			}
		}
	case "POST /api/finance/migrate":
		if !local {
			e = errors.New("请在电脑端确认历史账单迁移")
		} else {
			var p struct{ Confirm bool }
			if e = decode(r, &p); e == nil {
				if !p.Confirm {
					e = errors.New("请确认已备份并继续")
				} else {
					e = Migrate(db)
					result = map[string]bool{"ok": true}
				}
			}
		}
	case "POST /api/finance/import/preview", "POST /api/finance/import/commit":
		if !local {
			e = errors.New("导入仅支持本机操作")
		} else {
			result, e = importHTTP(db, r)
		}
	case "POST /api/finance/import/undo":
		if !local {
			e = errors.New("撤销导入仅支持本机操作")
		} else {
			var p struct{ ID int64 }
			if e = decode(r, &p); e == nil {
				e = undoBatch(db, p.ID)
				result = map[string]bool{"ok": true}
			}
		}
	case "GET /api/finance/export":
		if !local {
			e = errors.New("导出仅支持本机操作")
			break
		}
		e = exportFile(db, q, w)
		if e == nil {
			return
		}
	case "GET /api/finance/backup":
		if !local {
			e = errors.New("备份仅支持本机操作")
			break
		}
		e = backup(db, w)
		if e == nil {
			return
		}
	case "POST /api/finance/restore-backup":
		if !local {
			e = errors.New("恢复备份仅支持本机")
		} else {
			var p struct {
				Data    string
				Confirm bool
			}
			if e = decode(r, &p); e == nil {
				if !p.Confirm {
					e = errors.New("恢复将覆盖当前个人账本，请确认")
				} else {
					e = restore(db, p.Data)
					result = map[string]bool{"ok": true}
				}
			}
		}
	default:
		e = errors.New("财务接口不存在")
	}
	send(w, result, e)
}
