package tasks

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"daybook/backend/internal/webapi"
)

// 数字 0 代表无优先级，不能将 JSON 中的 null 静默解码为 0。
type importantLevels []int

func (levels *importantLevels) UnmarshalJSON(raw []byte) error {
	var values []*int
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	if values == nil || len(values) > len(priorities) {
		return ErrInvalid
	}
	result := make(importantLevels, len(values))
	for i, value := range values {
		if value == nil {
			return ErrInvalid
		}
		result[i] = *value
	}
	*levels = result
	return nil
}

// 规则整体替换，区分明确选择 false、0 与客户端漏交字段。
type matrixRules struct {
	Important      importantLevels `json:"important"`
	UrgentDays     int             `json:"urgentDays"`
	IncludeUndated *bool           `json:"includeUndated"`
	IncludeDone    *bool           `json:"includeDone"`
	ListID         *int64          `json:"listId"`
	TagID          *int64          `json:"tagId"`
}

type layoutData struct {
	Version int64              `json:"version"`
	Rules   matrixRules        `json:"rules"`
	Orders  map[string][]int64 `json:"orders"`
}

type layoutResponse struct {
	Instance string `json:"instance"`
	layoutData
}

type layoutRequest struct {
	Instance  string       `json:"instance"`
	RequestID string       `json:"requestId"`
	Version   *int64       `json:"version"`
	Rules     *matrixRules `json:"rules"`
	Mode      string       `json:"mode"`
	Items     []taskRef    `json:"items"`
}

func readLayout(tx *sql.Tx, expected string) (layoutResponse, error) {
	var out layoutResponse
	var raw string
	err := tx.QueryRow(`SELECT (SELECT value FROM prefs WHERE key='tasks.instance'),
		coalesce((SELECT value FROM prefs WHERE key='tasks.layout'),'')`).Scan(&out.Instance, &raw)
	if err != nil {
		return out, err
	}
	if expected != "" && expected != out.Instance {
		return out, fmt.Errorf("%w：数据实例已切换，请重新加载", ErrConflict)
	}
	if raw != "" {
		err = json.Unmarshal([]byte(raw), &out.layoutData)
		return out, err
	}
	on := true
	out.Rules = matrixRules{Important: []int{2, 3}, UrgentDays: 1, IncludeUndated: &on,
		IncludeDone: new(bool), ListID: new(int64), TagID: new(int64)}
	out.Orders = map[string][]int64{"status": {}, "priority": {}, "section": {}, "matrix": {}}
	return out, nil
}

func layoutHTTP(db *sql.DB, w http.ResponseWriter, r *http.Request) (any, error) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(q) != 0 && (len(q) != 1 || len(q["instance"]) != 1 || q.Get("instance") == "") {
			return nil, ErrInvalid
		}
		return transaction(db, func(tx *sql.Tx) (layoutResponse, error) {
			return readLayout(tx, q.Get("instance"))
		})
	}
	if r.Method != http.MethodPost {
		return nil, ErrNotFound
	}
	var req layoutRequest
	if err := webapi.Decode(w, r, &req); err != nil {
		return nil, fmt.Errorf("%w：%s", ErrInvalid, err)
	}
	if req.Instance == "" || !requestKey.MatchString(req.RequestID) || req.Version == nil || *req.Version < 0 {
		return nil, ErrInvalid
	}
	return transaction(db, req.save)
}

func (req layoutRequest) save(tx *sql.Tx) (layoutResponse, error) {
	out, err := readLayout(tx, req.Instance)
	if err != nil {
		return out, err
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(raw)
	var seen []byte
	var version int64
	err = tx.QueryRow("SELECT fingerprint,result_version FROM task_requests WHERE request_id=?", req.RequestID).Scan(&seen, &version)
	if err == nil {
		if !bytes.Equal(seen, sum[:]) || version != out.Version {
			return out, ErrConflict
		}
		return out, nil
	}
	if err != sql.ErrNoRows {
		return out, err
	}
	if *req.Version != out.Version {
		return out, fmt.Errorf("%w：视图设置或排序已变化，请刷新后重试", ErrConflict)
	}
	if req.Rules != nil {
		if req.Mode != "" || req.Items != nil {
			return out, ErrInvalid
		}
		if err = req.Rules.validate(tx); err != nil {
			return out, err
		}
		out.Rules = *req.Rules
	} else {
		order, ok := out.Orders[req.Mode]
		if !ok {
			return out, ErrInvalid
		}
		out.Orders[req.Mode], err = req.reorder(tx, order)
		if err != nil {
			return out, err
		}
	}
	out.Version++
	raw, err = json.Marshal(out.layoutData)
	if err != nil {
		return out, err
	}
	if _, err = tx.Exec(`INSERT INTO prefs(key,value) VALUES('tasks.layout',?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(raw)); err != nil {
		return out, err
	}
	_, err = tx.Exec("INSERT INTO task_requests(request_id,fingerprint,result_id,result_version) VALUES(?,?,0,?)", req.RequestID, sum[:], out.Version)
	return out, err
}

func (r matrixRules) validate(tx *sql.Tx) error {
	if r.Important == nil || r.UrgentDays < 1 || r.UrgentDays > 365 || r.IncludeUndated == nil ||
		r.IncludeDone == nil || r.ListID == nil || r.TagID == nil || *r.ListID < 0 || *r.TagID < 0 {
		return ErrInvalid
	}
	var seen [len(priorities)]bool
	for _, p := range r.Important {
		if p < 0 || p >= len(seen) || seen[p] {
			return ErrInvalid
		}
		seen[p] = true
	}
	var valid bool
	err := tx.QueryRow(`SELECT (?1=0 OR EXISTS(SELECT 1 FROM task_lists WHERE id=?1 AND archived_at IS NULL))
		AND (?2=0 OR EXISTS(SELECT 1 FROM task_tags WHERE id=?2))`, *r.ListID, *r.TagID).Scan(&valid)
	if err == nil && !valid {
		return fmt.Errorf("%w：清单或标签已失效，请重新选择", ErrInvalid)
	}
	return err
}

func (req layoutRequest) reorder(tx *sql.Tx, previous []int64) ([]int64, error) {
	b := batchRequest{Action: "reorder", Instance: req.Instance, RequestID: req.RequestID, Items: req.Items}
	if len(req.Items) < 2 || b.validate() != nil {
		return nil, ErrInvalid
	}
	ids, err := b.checkTargets(tx)
	if err != nil {
		return nil, err
	}
	// 保留原有槽位，剔除永久删除的 ID。未排过序的新任务沿用列表默认顺序，
	// 包括本次筛选隐藏的任务，避免清除筛选后它们被挤到末尾。
	order, err := relatedIDs(tx, `SELECT record_id FROM (
		SELECT m.record_id,0 AS fresh,j.key AS pos FROM json_each(?1) j
		CROSS JOIN task_meta m ON m.record_id=j.value
		UNION ALL
		SELECT record_id,1,sort_order FROM task_meta WHERE deleted_at IS NULL AND archived_at IS NULL
		AND record_id NOT IN (SELECT value FROM json_each(?1))
	) ORDER BY fresh,pos,record_id`, previous)
	if err != nil {
		return nil, err
	}
	selected := make(map[int64]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	next := 0
	for i, id := range order {
		if selected[id] {
			if next >= len(ids) {
				return nil, ErrConflict
			}
			order[i] = ids[next]
			next++
		}
	}
	if next != len(ids) {
		return nil, ErrConflict
	}
	return order, nil
}
