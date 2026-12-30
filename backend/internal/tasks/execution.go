package tasks

import (
	"database/sql"
	"net/http"
	"strconv"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

type documentChange struct {
	Action         string `json:"action"`
	TargetInstance string `json:"targetInstance"`
	TargetID       string `json:"targetId"`
	Revision       int64  `json:"revision"`
	LinkID         int64  `json:"linkId"`
}

func (d documentChange) apply(tx *sql.Tx, t Task) (Task, error) {
	var err error
	switch d.Action {
	case "link":
		if d.Revision <= 0 || d.TargetID == "" || d.LinkID != 0 {
			return Task{}, ErrInvalid
		}
		err = checkChange(tx.Exec(`INSERT INTO task_documents(record_id,instance,document_id)
  SELECT ?,?,n.id FROM kb_nodes n JOIN kb_visible_edits v ON v.id=n.id
  WHERE n.id=? AND n.kind='document' AND n.revision=? ON CONFLICT DO NOTHING`, t.ID, d.TargetInstance, d.TargetID, d.Revision))
	case "unlink":
		if d.LinkID <= 0 || d.TargetID != "" || d.Revision != 0 {
			return Task{}, ErrInvalid
		}
		err = checkChange(tx.Exec("DELETE FROM task_documents WHERE id=? AND record_id=?", d.LinkID, t.ID))
	default:
		return Task{}, ErrInvalid
	}
	if err != nil {
		return Task{}, err
	}
	if err = checkChange(tx.Exec("UPDATE task_meta SET version=version+1 WHERE record_id=? AND version=?", t.ID, t.Version)); err != nil {
		return Task{}, err
	}
	if _, err = tx.Exec("UPDATE task_activity SET action='document' WHERE record_id=? AND version=?", t.ID, t.Version+1); err != nil {
		return Task{}, err
	}
	if _, err = tx.Exec("UPDATE records SET updated=unixepoch() WHERE id=?", t.ID); err != nil {
		return Task{}, err
	}
	return Get(tx, t.ID)
}

type taskDocument struct {
	LinkID   int64  `json:"linkId"`
	TargetID string `json:"targetId,omitempty"`
	BookID   string `json:"bookId,omitempty"`
	Title    string `json:"title,omitempty"`
}

type activity struct {
	Version  int64  `json:"version"`
	At       int64  `json:"at"`
	Action   string `json:"action"`
	Status   string `json:"status"`
	Estimate int    `json:"estimate"`
	Due      string `json:"due"`
}

// documents 由应用路由在知识库读锁与实例校验内调用。普通任务读取不携带任何文档元数据。
func executionHTTP(db *sql.DB, w http.ResponseWriter, r *http.Request, id int64, op string) (any, error) {
	kb := r.Header.Get("X-KB-Instance")
	if op == "documents" && kb == "" {
		return nil, ErrConflict
	}
	if r.Method == http.MethodPost && op == "documents" {
		var input struct {
			Instance  string `json:"instance"`
			RequestID string `json:"requestId"`
			Version   int64  `json:"version"`
			documentChange
		}
		if webapi.Decode(w, r, &input) != nil || r.URL.RawQuery != "" {
			return nil, ErrInvalid
		}
		if input.TargetInstance != kb {
			return nil, ErrConflict
		}
		out, err := mutate(db, op, id, mutation{Instance: input.Instance, RequestID: input.RequestID, Version: input.Version, Document: &input.documentChange})
		return out.task, err
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return nil, ErrNotFound
	}
	instance := r.URL.Query().Get("instance")
	if instance == "" {
		return nil, ErrInvalid
	}
	return transactionContext(r.Context(), db, func(tx *sql.Tx) (any, error) {
		if err := checkInstance(tx, instance); err != nil {
			return nil, err
		}
		t, err := Get(tx, id)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"instance": instance, "version": t.Version}
		if op == "documents" {
			links, err := storage.Query(tx, `SELECT l.id,coalesce(n.id,''),coalesce(n.book_id,''),coalesce(n.title,'')
    FROM task_documents l LEFT JOIN kb_nodes n ON l.instance=? AND l.document_id=n.id AND n.kind='document'
    AND EXISTS(SELECT 1 FROM kb_visible_edits v WHERE v.id=n.id)
    WHERE l.record_id=? ORDER BY l.id`, func(rows *sql.Rows, x *taskDocument) error {
				return rows.Scan(&x.LinkID, &x.TargetID, &x.BookID, &x.Title)
			}, kb, id)
			out["links"] = links
			return out, err
		}
		var before int64
		if raw := r.URL.Query().Get("before"); raw != "" {
			before, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || before <= 0 {
				return nil, ErrInvalid
			}
		}
		var estimate int
		var baseline bool
		if err = tx.QueryRow("SELECT estimate,action='baseline' FROM task_activity WHERE record_id=? ORDER BY version LIMIT 1", id).Scan(&estimate, &baseline); err != nil {
			return nil, err
		}
		items, err := storage.Query(tx, `SELECT version,at,action,status,estimate,due_date FROM task_activity
    WHERE record_id=? AND (?=0 OR version<?) ORDER BY version DESC LIMIT 51`, func(rows *sql.Rows, x *activity) error {
			return rows.Scan(&x.Version, &x.At, &x.Action, &x.Status, &x.Estimate, &x.Due)
		}, id, before, before)
		if err != nil {
			return nil, err
		}
		if len(items) > 50 {
			out["before"] = items[49].Version
			items = items[:50]
		}
		out["originalEstimate"], out["baseline"], out["items"] = estimate, baseline, items
		return out, nil
	})
}
