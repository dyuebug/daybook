package finance

import "database/sql"

func AllowAgentModel(db *sql.DB) bool {
	cfg, err := settings(db)
	return err == nil && cfg.AllowModel && !cfg.Privacy
}

// AgentPreview 只解析有效的收支账户和分类。找不到分类时不沿用迁移路径创建新分类。
func AgentPreview(tx *sql.Tx, t Transaction, category string) (Transaction, string, string, error) {
	cfg, err := settings(tx)
	if err != nil || cfg.Privacy || t.Type != "expense" && t.Type != "income" || t.ID != 0 {
		return t, "", "", invalid
	}
	if t.Date == "" {
		t.Date = today(cfg)
	}
	if t.AccountID == 0 {
		t.AccountID = cfg.DefaultAccountID
		if t.Type == "income" {
			t.AccountID = cfg.IncomeAccountID
		}
	}
	account, err := active(tx, t.AccountID)
	if err != nil {
		return t, "", "", err
	}
	if t.CategoryID == 0 && category == "" {
		category = "其他支出"
		if t.Type == "income" {
			category = "其他收入"
		}
	}
	var matches int
	err = tx.QueryRow(`SELECT count(*), coalesce(min(id),0), coalesce(min(name),'') FROM finance_categories
		WHERE book=1 AND direction=? AND (?=0 OR id=?) AND (?='' OR name=?) AND json_extract(info,'$.enabled')=1`,
		t.Type, t.CategoryID, t.CategoryID, category, category).Scan(&matches, &t.CategoryID, &category)
	if err != nil || matches != 1 {
		return t, "", "", invalid
	}
	t.IncludeInStats, t.IncludeInBudget = true, t.Type == "expense"
	_, _, _, err = normalize(tx, &t, "agent")
	return t, account.Name, category, err
}

// AgentPost 与 SaveMany 使用相同的入账和储蓄约束，由调用方在同一事务内验证预览并提交。
func AgentPost(tx *sql.Tx, t Transaction) (int64, error) {
	saved, err := post(tx, t, "agent", 0)
	if err != nil {
		return 0, err
	}
	if saved.Deleted || saved.Type != t.Type || saved.Amount != t.Amount || saved.Title != t.Title ||
		saved.Date != t.Date || saved.AccountID != t.AccountID || saved.CategoryID != t.CategoryID {
		return 0, stale
	}
	return saved.ID, checkFunds(tx)
}
