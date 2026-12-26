package knowledge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"unicode"
)

// 保存标题和正文共用同一次调用，同毫秒的两次成功编辑仍独立记录。
// 统计写入失败不能阻断正文提交。能写入覆盖标记时，在趋势上明确提示缺口。
func recordEdit(tx *sql.Tx, n Node) {
	if _, err := tx.Exec("INSERT INTO kb_edit_events(node_id,edited_at) VALUES(?,?)", n.ID, n.UpdatedAt); err != nil {
		_, _ = tx.Exec("UPDATE kb_edit_coverage SET incomplete=1 WHERE id=1")
	}
}

type statsOptions struct {
	part, zone, month   string
	limit, offset, days int
}

func parseStats(q url.Values) (statsOptions, error) {
	f := statsOptions{part: q.Get("part"), zone: q.Get("zone"), month: q.Get("month"), limit: 20, days: 30}
	if f.part == "stale" {
		f.days = 180
	}
	for key, target := range map[string]*int{"limit": &f.limit, "offset": &f.offset, "days": &f.days} {
		if value := q.Get(key); value != "" {
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 {
				return f, errInput
			}
			*target = n
		}
	}
	if f.limit < 1 || f.limit > 100 || f.days < 1 || f.days > 36500 || f.part == "trend" && f.days > 366 || len(f.zone) > 96 {
		return f, errInput
	}
	return f, nil
}

func statsRoute(r *http.Request) (operation, error) {
	f, err := parseStats(r.URL.Query())
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	return func(tx *sql.Tx) (any, error) {
		switch f.part {
		case "", "overview":
			return statsOverview(ctx, tx)
		case "trend":
			return statsTrend(ctx, tx, f, time.Now())
		case "calendar":
			return statsCalendar(ctx, tx, f.month)
		default:
			return statsList(ctx, tx, f)
		}
	}, nil
}

type bodyMetric struct {
	id         string
	revision   int64
	characters int
	digest     [32]byte
}

// 对齐编辑器 /\S/u；U+0085 属于 Go 空白而不是 JS 空白，BOM 则相反。
func countCharacters(body string) int {
	count := 0
	for _, c := range body {
		if c != '\ufeff' && (c == '\u0085' || !unicode.IsSpace(c)) {
			count++
		}
	}
	return count
}

// 不在每次保存时扫描正文。只在用户查看统计时按批补齐缺失或过期的指标。
// 不将正文长期持有在内存里，单批最多处理 200 篇、约 8 MiB，下一批释放给其他请求调度。
func refreshMetrics(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT n.id,n.revision,d.body FROM kb_nodes n
 JOIN kb_books b ON n.book_id=b.id
 CROSS JOIN kb_documents d ON d.node_id=n.id
 WHERE n.kind='document' AND n.deleted_at IS NULL AND b.deleted_at IS NULL
 AND NOT EXISTS (SELECT 1 FROM kb_body_metrics m WHERE m.node_id=n.id AND m.revision=n.revision)
 LIMIT 200`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var batch []bodyMetric
	size := 0
	for rows.Next() {
		var entry bodyMetric
		var body string
		if err = rows.Scan(&entry.id, &entry.revision, &body); err != nil {
			return err
		}
		size += len(body)
		entry.characters = countCharacters(body)
		entry.digest = sha256.Sum256([]byte(body))
		batch = append(batch, entry)
		if size >= 8<<20 {
			break
		}
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if err = rows.Err(); err != nil || len(batch) == 0 {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO kb_body_metrics(node_id,revision,characters,digest)
 VALUES(?,?,?,?) ON CONFLICT(node_id) DO UPDATE SET revision=excluded.revision,
 characters=excluded.characters,digest=excluded.digest`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i := range batch {
		m := &batch[i]
		if _, err = stmt.ExecContext(ctx, m.id, m.revision, m.characters, m.digest[:]); err != nil {
			return err
		}
	}
	return nil
}

const noIncoming = `NOT EXISTS(SELECT 1 FROM kb_document_links l
 JOIN kb_visible_edits a ON a.id=l.source_id WHERE l.target_id=n.id AND l.source_id<>n.id)`
const noOutgoing = `NOT EXISTS(SELECT 1 FROM kb_document_links l
 JOIN kb_visible_edits a ON a.id=l.target_id WHERE l.source_id=n.id AND l.target_id<>n.id)`
const untagged = `NOT EXISTS(SELECT 1 FROM kb_document_tags dt WHERE dt.node_id=n.id)`

type knowledgeTotals struct {
	Books       int64 `json:"books"`
	Documents   int64 `json:"documents"`
	Folders     int64 `json:"folders"`
	Characters  int64 `json:"characters"`
	Tags        int64 `json:"tags"`
	Attachments int64 `json:"attachments"`
	Bytes       int64 `json:"bytes"`
	Links       int64 `json:"links"`
	Notes       int64 `json:"notes"`
	Isolated    int64 `json:"isolated"`
	Untagged    int64 `json:"untagged"`
	Pending     int64 `json:"pending"`
}

func statsOverview(ctx context.Context, tx *sql.Tx) (knowledgeTotals, error) {
	var t knowledgeTotals
	if err := refreshMetrics(ctx, tx); err != nil {
		return t, err
	}
	err := tx.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM kb_books WHERE deleted_at IS NULL),
 count(*),
 (SELECT count(*) FROM kb_nodes f JOIN kb_books b ON b.id=f.book_id
  WHERE f.kind='folder' AND f.deleted_at IS NULL AND b.deleted_at IS NULL),
 coalesce(sum(m.characters),0),
 (SELECT count(*) FROM kb_tags),
 (SELECT count(*) FROM kb_attachments WHERE deleted_at IS NULL),
 (SELECT coalesce(sum(size),0) FROM kb_attachments WHERE deleted_at IS NULL),
 (SELECT count(*) FROM kb_document_links l
  JOIN kb_visible_edits s ON s.id=l.source_id JOIN kb_visible_edits t ON t.id=l.target_id
  WHERE l.source_id<>l.target_id),
 (SELECT count(*) FROM kb_notes WHERE deleted_at IS NULL),
 count(*) FILTER (WHERE `+noIncoming+` AND `+noOutgoing+`),
 count(*) FILTER (WHERE `+untagged+`),
 count(*) FILTER (WHERE m.node_id IS NULL)
 FROM kb_nodes n JOIN kb_books b ON n.book_id=b.id
 LEFT JOIN kb_body_metrics m ON m.node_id=n.id AND m.revision=n.revision
 WHERE n.deleted_at IS NULL AND b.deleted_at IS NULL AND n.kind='document'`).
		Scan(&t.Books, &t.Documents, &t.Folders, &t.Characters, &t.Tags, &t.Attachments, &t.Bytes, &t.Links, &t.Notes, &t.Isolated, &t.Untagged, &t.Pending)
	return t, err
}
