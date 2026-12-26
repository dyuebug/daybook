package knowledge

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"daybook/backend/internal/webapi"
)

var integrityLock sync.Mutex

type integrityIssue struct {
	Level   string `json:"level"`
	Code    string `json:"code"`
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Message string `json:"message"`
}

type integrityReport struct {
	Nodes         int              `json:"nodes"`
	Documents     int              `json:"documents"`
	Attachments   int              `json:"attachments"`
	Files         int              `json:"files"`
	PendingSearch int              `json:"pendingSearch"`
	PendingLinks  int              `json:"pendingLinks"`
	FTSAvailable  bool             `json:"ftsAvailable"`
	Checksum      bool             `json:"checksum"`
	Errors        int              `json:"errors"`
	Warnings      int              `json:"warnings"`
	Items         []integrityIssue `json:"items"`
	Truncated     bool             `json:"truncated"`
	ElapsedMS     int64            `json:"elapsedMs"`
}

const integrityLimit = 100

var integrityID = regexp.MustCompile("^[A-Za-z0-9_-]{1,128}$")

// 故障库中的 ID 也不可信。仅返回标准标识和固定提示，不返回 SQL、路径、标题或正文。
func (p *integrityReport) add(level, code, kind, id, message string) {
	if !integrityID.MatchString(id) {
		id = ""
	}
	if level == "error" {
		p.Errors++
	} else {
		p.Warnings++
	}
	item := integrityIssue{level, code, kind, id, message}
	if len(p.Items) < integrityLimit {
		p.Items = append(p.Items, item)
		return
	}
	p.Truncated = true
	if level == "error" && p.Errors <= integrityLimit {
		for i := len(p.Items) - 1; i >= 0; i-- {
			if p.Items[i].Level == "warning" {
				p.Items[i] = item
				return
			}
		}
	}
}

func integrityHTTP(db *sql.DB, dir string, local bool, w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !local {
		webapi.Fail(w, 403, "仅本机可检查知识库数据")
		return
	}
	if !integrityLock.TryLock() {
		webapi.Fail(w, 409, "已有一致性检查正在运行，请稍后重试")
		return
	}
	defer integrityLock.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	p, err := checkIntegrity(ctx, db, dir, r.URL.Query().Get("checksum") == "1")
	switch {
	case r.Context().Err() != nil:
		return
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		webapi.Fail(w, 504, "一致性检查超时，请稍后重试")
	case err != nil:
		replyError(w, err)
	default:
		webapi.Reply(w, p)
	}
}

// 仅用业务连接确定当前主库位置。独立只读连接读取 WAL 快照，避免完整扫描卡住业务唯一连接。
// 每次检查关闭专用池，不更改全局连接配置，也不把线上库当作 immutable 打开。
func integrityReader(ctx context.Context, db *sql.DB) (*sql.DB, error) {
	var file string
	if err := db.QueryRowContext(ctx, "SELECT file FROM pragma_database_list WHERE name='main'").Scan(&file); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(file) {
		return nil, errInput
	}
	path := filepath.ToSlash(file)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(1500)&_pragma=foreign_keys(1)"}
	ro, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	ro.SetMaxOpenConns(1)
	return ro, nil
}

func checkIntegrity(ctx context.Context, db *sql.DB, dir string, checksum bool) (integrityReport, error) {
	start := time.Now()
	p := integrityReport{Items: []integrityIssue{}, Checksum: checksum}
	ro, err := integrityReader(ctx, db)
	if err != nil {
		return p, err
	}
	defer ro.Close()
	tx, err := ro.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	if err = p.checkNodes(ctx, tx); err != nil {
		return p, err
	}
	if err = p.checkIndexes(ctx, tx); err != nil {
		return p, err
	}
	assets, err := p.readAssets(ctx, tx)
	if err != nil {
		return p, err
	}
	if err = p.checkReferences(ctx, tx, assets); err != nil {
		return p, err
	}
	// 先结束数据库快照再遍历磁盘，避免文件哈希阻止 WAL 回收。
	if err = tx.Rollback(); err != nil {
		return p, err
	}
	if err = p.checkFiles(ctx, dir, assets); err != nil {
		return p, err
	}
	p.ElapsedMS = time.Since(start).Milliseconds()
	return p, nil
}

func (p *integrityReport) checkNodes(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT n.id,coalesce(n.parent_id,''),
 b.id IS NULL,p.id IS NULL OR p.kind<>'folder' OR p.book_id<>n.book_id,
 (n.kind='document')<>(d.node_id IS NOT NULL),
 (p.deleted_at IS NOT NULL AND n.deleted_at IS NULL)
 OR (n.deleted_at IS NULL)<>(n.delete_batch IS NULL)
 OR (n.deleted_at IS NULL)<>(r.node_id IS NULL)
 OR (n.delete_batch IS NOT NULL AND n.delete_batch<>n.id AND
   (p.delete_batch IS NOT n.delete_batch OR p.deleted_at IS NOT n.deleted_at))
 FROM kb_nodes n LEFT JOIN kb_books b ON b.id=n.book_id
 LEFT JOIN kb_nodes p ON p.id=n.parent_id LEFT JOIN kb_documents d ON d.node_id=n.id
 LEFT JOIN kb_recycle_paths r ON r.node_id=n.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	parents := map[string]string{}
	for rows.Next() {
		var id, parent string
		var bookGone, badParent, bodyMismatch, trashMismatch bool
		if err = rows.Scan(&id, &parent, &bookGone, &badParent, &bodyMismatch, &trashMismatch); err != nil {
			return err
		}
		parents[id] = parent
		if bookGone {
			p.add("error", "missing_book", "node", id, "节点所属知识库不存在")
		}
		if parent != "" && badParent {
			p.add("error", "invalid_parent", "node", id, "父目录缺失、类型异常或跨库")
		}
		if bodyMismatch {
			p.add("error", "document_mismatch", "node", id, "节点类型和文档正文记录不一致")
		}
		if trashMismatch {
			p.add("error", "recycle_mismatch", "node", id, "软删除状态、回收路径或删除批次不一致")
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	p.Nodes = len(parents)
	// 沿父链迭代，访问过的节点缓存深度。损坏数据即使形成任意长的环也不会递归溢出。
	depths := map[string]int{}
	var path []string
	for id := range parents {
		path = path[:0]
		cur := id
		for cur != "" && depths[cur] == 0 {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			parent, ok := parents[cur]
			if !ok {
				break
			}
			depths[cur] = -1
			path = append(path, cur)
			cur = parent
		}
		depth := depths[cur]
		if depth == -1 {
			p.add("error", "cycle", "node", cur, "目录父链存在循环")
			depth = -2
		}
		// 环及其后代没有可定义的层级，不能再据路径长度误报超深目录。
		if depth == -2 {
			for _, node := range path {
				depths[node] = -2
			}
			continue
		}
		for i := len(path) - 1; i >= 0; i-- {
			depth++
			depths[path[i]] = depth
			if depth > maxDepth {
				p.add("error", "depth", "node", path[i], "目录层级超过限制")
			}
		}
	}
	return ctx.Err()
}
