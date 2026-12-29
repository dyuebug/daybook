package finance

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

//go:embed migrations/001_finance.sql
var schema string

//go:embed migrations/002_savings.sql
var savingsSchema string

func encode(x any) string { data, _ := json.Marshal(x); return string(data) }
func ref(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

type reader interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func rowsOf[T any](q reader, query string, scan func(*sql.Rows, *T) error, args ...any) ([]T, error) {
	rows, e := q.Query(query, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := []T{}
	for rows.Next() {
		var x T
		if e = scan(rows, &x); e != nil {
			return nil, e
		}
		items = append(items, x)
	}
	return items, rows.Err()
}
func write(db *sql.DB, fn func(*sql.Tx) error) error {
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = fn(tx); e != nil {
		return e
	}
	return tx.Commit()
}

func Ready(q reader) bool {
	ready, err := checkReady(context.Background(), q)
	return err == nil && ready
}

func checkReady(ctx context.Context, q reader) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='finance_migrations'").Scan(&n)
	return n == 1, err
}
func Init(db *sql.DB) error {
	if Ready(db) {
		var v int
		if db.QueryRow("SELECT max(version) FROM finance_migrations").Scan(&v) != nil || (v != 1 && v != 2) {
			return errors.New("不支持该财务数据库版本")
		}
		if v == 1 {
			return write(db, func(tx *sql.Tx) error { _, err := tx.Exec(savingsSchema); return err })
		}
		return nil
	}
	var n int
	if e := db.QueryRow("SELECT EXISTS(SELECT 1 FROM records WHERE kind IN ('expense','income'))").Scan(&n); e != nil {
		return e
	}
	if n != 0 {
		return nil
	}
	return write(db, seed)
}

const categories = `餐饮 早餐 午餐 晚餐 外卖 零食 饮料 聚餐
交通 公交 地铁 打车 加油 停车 过路费
购物 服装 数码 日用品 家具 其他购物
住房 房租 物业费 水费 电费 燃气费 维修
娱乐 游戏 电影 旅游 音乐 会员订阅
医疗 药品 挂号 检查 治疗
学习 书籍 课程 培训 考试
通讯 话费 宽带 网络服务
人情 红包 礼物 随礼 孝敬父母
运动 健身 运动装备 运动场地
其他 其他支出`

func seed(tx *sql.Tx) error {
	if _, e := tx.Exec(schema + "\n" + savingsSchema); e != nil {
		return e
	}
	s := Settings{DefaultAccountID: 1, IncomeAccountID: 4, DefaultType: "expense", Precision: 2, MonthStart: 1, WeekStart: 1, IncomeColor: "#12654e", ExpenseColor: "#ba5346", BudgetAlerts: true, Timezone: "Local"}
	if _, e := tx.Exec("INSERT INTO finance_books(id,name,currency,settings) VALUES(1,'个人账本','CNY',?)", encode(s)); e != nil {
		return e
	}
	for i, name := range []string{"现金", "微信零钱", "支付宝", "银行卡", "历史未分配"} {
		a := Account{Name: name, Kind: []string{"cash", "wechat", "alipay", "bank", "history"}[i], Nature: "asset", OpeningDate: "1900-01-01", OpeningBalance: "0.00", IncludeInAssets: i != 4, SortOrder: int64(i), CreditLimit: "0.00"}
		if _, e := tx.Exec("INSERT INTO finance_accounts(name,opening,credit,info) VALUES(?,0,0,?)", name, encode(a)); e != nil {
			return e
		}
	}
	groups := strings.Split(categories, "\n")
	for i, line := range append(groups, strings.Fields("工资 奖金 兼职 副业 投资收益 利息 红包礼金 其他收入")...) {
		dir := "expense"
		if i >= len(groups) {
			dir = "income"
		}
		var parent int64
		for j, name := range strings.Fields(line) {
			c := Category{Name: name, Direction: dir, ParentID: parent, Enabled: true, SortOrder: int64(i*100 + j)}
			id, e := saveCategory(tx, c)
			if e != nil {
				return e
			}
			if j == 0 {
				parent = id
			}
		}
	}
	return nil
}

// LegacyCategory 保留未知分类，迁移时才处理旧分类别名。
func LegacyCategory(tx *sql.Tx, kind, name string, migrate bool) (int64, error) {
	if migrate {
		if mapped := map[string]string{"居住": "住房", "教育": "学习", "日用": "日用品", "投资": "投资收益"}[name]; mapped != "" {
			name = mapped
		}
	}
	if name == "" {
		name = "其他"
	}
	var id int64
	e := tx.QueryRow("SELECT id FROM finance_categories WHERE direction=? AND name=? ORDER BY parent IS NOT NULL,id LIMIT 1", kind, name).Scan(&id)
	if e == sql.ErrNoRows {
		return saveCategory(tx, Category{Name: name, Direction: kind, Enabled: true})
	}
	return id, e
}

type legacy struct {
	ID                                         int64
	Type, Title, Date, Time, Note, Tag, Amount string
}

func migrate(tx *sql.Tx) error {
	if Ready(tx) {
		return nil
	}
	if e := seed(tx); e != nil {
		return e
	}
	old, e := rowsOf(tx, `SELECT id,kind,title,date,time,body,tag,amount FROM records WHERE kind IN ('expense','income') ORDER BY id`, func(r *sql.Rows, x *legacy) error {
		// 旧版 REAL 只在数据库边界转为无科学计数的十进制，不能预先舍入无效金额。
		var amount float64
		if err := r.Scan(&x.ID, &x.Type, &x.Title, &x.Date, &x.Time, &x.Note, &x.Tag, &amount); err != nil {
			return err
		}
		x.Amount = strconv.FormatFloat(amount, 'f', -1, 64)
		return nil
	})
	if e != nil {
		return e
	}
	for _, x := range old {
		cid, e := LegacyCategory(tx, x.Type, x.Tag, true)
		if e != nil {
			return e
		}
		t := Transaction{Type: x.Type, Title: x.Title, Date: x.Date, Time: x.Time, Note: x.Note, CategoryID: cid, AccountID: 5, Amount: x.Amount, RequestID: fmt.Sprint(x.ID), IncludeInStats: true, IncludeInBudget: x.Type == "expense"}
		t, e = post(tx, t, "legacy", 0)
		if e != nil {
			return fmt.Errorf("旧账 %d 无法迁移，已回滚：%w", x.ID, e)
		}
		if _, e = tx.Exec("INSERT INTO finance_legacy_map VALUES(?,?,?)", x.ID, t.ID, x.Tag); e != nil {
			return e
		}
	}
	// 每行校验月份、方向、原分类和分值，比仅对总数更严格。
	var matched int
	e = tx.QueryRow(`SELECT count(*) FROM records r JOIN finance_legacy_map m ON m.record=r.id JOIN finance_transactions t ON t.id=m.tx WHERE r.date=t.day AND r.tag=m.tag AND r.kind=t.kind AND CAST(round(r.amount*100) AS INTEGER)=t.amount`).Scan(&matched)
	if e != nil || matched != len(old) {
		return errors.New("旧账核对不一致，已回滚")
	}
	return nil
}

// Migrate 必须由本机明确确认。先预演，备份成功后再迁移。
func Migrate(db *sql.DB) error {
	if Ready(db) {
		return nil
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	e = migrate(tx)
	rollback := tx.Rollback()
	if e != nil {
		return e
	}
	if rollback != nil {
		return rollback
	}
	var path, name string
	var seq int
	if e = db.QueryRow("PRAGMA database_list").Scan(&seq, &name, &path); e != nil || path == "" {
		return errors.New("无法确定备份位置")
	}
	if _, e = db.Exec("VACUUM INTO ?", path+".before-finance-"+time.Now().Format("20060102-150405.000")+".bak"); e != nil {
		return errors.New("无法备份数据库，未迁移")
	}
	return write(db, migrate)
}
