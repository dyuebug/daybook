// Package finance 统一个人账本的入账、查询和规划逻辑。金额跨接口用元字符串，入库和计算用分。
package finance

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

var ErrMigration = errors.New("旧账待迁移，请先在电脑端打开个人记账并确认迁移")
var invalid = errors.New("请检查金额、账户、分类、日期或关联账单")
var stale = errors.New("账单已变更，请刷新后再试")

func ParseMoney(s string) (int64, error) {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	a, b, dot := strings.Cut(s, ".")
	if a == "" || len(a) > 13 || len(b) > 2 || dot && b == "" || strings.Trim(a+b, "0123456789") != "" {
		return 0, errors.New("请填写有效金额，最多两位小数")
	}
	v, err := strconv.ParseInt(a+(b + "00")[:2], 10, 64)
	if neg {
		v = -v
	}
	return v, err
}
func Money(n int64) string {
	if n < 0 {
		return "-" + Money(-n)
	}
	return fmt.Sprintf("%d.%02d", n/100, n%100)
}
func cents(s string) int64 { v, _ := ParseMoney(s); return v }
func validDate(s string) bool {
	d, e := time.Parse(time.DateOnly, s)
	return e == nil && d.Year() >= 1900 && d.Year() <= 9998
}
func validTime(s string) bool { _, e := time.Parse("15:04", s); return e == nil && len(s) == 5 }
func oneOf(s, choices string) bool {
	return s != "" && !strings.Contains(s, " ") && strings.Contains(" "+choices+" ", " "+s+" ")
}

type State struct {
	Today      string     `json:"today"`
	Clock      string     `json:"clock"`
	Accounts   []Account  `json:"accounts"`
	Categories []Category `json:"categories"`
	Rules      []Rule     `json:"rules"`
	Settings   Settings   `json:"settings"`
	Budgets    []Budget   `json:"budgets"`
	Templates  []Template `json:"templates"`
	Schedules  []Schedule `json:"schedules"`
	Runs       []Run      `json:"runs"`
	Batches    []Batch    `json:"batches"`
	Loans      []Loan     `json:"loans"`
	Alerts     []string   `json:"alerts"`
}

type Account struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Kind            string `json:"kind"`
	Nature          string `json:"nature"`
	OpeningBalance  string `json:"openingBalance"`
	OpeningDate     string `json:"openingDate"`
	Balance         string `json:"balance"`
	IncludeInAssets bool   `json:"includeInAssets"`
	Archived        bool   `json:"archived"`
	Icon            string `json:"icon"`
	Color           string `json:"color"`
	SortOrder       int64  `json:"sortOrder"`
	Note            string `json:"note"`
	CreditLimit     string `json:"creditLimit"`
	BillingDay      int64  `json:"billingDay"`
	RepaymentDay    int64  `json:"repaymentDay"`
}

type Category struct {
	ID        int64  `json:"id"`
	ParentID  int64  `json:"parentId"`
	Direction string `json:"direction"`
	Name      string `json:"name"`
	Icon      string `json:"icon"`
	Color     string `json:"color"`
	SortOrder int64  `json:"sortOrder"`
	Enabled   bool   `json:"enabled"`
}

type Rule struct {
	ID         int64  `json:"id"`
	Keyword    string `json:"keyword"`
	Direction  string `json:"direction"`
	CategoryID int64  `json:"categoryId"`
	AccountID  int64  `json:"accountId"`
	Priority   int64  `json:"priority"`
	Enabled    bool   `json:"enabled"`
}

type Settings struct {
	DefaultAccountID int64  `json:"defaultAccountId"`
	IncomeAccountID  int64  `json:"incomeAccountId"`
	DefaultType      string `json:"defaultType"`
	Precision        int64  `json:"precision"`
	MonthStart       int64  `json:"monthStart"`
	WeekStart        int64  `json:"weekStart"`
	Privacy          bool   `json:"privacy"`
	IncomeColor      string `json:"incomeColor"`
	ExpenseColor     string `json:"expenseColor"`
	AllowModel       bool   `json:"allowModel"`
	Reminders        bool   `json:"reminders"`
	BudgetAlerts     bool   `json:"budgetAlerts"`
	Timezone         string `json:"timezone"`
}

