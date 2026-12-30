package backend

import (
	"context"
	"database/sql"
	"net/url"
	"strconv"
	"strings"
	"time"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/finance"
)

// 列、表与排序全部由适配器指定，用户输入仅作绑定参数。定位分支直接走原件主键。
func discoverQuery(ctx context.Context, tx *sql.Tx, p discoverInput, selectSQL, filter, order, id string, scan func(*sql.Rows, *discoverItem) error) ([]discoverItem, error) {
	query := selectSQL + " AND " + id + "=?1"
	args := []any{p.SourceID}
	if p.SourceID == "" {
		query = selectSQL + " AND " + filter + " ORDER BY " + order + " LIMIT ?4 OFFSET ?5"
		args = []any{p.Q, p.From, p.To, p.Limit + 1, p.Offset}
	}
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []discoverItem
	for rows.Next() {
		var item discoverItem
		if err = scan(rows, &item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// 只接受适配器固定列名。保留命中前的 35 字，长关键词也应能在前端完整高亮。
func discoverSnippet(column string) string {
	return "substr(" + column + ",max(1,instr(lower(" + column + "),lower(?1))-35),max(150,length(?1)+35))"
}

func discoverRecords(ctx context.Context, tx *sql.Tx, p discoverInput) ([]discoverItem, error) {
	day, route, table := "r.date", "#note", `records r JOIN note_meta n ON n.record_id=r.id WHERE r.kind='note'`
	if p.Source == "task" {
		day, route = "coalesce(nullif(m.due_date,''),m.start_date)", "#task"
		table = `task_meta m JOIN records r ON r.id=m.record_id JOIN task_lists l ON l.id=m.list_id
    WHERE r.kind='task' AND m.deleted_at IS NULL AND m.archived_at IS NULL AND l.archived_at IS NULL`
	} else if p.Source == "countdown" {
		table, route = `countdown_meta m JOIN records r ON r.id=m.record_id WHERE r.kind='count' AND m.archived=0`, "#count"
	}
	fields := discoverSnippet("r.body")
	if p.SourceID != "" {
		fields = "r.body"
	}
	if p.Source == "countdown" {
		fields += ",m.start_date,m.event_type,m.repeat_type,m.repeat_interval"
	}
	query := "SELECT r.id,r.title," + day + "," + fields + " FROM " + table
	filter := `(instr(lower(r.title),lower(?1)) OR instr(lower(r.body),lower(?1)) OR instr(lower(r.tag),lower(?1))) AND
  (?2='' OR ` + day + `>=?2) AND (?3='' OR (` + day + `<>'' AND ` + day + `<=?3))`
	return discoverQuery(ctx, tx, p, query, filter, "r.updated DESC,r.id DESC", "r.id", func(rows *sql.Rows, r *discoverItem) error {
		var body, start, event, repeat string
		var interval int
		fields := []any{&r.SourceID, &r.Title, &r.Date, &body}
		if p.Source == "countdown" {
			fields = append(fields, &start, &event, &repeat, &interval)
		}
		if err := rows.Scan(fields...); err != nil {
			return err
		}
		r.Route = route
		if p.SourceID == "" {
			r.Summary = body
		} else if p.Source == "countdown" {
			r.Detail = map[string]any{"body": body, "startDate": start, "eventType": event, "repeatType": repeat, "repeatInterval": interval}
		} else if p.Source == "note" {
			r.Detail = map[string]string{"body": body}
		}
		if r.Title == "" {
			r.Title = "未命名备忘录"
		}
		return nil
	})
}

func discoverKnowledge(ctx context.Context, tx *sql.Tx, p discoverInput) ([]discoverItem, error) {
	var instance, user string
	if err := tx.QueryRowContext(ctx, "SELECT instance_id,user_id FROM kb_scope WHERE id=1").Scan(&instance, &user); err != nil {
		return nil, err
	}
	if instance != p.KnowledgeInstance || user != p.UserID {
		return nil, calendar.ErrInstance
	}
	// 日期按服务器本地日历截取，与毫秒编辑时间比较，保留时区切换日的长度。
	if p.From != "" {
		d, _ := time.ParseInLocation(time.DateOnly, p.From, time.Local)
		p.From = strconv.FormatInt(d.UnixMilli(), 10)
	}
	if p.To != "" {
		d, _ := time.ParseInLocation(time.DateOnly, p.To, time.Local)
		p.To = strconv.FormatInt(d.AddDate(0, 0, 1).UnixMilli(), 10)
	}
	snippet := discoverSnippet("d.body")
	if p.SourceID != "" {
		// 重核只需要当前可见性与定位信息，原件编号不是搜索词。
		snippet = "''"
	}
	query := `SELECT v.id,v.title,v.edited_at,v.book_id,` + snippet + ` FROM kb_visible_edits v
   JOIN kb_documents d ON d.node_id=v.id WHERE v.kind='document'`
	match := `(instr(lower(v.title),lower(?1)) OR instr(lower(v.book),lower(?1)) OR instr(lower(d.body),lower(?1)))`
	id, updated := "v.id", "v.edited_at"
	if p.Source == "annotation" {
		query = `SELECT d.id,substr(trim(d.body),1,44),d.updated_at,'',` + snippet + ` FROM kb_notes d WHERE d.deleted_at IS NULL`
		match, id, updated = "instr(lower(d.body),lower(?1))", "d.id", "d.updated_at"
	}
	filter := match + " AND (?2='' OR " + updated + ">=CAST(?2 AS INTEGER)) AND (?3='' OR " + updated + "<CAST(?3 AS INTEGER))"
	return discoverQuery(ctx, tx, p, query, filter, updated+" DESC,"+id, id, func(rows *sql.Rows, r *discoverItem) error {
		var ms int64
		if err := rows.Scan(&r.SourceID, &r.Title, &ms, &r.BookID, &r.Summary); err != nil {
			return err
		}
		r.Date = time.UnixMilli(ms).Format(time.DateOnly)
		r.KnowledgeInstance, r.UserID = instance, user
		book := url.PathEscape(r.BookID)
		if p.Source == "annotation" {
			book = "notes"
		}
		r.Route = "#knowledge/" + book + "/" + url.PathEscape(r.SourceID)
		return nil
	})
}

var financeKinds = map[string]string{"expense": "支出", "income": "收入", "transfer": "转账", "refund": "退款", "borrow": "借入", "lend": "借出", "repay": "还款", "collect": "收款", "adjust": "调整"}

func discoverFinance(ctx context.Context, tx *sql.Tx, p discoverInput) ([]discoverItem, error) {
	enabled, err := finance.AllowSearch(ctx, tx)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, calendar.ErrForbidden
	}
	query := `SELECT t.id,t.day,t.kind,coalesce(json_extract(t.info,'$.title'),''),coalesce(c.name,'')`
	if p.SourceID != "" {
		query += `,t.amount,a.name,coalesce(json_extract(t.info,'$.merchant'),''),coalesce(json_extract(t.info,'$.note'),'')`
	}
	query += ` FROM finance_transactions t JOIN finance_accounts a ON t.account=a.id
  LEFT JOIN finance_categories c ON t.category=c.id WHERE t.book=1 AND t.deleted=0`
	filter := `(?2='' OR t.day>=?2) AND (?3='' OR t.day<=?3) AND
 (instr(lower(json_extract(t.info,'$.title')),lower(?1)) OR instr(lower(json_extract(t.info,'$.merchant')),lower(?1))
 OR instr(lower(json_extract(t.info,'$.note')),lower(?1)) OR instr(lower(c.name),lower(?1)) OR instr(lower(a.name),lower(?1)))`
	return discoverQuery(ctx, tx, p, query, filter, "t.day DESC,t.clock DESC,t.id DESC", "t.id", func(rows *sql.Rows, r *discoverItem) error {
		var kind, category, account, merchant, body string
		var amount int64
		fields := []any{&r.SourceID, &r.Date, &kind, &r.Title, &category}
		if p.SourceID != "" {
			fields = append(fields, &amount, &account, &merchant, &body)
		}
		if err := rows.Scan(fields...); err != nil {
			return err
		}
		label := financeKinds[kind]
		if label == "" {
			label = "账单"
		}
		if r.Title == "" {
			r.Title = label
		}
		r.Summary = strings.TrimSpace(label + " " + category)
		r.Route = "#ledger/transactions/" + r.Date
		if p.SourceID != "" {
			r.Detail = map[string]string{"body": body, "amount": finance.Money(amount) + " 元", "kind": label, "merchant": merchant, "account": account, "category": category}
		}
		return nil
	})
}
