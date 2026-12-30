package tasks

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

type structureAction struct {
	Instance    string `json:"instance"`
	RequestID   string `json:"requestId"`
	Action      string `json:"action"`
	Version     int64  `json:"version"`
	PeerID      int64  `json:"peerId"`
	PeerVersion int64  `json:"peerVersion"`
	Direction   string `json:"direction"`
	TemplateID  int64  `json:"templateId"`
	SourceID    int64  `json:"sourceId"`
	ParentID    int64  `json:"parentId,omitempty"`
	ListID      int64  `json:"listId"`
	Name        string `json:"name"`
	BaseDate    string `json:"baseDate"`
}

type structureReceipt struct {
	ID      int64 `json:"id"`
	Version int64 `json:"version"`
}

func structureHTTP(db *sql.DB, w http.ResponseWriter, r *http.Request, op string, id int64) (any, error) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return transactionContext(r.Context(), db, func(tx *sql.Tx) (any, error) {
			instance := r.URL.Query().Get("instance")
			if err := checkInstance(tx, instance); err != nil {
				return nil, err
			}
			if op == "templates" {
				return templateIndex(tx, instance)
			}
			return relationships(tx, id, instance)
		})
	}
	var q structureAction
	if r.Method != http.MethodPost || r.URL.RawQuery != "" || webapi.Decode(w, r, &q) != nil || !requestKey.MatchString(q.RequestID) || q.Instance == "" {
		return nil, ErrInvalid
	}
	return transactionContext(r.Context(), db, func(tx *sql.Tx) (structureReceipt, error) {
		return q.saveStructure(tx, op, id)
	})
}

// 先查同一事务的回执。重复请求即使晚于关联解除或模板删除，也不重新执行。
func (q structureAction) saveStructure(tx *sql.Tx, op string, id int64) (out structureReceipt, err error) {
	if err = checkInstance(tx, q.Instance); err != nil {
		return
	}
	encoded, err := json.Marshal([]any{op, id, q})
	if err != nil {
		return
	}
	sum := sha256.Sum256(encoded)
	var digest []byte
	err = tx.QueryRow("SELECT fingerprint,result_id,result_version FROM task_requests WHERE request_id=?", q.RequestID).Scan(&digest, &out.ID, &out.Version)
	if err == nil {
		if !bytes.Equal(digest, sum[:]) {
			return structureReceipt{}, ErrConflict
		}
		return
	}
	if err != sql.ErrNoRows {
		return
	}
	if op == "relations" {
		out, err = q.changeRelation(tx, id)
	} else {
		out, err = q.changeTemplate(tx)
	}
	if err != nil {
		return
	}
	_, err = tx.Exec("INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES(?,?,?,?)", q.RequestID, sum[:], out.ID, out.Version)
	return
}

type relation struct {
	ID        int64  `json:"id"`
	Version   int64  `json:"version"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Direction string `json:"direction"`
}

func relationships(tx *sql.Tx, id int64, instance string) (any, error) {
	t, err := Get(tx, id)
	if err != nil {
		return nil, err
	}
	items, err := storage.Query(tx, `WITH peers(id,direction) AS (
   SELECT predecessor_id,'before' FROM task_dependencies WHERE record_id=?1 UNION ALL
   SELECT record_id,'after' FROM task_dependencies WHERE predecessor_id=?1)
   SELECT p.id,m.version,p.direction,CASE WHEN m.archived_at IS NULL AND m.deleted_at IS NULL THEN r.title ELSE '' END,
     CASE WHEN m.archived_at IS NULL AND m.deleted_at IS NULL THEN m.status ELSE 'unavailable' END
   FROM peers p JOIN task_meta m ON m.record_id=p.id JOIN records r ON r.id=p.id ORDER BY p.direction DESC,p.id`, func(rows *sql.Rows, x *relation) error {
		return rows.Scan(&x.ID, &x.Version, &x.Direction, &x.Title, &x.Status)
	}, id)
	if err != nil {
		return nil, err
	}
	blocked := 0
	for _, peer := range items {
		if peer.Direction == "before" && peer.Status != Done {
			blocked++
		}
	}
	return map[string]any{"instance": instance, "version": t.Version, "items": items, "waiting": blocked, "blocked": blocked > 0 && t.Status != Done}, nil
}

func (q structureAction) changeRelation(tx *sql.Tx, id int64) (out structureReceipt, err error) {
	if q.Version < 1 || q.PeerVersion < 1 || q.PeerID <= 0 || q.PeerID == id || (q.Direction != "before" && q.Direction != "after") ||
		(q.Action != "add" && q.Action != "remove") || q.TemplateID != 0 || q.SourceID != 0 || q.ListID != 0 || q.ParentID != 0 || q.Name != "" || q.BaseDate != "" {
		return out, ErrInvalid
	}
	current, err := Get(tx, id)
	if err != nil {
		return out, err
	}
	if current.Version != q.Version {
		return out, ErrConflict
	}
	child, parent := id, q.PeerID
	if q.Direction == "after" {
		child, parent = parent, child
	}
	if q.Action == "add" {
		peer, err := Get(tx, q.PeerID)
		if err != nil {
			return out, err
		}
		if peer.Version != q.PeerVersion {
			return out, ErrConflict
		}
		// 包括暂时归档、回收的边，避免恢复后产生环。UNION 去重，汇合路径只遍历一次。
		var cycle bool
		if err = tx.QueryRow(`WITH RECURSIVE chain(id) AS (VALUES(?1) UNION
    SELECT d.predecessor_id FROM task_dependencies d JOIN chain c ON d.record_id=c.id)
    SELECT EXISTS(SELECT 1 FROM chain WHERE id=?2)`, parent, child).Scan(&cycle); err != nil {
			return out, err
		}
		if cycle {
			return out, fmt.Errorf("%w：不能形成循环依赖", ErrInvalid)
		}
		err = checkChange(tx.Exec("INSERT INTO task_dependencies VALUES(?,?) ON CONFLICT DO NOTHING", child, parent))
		if err != nil {
			return out, err
		}
	} else {
		err = checkChange(tx.Exec("DELETE FROM task_dependencies WHERE record_id=? AND predecessor_id=?", child, parent))
		if err != nil {
			return out, err
		}
	}
	for _, pair := range [][2]int64{{id, q.Version}, {q.PeerID, q.PeerVersion}} {
		if err = checkChange(tx.Exec("UPDATE task_meta SET version=version+1 WHERE record_id=? AND version=?", pair[0], pair[1])); err != nil {
			return out, err
		}
	}
	if _, err = tx.Exec("UPDATE task_activity SET action='relation' WHERE (record_id,version) IN ((?,?),(?,?))", id, q.Version+1, q.PeerID, q.PeerVersion+1); err != nil {
		return out, err
	}
	_, err = tx.Exec("UPDATE records SET updated=unixepoch() WHERE id IN (?,?)", id, q.PeerID)
	return structureReceipt{id, q.Version + 1}, err
}
