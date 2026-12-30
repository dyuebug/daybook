package finance

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"daybook/internal/apierror"
)

// 搜索与原件复核共用同一个只读快照。配置异常时不读取账单。
func AllowSearch(ctx context.Context, tx *sql.Tx) (bool, error) {
	ok, err := checkReady(ctx, tx)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, ErrMigration
	}
	cfg, err := settings(tx)
	return err == nil && !cfg.Privacy, err
}

type accountChoice struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type categoryChoice struct {
	accountChoice
	Direction string `json:"direction"`
	ParentID  int64  `json:"parentId"`
	Enabled   bool   `json:"enabled"`
}
type captureChoices struct {
	Today      string           `json:"today"`
	Clock      string           `json:"clock"`
	Accounts   []accountChoice  `json:"accounts"`
	Categories []categoryChoice `json:"categories"`
}

// 快速记账只读可用选项，不载入交易、余额、账户备注或触发计划。
func readChoices(ctx context.Context, db *sql.DB) (captureChoices, error) {
	var out captureChoices
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	cfg, err := settings(tx)
	if err != nil {
		return out, err
	}
	now := time.Now().In(location(cfg))
	out.Today, out.Clock = now.Format(time.DateOnly), now.Format("15:04")
	out.Accounts, err = rowsOf(tx, `SELECT id,name FROM finance_accounts WHERE book=1 AND json_extract(info,'$.archived')=0 AND json_extract(info,'$.kind')!='history' ORDER BY json_extract(info,'$.sortOrder'),id`, func(r *sql.Rows, a *accountChoice) error { return r.Scan(&a.ID, &a.Name) })
	if err != nil {
		return out, err
	}
	out.Categories, err = rowsOf(tx, `SELECT id,name,direction,coalesce(parent,0),1 FROM finance_categories WHERE book=1 AND json_extract(info,'$.enabled')=1 ORDER BY json_extract(info,'$.sortOrder'),id`, func(r *sql.Rows, c *categoryChoice) error {
		return r.Scan(&c.ID, &c.Name, &c.Direction, &c.ParentID, &c.Enabled)
	})
	return out, err
}
func serveChoices(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	out, err := readChoices(r.Context(), db)
	if err != nil {
		apierror.Reply(w, 503, apierror.Unavailable, "暂时无法读取可用账户与分类")
		return
	}
	send(w, out, nil)
}