type Transaction struct {
	SubscriptionID        int64    `json:"subscriptionId,omitempty"`
	ID                    int64    `json:"id"`
	Version               int64    `json:"version"`
	RequestID             string   `json:"requestId"`
	Type                  string   `json:"type"`
	Amount                string   `json:"amount"`
	AccountID             int64    `json:"accountId"`
	ToAccountID           int64    `json:"toAccountId"`
	CategoryID            int64    `json:"categoryId"`
	Date                  string   `json:"date"`
	Time                  string   `json:"time"`
	Title                 string   `json:"title"`
	Merchant              string   `json:"merchant"`
	Note                  string   `json:"note"`
	Tags                  []string `json:"tags"`
	IncludeInStats        bool     `json:"includeInStats"`
	IncludeInBudget       bool     `json:"includeInBudget"`
	OriginalTransactionID int64    `json:"originalTransactionId"`
	LoanID                int64    `json:"loanId"`
	Party                 string   `json:"party"`
	DueDate               string   `json:"dueDate"`
	Fee                   string   `json:"fee"`
	Interest              string   `json:"interest"`
	Source                string   `json:"source"`
	Deleted               bool     `json:"deleted"`
	Entries               []Entry  `json:"entries"`
	Attachment            string   `json:"attachment"`
	HasAttachment         bool     `json:"hasAttachment"`
	RuleKeyword           string   `json:"ruleKeyword"`
}

type Entry struct {
	AccountID int64  `json:"accountId"`
	Delta     string `json:"delta"`
}

type Loan struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Party     string `json:"party"`
	Date      string `json:"date"`
	DueDate   string `json:"dueDate"`
	Amount    string `json:"amount"`
	Paid      string `json:"paid"`
	Remaining string `json:"remaining"`
	AccountID int64  `json:"accountId"`
	Note      string `json:"note"`
}

type Budget struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	CategoryID int64  `json:"categoryId"`
	From       string `json:"from"`
	To         string `json:"to"`
	Amount     string `json:"amount"`
	Threshold  int64  `json:"threshold"`
	Used       string `json:"used"`
}

type Template struct {
	ID          int64       `json:"id"`
	Name        string      `json:"name"`
	Transaction Transaction `json:"transaction"`
}

type Schedule struct {
	Subscription *Subscription `json:"subscription,omitempty"`
	ID           int64         `json:"id"`
	Name         string        `json:"name"`
	Transaction  Transaction   `json:"transaction"`
	Unit         string        `json:"unit"`
	Interval     int64         `json:"interval"`
	Start        string        `json:"start"`
	End          string        `json:"end"`
	Time         string        `json:"time"`
	Mode         string        `json:"mode"`
	Paused       bool          `json:"paused"`
	Next         string        `json:"next"`
}

type Run struct {
	ScheduleID    int64  `json:"scheduleId"`
	Date          string `json:"date"`
	Status        string `json:"status"`
	TransactionID int64  `json:"transactionId"`
}

type Batch struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Date   string `json:"date"`
	Count  int64  `json:"count"`
	Undone bool   `json:"undone"`
}

type ReportData struct {
	Items       []Transaction `json:"items"`
	Accounts    []Account     `json:"accounts"`
	Opening     []Account     `json:"opening"`
	Assets      string        `json:"assets"`
	Liabilities string        `json:"liabilities"`
	Net         string        `json:"net"`
	Income      string        `json:"income"`
	Expense     string        `json:"expense"`
}

type Day struct {
	Date    string `json:"date"`
	Income  string `json:"income"`
	Expense string `json:"expense"`
}

type Page struct {
	Items []Transaction `json:"items"`
	Total int64         `json:"total"`
	Days  []Day         `json:"days"`
}
