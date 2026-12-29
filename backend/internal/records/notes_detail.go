package records

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"daybook/backend/internal/webapi"
)

// 在同一只读快照核对业务实例和原件，避免恢复备份后按旧 ID 打开另一条记录。
func serveNoteDetail(db *sql.DB, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q, err := url.ParseQuery(r.URL.RawQuery)
	id, idErr := strconv.ParseInt(q.Get("id"), 10, 64)
	if err != nil || len(q) != 2 || len(q["id"]) != 1 || len(q["instance"]) != 1 ||
		q.Get("instance") == "" || idErr != nil || id <= 0 || strconv.FormatInt(id, 10) != q.Get("id") {
		webapi.Fail(w, http.StatusBadRequest, "请提供有效的备忘录编号和数据实例")
		return
	}
	tx, err := db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		webapi.Fail(w, http.StatusInternalServerError, "无法读取备忘录")
		return
	}
	defer tx.Rollback()
	var instance string
	if err := tx.QueryRowContext(r.Context(), "SELECT value FROM prefs WHERE key='tasks.instance'").Scan(&instance); err != nil {
		webapi.Fail(w, http.StatusInternalServerError, "无法读取数据实例")
		return
	}
	if instance != q.Get("instance") {
		webapi.Fail(w, http.StatusConflict, "数据实例已变化，请刷新后重试")
		return
	}
	note, err := previousNote(tx, &Record{ID: id})
	if errors.Is(err, errNoteConflict) {
		webapi.Fail(w, http.StatusNotFound, "备忘录不存在或已删除")
		return
	}
	if err != nil || tx.Commit() != nil {
		webapi.Fail(w, http.StatusInternalServerError, "无法读取备忘录")
		return
	}
	webapi.Reply(w, map[string]any{"instance": instance, "note": note})
}
