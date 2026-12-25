package finance

// Totals 给筛选后的流水复用报表收支口径，返回整数分。
func Totals(t Transaction) (income, expense int64) { return totals(t) }
