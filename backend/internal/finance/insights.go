package finance

import (
	"database/sql"
	"strconv"
	"time"
)

// InsightQuery 由服务端解析，日期和本地实体 ID 不接受模型赋值。
type InsightQuery struct {
	Goals                           []SavingGoal
	ByCategory                      bool
	Kind, From, To, Period, Compare string
	AccountID, CategoryID, Target   int64
}

type InsightValue struct {
	Label  string            `json:"label"`
	Value  string            `json:"value"`
	Money  bool              `json:"money"`
	Filter map[string]string `json:"filter,omitempty"`
}
type InsightRow struct {
	Cells  []string          `json:"cells"`
	Filter map[string]string `json:"filter,omitempty"`
}

type Insight struct {
	Kind         string         `json:"kind"`
	Title        string         `json:"title"`
	From         string         `json:"from"`
	To           string         `json:"to"`
	Summary      string         `json:"summary"`
	Basis        string         `json:"basis"`
	Notice       string         `json:"notice"`
	Estimated    bool           `json:"estimated"`
	Metrics      []InsightValue `json:"metrics"`
	Columns      []string       `json:"columns"`
	MoneyColumns []int          `json:"moneyColumns"`
	Rows         []InsightRow   `json:"rows"`
	Chart        []InsightValue `json:"chart"`
	Signal       string         `json:"-"`
}

func insightFilter(q InsightQuery, scope string) map[string]string {
	f := map[string]string{"from": q.From, "to": q.To}
	if scope != "" {
		f["scope"] = scope
	}
	if q.AccountID != 0 {
		f["accountId"] = strconv.FormatInt(q.AccountID, 10)
	}
	if q.CategoryID != 0 {
		f["categoryId"] = strconv.FormatInt(q.CategoryID, 10)
	}
	return f
}

func insightMatch(t Transaction, s State, q InsightQuery) bool {
	// 收支统计中转账只产生付款方的手续费，账户流水另按分录计算。
	if q.AccountID != 0 && q.AccountID != t.AccountID {
		return false
	}
	if q.CategoryID == 0 || q.CategoryID == t.CategoryID {
		return true
	}
	for _, c := range s.Categories {
		if c.ID == t.CategoryID {
			return c.ParentID == q.CategoryID
		}
	}
	return false
}

// Analyze 仅分派到预定义的报表，使用账本时区下的日期。
func Analyze(db *sql.DB, s State, q InsightQuery) (Insight, error) {
	out := Insight{Kind: q.Kind, From: q.From, To: q.To}
	start, _ := time.Parse(time.DateOnly, q.From)
	if !validDate(q.From) || !validDate(q.To) || q.From > q.To || q.To > start.AddDate(5, 0, -1).Format(time.DateOnly) || q.Kind != "forecast" && q.To > s.Today {
		return out, invalid
	}
	var err error
	switch q.Kind {
	case "summary", "account", "comparison", "budget":
		err = coreInsight(db, s, q, &out)
	case "fixed", "anomaly", "forecast", "savings":
		err = historyInsight(db, s, q, &out)
	default:
		return out, invalid
	}
	return out, err
}
