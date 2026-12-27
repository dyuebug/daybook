package tasks

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

type catalogRequest struct {
	Instance  string            `json:"instance"`
	RequestID string            `json:"requestId"`
	Revision  *int64            `json:"revision"`
	Kind      string            `json:"kind"`
	Action    string            `json:"action"`
	ID        int64             `json:"id"`
	Name      string            `json:"name"`
	Color     string            `json:"color"`
	Icon      string            `json:"icon"`
	FolderID  *int64            `json:"folderId"`
	ListID    int64             `json:"listId"`
	IDs       []int64           `json:"ids"`
	Mode      string            `json:"mode"`
	TargetID  int64             `json:"targetId"`
	Criteria  map[string]string `json:"criteria"`
}

type catalogResult struct {
	ID       int64 `json:"id"`
	Revision int64 `json:"revision"`
}

func catalogRevision(db reader) (int64, error) {
	var version int64
	err := db.QueryRow("SELECT coalesce((SELECT value FROM prefs WHERE key='tasks.catalogRevision'),0)").Scan(&version)
	return version, err
}

func bumpCatalog(tx *sql.Tx) error {
	_, err := tx.Exec(`INSERT INTO prefs(key,value) VALUES('tasks.catalogRevision',1)
      ON CONFLICT(key) DO UPDATE SET value=value+1`)
	return err
}

// 首屏先读版本，期间若有并发分类写入，提交时必定需要重新核对。
func catalogExtras(db interface {
	reader
	storage.Queryer
}) (map[string]any, error) {
	version, err := catalogRevision(db)
	if err != nil {
		return nil, err
	}
	folders, err := Folders(db)
	if err != nil {
		return nil, err
	}
	lists, err := Lists(db)
	if err != nil {
		return nil, err
	}
	sections, err := Sections(db)
	if err != nil {
		return nil, err
	}
	tags, err := Tags(db)
	if err != nil {
		return nil, err
	}
	filters, err := savedFilters(db)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"catalogRevision": version, "folders": folders, "lists": lists, "sections": sections, "tags": tags, "filters": filters,
	}, nil
}

func catalogPost(db *sql.DB, w http.ResponseWriter, r *http.Request) (any, error) {
	var c catalogRequest
	if err := webapi.Decode(w, r, &c); err != nil {
		return nil, fmt.Errorf("%w：%s", ErrInvalid, err)
	}
	if c.Instance == "" || !requestKey.MatchString(c.RequestID) || c.Revision == nil || *c.Revision < 0 {
		return nil, ErrInvalid
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	fingerprint := sha256.Sum256(raw)
	return transaction(db, func(tx *sql.Tx) (catalogResult, error) {
		var result catalogResult
		if err := checkInstance(tx, c.Instance); err != nil {
			return result, err
		}
		var seen []byte
		err := tx.QueryRow("SELECT fingerprint,result_id,result_version FROM task_requests WHERE request_id=?", c.RequestID).Scan(&seen, &result.ID, &result.Revision)
		if err == nil {
			if !bytes.Equal(seen, fingerprint[:]) {
				return result, ErrConflict
			}
			return result, nil
		}
		if err != sql.ErrNoRows {
			return result, err
		}
		revision, err := catalogRevision(tx)
		if err != nil {
			return result, err
		}
		if *c.Revision != revision {
			return result, fmt.Errorf("%w：分类已变化，请核对后重试", ErrConflict)
		}
		result.ID, err = c.apply(tx)
		if err != nil {
			return result, err
		}
		if err = bumpCatalog(tx); err != nil {
			return result, err
		}
		result.Revision = revision + 1
		_, err = tx.Exec("INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES(?,?,?,?)", c.RequestID, fingerprint[:], result.ID, result.Revision)
		return result, err
	})
}

func (c catalogRequest) apply(tx *sql.Tx) (int64, error) {
	if c.ID < 0 || c.ListID < 0 || c.TargetID < 0 || c.FolderID != nil && *c.FolderID < 0 {
		return 0, ErrInvalid
	}
	if c.Action == "reorder" {
		return 0, c.reorder(tx)
	}
	if (c.Action == "create") != (c.ID == 0) || c.Kind == "list" && c.ID == InboxID || len(c.IDs) != 0 {
		return 0, ErrInvalid
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Action == "create" || c.Action == "update" {
		if !validText(c.Name, 120) && !(c.Action == "update" && c.Kind == "list" && c.Name == "" && (c.FolderID != nil || c.Color != "" || c.Icon != "")) {
			return 0, fmt.Errorf("%w：请输入 1 至 120 字的名称", ErrInvalid)
		}
		if c.Kind == "list" && c.Name == "收集箱" || c.Color != "" && !colorPattern.MatchString(c.Color) || c.Icon != "" && !iconPattern.MatchString(c.Icon) {
			return 0, ErrInvalid
		}
	}
	if c.Kind == "filter" {
		return c.filter(tx)
	}
	switch c.Action {
	case "create":
		return c.create(tx)
	case "update":
		return c.ID, c.update(tx)
	case "archive", "restore":
		if c.Kind != "list" {
			return 0, ErrInvalid
		}
		if c.Action == "archive" {
			return c.ID, checkChange(tx.Exec("UPDATE task_lists SET archived_at=unixepoch() WHERE id=? AND archived_at IS NULL", c.ID))
		}
		return c.ID, checkChange(tx.Exec("UPDATE task_lists SET archived_at=NULL WHERE id=? AND archived_at IS NOT NULL", c.ID))
	case "delete":
		return c.ID, c.remove(tx)
	default:
		return 0, ErrInvalid
	}
}
