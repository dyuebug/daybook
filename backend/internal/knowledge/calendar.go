package knowledge

import (
	"context"
	"database/sql"
	"net/http"
)

// WithInstance 供已通过 webapi.Guard 的跨域接口使用。必须显式绑定知识库实例，
// 关联写入还需核对命令目标，在整个操作（包括重放）结束前禁止恢复备份。
func WithInstance(db *sql.DB, w http.ResponseWriter, r *http.Request, target string, run func()) {
	if !knowledgeGate.TryRLock() {
		backupError(w, errBackupBusy)
		return
	}
	defer knowledgeGate.RUnlock()
	ids := r.Header.Values("X-KB-Instance")
	if len(ids) != 1 || ids[0] == "" || target != "" && ids[0] != target {
		replyError(w, errScope)
		return
	}
	if _, err := checkInstance(db, w, r); err != nil {
		replyError(w, err)
		return
	}
	run()
}

// CalendarDaily 只读取已存在且可见的业务日绑定。每日最多一篇，年视图只返回日期计数。
type CalendarDaily struct {
	Day, ID, BookID, InstanceID, Title string
	Revision                           int64
}

func ReadCalendarDaily(ctx context.Context, tx *sql.Tx, from, until string, density map[string]int) ([]CalendarDaily, error) {
	const visible = ` FROM kb_daily_notes d JOIN kb_visible_edits v ON v.id=d.node_id `
	const window = ` WHERE d.day>=? AND d.day<? `
	query := `SELECT d.day,v.id,v.book_id,s.instance_id,v.title,n.revision` + visible +
		` JOIN kb_nodes n ON n.id=v.id JOIN kb_scope s ON s.id=1` + window + ` ORDER BY d.day`
	if density != nil {
		query = `SELECT d.day,count(*)` + visible + window + ` GROUP BY d.day`
	}
	rows, err := tx.QueryContext(ctx, query, from, until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []CalendarDaily
	for rows.Next() {
		var d CalendarDaily
		if density != nil {
			var n int
			if err := rows.Scan(&d.Day, &n); err != nil {
				return nil, err
			}
			density[d.Day] += n
			continue
		}
		if err := rows.Scan(&d.Day, &d.ID, &d.BookID, &d.InstanceID, &d.Title, &d.Revision); err != nil {
			return nil, err
		}
		entries = append(entries, d)
	}
	return entries, rows.Err()
}
