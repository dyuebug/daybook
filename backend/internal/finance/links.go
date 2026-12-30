package finance

import "database/sql"

// LinkDay 与储蓄详情使用相同的账本时区和截止日。
func LinkDay(tx *sql.Tx) (string, error) {
	cfg, err := settings(tx)
	if err != nil {
		return "", err
	}
	return today(cfg), nil
}
