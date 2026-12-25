package finance

import (
	"database/sql"
	"errors"
)

// 在整批业务操作结束后检查，避免逐笔校验误拒绝同一天的批量修改。
// 只读取分配过的账户以及储蓄转账的来源账户，跨日补录也不能占用已存资金。
func writeFunds(db *sql.DB, fn func(*sql.Tx) error) error {
	return write(db, func(tx *sql.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		if !Ready(tx) {
			return nil
		}
		return checkFunds(tx)
	})
}

func checkFunds(tx *sql.Tx) error {
	var has bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM finance_savings)").Scan(&has); err != nil || !has {
		return err
	}
	// 按日期合并真实余额变动与目标占用变动。普通账户未分配时仍允许原有的负余额。
	var insufficient bool
	err := tx.QueryRow(`WITH involved AS (
 SELECT account FROM finance_savings UNION SELECT t.account FROM finance_savings m JOIN finance_transactions t ON t.id=m.tx
 ), movements AS (
 SELECT account,day,delta AS held,0 AS cash,0 AS outgoing FROM finance_savings
 UNION ALL
 SELECT e.account,t.day,0,e.delta,t.source='savings' AND e.delta<0
 FROM involved i JOIN finance_entries e ON e.account=i.account JOIN finance_transactions t ON t.id=e.tx WHERE t.deleted=0
 ), daily AS (
 SELECT account,day,sum(held) AS held,sum(cash) AS cash,max(outgoing) AS outgoing FROM movements GROUP BY account,day
 ), running AS (
 SELECT account,day,sum(held) OVER w AS reserved,sum(cash) OVER w AS change,outgoing FROM daily
 WINDOW w AS (PARTITION BY account ORDER BY day)
 )
 SELECT EXISTS(SELECT 1 FROM running r JOIN finance_accounts a ON a.id=r.account
 WHERE (reserved>0 OR outgoing) AND (a.opening+r.change<reserved OR r.day<json_extract(a.info,'$.openingDate')))`).Scan(&insufficient)
	if err != nil {
		return err
	}
	if insufficient {
		return goalFunds
	}
	return nil
}

func checkGoalAccount(tx *sql.Tx, a Account, day string) error {
	var linked bool
	var first string
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM finance_goals WHERE account=? AND status!='archived')
 OR coalesce(sum(delta),0)>0,coalesce(min(day),'') FROM finance_savings WHERE account=?`, a.ID, a.ID).Scan(&linked, &first)
	if err != nil {
		return err
	}
	if first != "" && (a.OpeningDate > first || a.Nature != "asset") {
		return errors.New("已有储蓄历史，不能改变账户性质或将期初日期移到首笔储蓄记录后")
	}
	if linked && a.OpeningDate > day {
		return errors.New("关联储蓄目标的账户不能将期初日期改到未来")
	}
	if linked && (a.Archived || a.Nature != "asset") {
		return errors.New("账户关联储蓄目标，请先取出已存金额并归档目标或解除关联")
	}
	return nil
}

// 恢复时除外键外，还必须检查历史每一笔分配、初始日期和对应转账，拒绝不完整的备份。
func checkSavingsBackup(tx *sql.Tx) error {
	var bad bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM finance_savings m JOIN finance_goals g ON g.id=m.goal
 JOIN finance_accounts a ON a.id=m.account LEFT JOIN finance_transactions t ON t.id=m.tx
 WHERE m.day<g.start OR m.day<json_extract(a.info,'$.openingDate') OR json_extract(a.info,'$.kind')='history'
 OR json_extract(a.info,'$.nature')!='asset' OR length(m.note)>3000
 OR (m.tx IS NOT NULL AND (t.source!='savings' OR t.request!=m.request OR t.kind!='transfer' OR t.deleted!=0 OR t.fee!=0
 OR t.day!=m.day OR t.amount!=m.delta OR t.destination!=m.account OR t.stats!=0 OR t.budget!=0)))
 OR EXISTS(SELECT 1 FROM finance_transactions t WHERE t.source='savings' AND NOT EXISTS(SELECT 1 FROM finance_savings m WHERE m.tx=t.id))
 OR EXISTS(SELECT 1 FROM (SELECT sum(delta) OVER (PARTITION BY goal,account ORDER BY day,id) AS n FROM finance_savings) WHERE n<0)
 OR EXISTS(SELECT 1 FROM finance_savings m JOIN finance_goals g ON g.id=m.goal JOIN finance_accounts a ON a.id=m.account
 GROUP BY m.goal,m.account HAVING sum(m.delta)>0 AND (g.account!=m.account OR json_extract(a.info,'$.archived')))
 OR EXISTS(SELECT 1 FROM finance_goals g JOIN finance_accounts a ON a.id=g.account WHERE g.status!='archived'
 AND (json_extract(a.info,'$.archived') OR json_extract(a.info,'$.nature')!='asset' OR json_extract(a.info,'$.kind')='history'))`).Scan(&bad)
	if err != nil || bad {
		return badBackup
	}
	rows, err := tx.Query("SELECT name,icon,note,start,due,request FROM finance_goals UNION ALL SELECT 'x','',note,day,day,request FROM finance_savings")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name, icon, note, start, due, request string
		if rows.Scan(&name, &icon, &note, &start, &due, &request) != nil || !validGoal(name, icon, note, start, due) || !validName(request) {
			return badBackup
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return checkFunds(tx)
}
