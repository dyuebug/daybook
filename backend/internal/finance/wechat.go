package finance

import "database/sql"

// AgentUndo 仅允许撤销仍处于初始版本的助手流水。保留原交易及关联检查。
func AgentUndo(tx *sql.Tx, origin string, id int64) error {
	t, err := get(tx, id, false)
	if err != nil {
		return err
	}
	if t.Source != "agent" || t.RequestID != origin || t.Version != 1 || t.Deleted {
		return stale
	}
	if err = change(tx, id, t.Version, true); err != nil {
		return err
	}
	return checkFunds(tx)
}
