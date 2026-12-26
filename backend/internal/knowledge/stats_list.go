package knowledge

import (
	"context"
	"database/sql"
	"time"
)

// 不返回正文、正文摘要或内容摘要值。失效链接使用保存时记录的原文与字节偏移供核对。
type statsItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	BookID    string `json:"bookId,omitempty"`
	Book      string `json:"book,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
	Revision  int64  `json:"revision,omitempty"`
	Count     int64  `json:"count"`
	Archived  bool   `json:"archived"`
	Raw       string `json:"raw,omitempty"`
	Line      int    `json:"line,omitempty"`
	Offset    int    `json:"offset"`
	Size      int64  `json:"size,omitempty"`
	MIME      string `json:"mime,omitempty"`
	Group     string `json:"group,omitempty"`
}
type statsPage struct {
	Items   []statsItem `json:"items"`
	More    bool        `json:"more"`
	Pending int64       `json:"pending,omitempty"`
}

const statsDocuments = ` FROM kb_nodes n JOIN kb_books b ON n.book_id=b.id JOIN kb_document_edits e ON e.node_id=n.id `
const visibleStatsDocuments = ` n.deleted_at IS NULL AND b.deleted_at IS NULL AND n.kind='document' `
const currentMetrics = ` JOIN kb_body_metrics m ON m.node_id=n.id AND m.revision=n.revision `
const statsDocFields = ` SELECT n.id,n.title,n.book_id,b.name,n.revision,e.edited_at,`

// 动态片段仅从固定分支选取。按编辑时间而非移动时间组织近期与长期未更新列表。
func statsSQL(f statsOptions) (string, []any, error) {
	const base = statsDocFields + `0` + statsDocuments + `WHERE ` + visibleStatsDocuments
	const recent = ` ORDER BY e.edited_at DESC,n.id`
	switch f.part {
	case "recent":
		return base + recent, nil, nil
	case "stale":
		cutoff := time.Now().UnixMilli() - int64(f.days)*86400000
		return base + ` AND e.edited_at<=? ORDER BY e.edited_at,n.id`, []any{cutoff}, nil
	case "untagged":
		return base + ` AND ` + untagged + recent, nil, nil
	case "unreferenced":
		return base + ` AND ` + noIncoming + recent, nil, nil
	case "isolated":
		return base + ` AND ` + noIncoming + ` AND ` + noOutgoing + recent, nil, nil
	case "blank":
		return statsDocFields + `0` + statsDocuments + currentMetrics + ` WHERE ` + visibleStatsDocuments + ` AND m.characters=0` + recent, nil, nil
	case "sameTitle":
		return `WITH duplicates AS (SELECT n.title,count(*) AS copies FROM kb_nodes n
   JOIN kb_books b ON b.id=n.book_id WHERE ` + visibleStatsDocuments + ` GROUP BY n.title HAVING count(*)>1)
  ` + statsDocFields + `g.copies` + statsDocuments + ` JOIN duplicates g ON n.title=g.title
  WHERE ` + visibleStatsDocuments + ` ORDER BY n.title,b.name,n.id`, nil, nil
	case "sameBody":
		return `WITH duplicates AS (SELECT m.digest,count(*) AS copies,min(n.id) AS group_id FROM kb_nodes n
   JOIN kb_books b ON b.id=n.book_id ` + currentMetrics + ` WHERE ` + visibleStatsDocuments + ` AND m.characters>0
   GROUP BY m.digest HAVING count(*)>1)
  ` + statsDocFields + `g.copies,g.group_id` + statsDocuments + currentMetrics + ` JOIN duplicates g ON m.digest=g.digest
  WHERE ` + visibleStatsDocuments + ` AND m.characters>0 ORDER BY m.digest,n.title,n.id`, nil, nil
	case "broken":
		return statsDocFields + `0,l.raw,l.line,l.byte_offset` + statsDocuments + ` JOIN kb_document_links l ON l.source_id=n.id
  LEFT JOIN kb_visible_edits t ON t.id=l.target_id WHERE ` + visibleStatsDocuments + ` AND t.id IS NULL
  ORDER BY e.edited_at DESC,n.id,l.byte_offset`, nil, nil
	case "cited":
		return statsDocFields + `count(*) AS refs` + statsDocuments + ` JOIN kb_document_links l ON l.target_id=n.id
  JOIN kb_visible_edits s ON s.id=l.source_id WHERE ` + visibleStatsDocuments + ` AND l.source_id<>n.id
  GROUP BY n.id ORDER BY refs DESC,n.id`, nil, nil
	case "books", "archived":
		filter := ""
		if f.part == "archived" {
			filter = " AND a.book_id IS NOT NULL"
		}
		return `SELECT b.id,b.name,b.id,b.name,b.revision,b.updated_at,count(n.id) AS docs,a.book_id IS NOT NULL
  FROM kb_books b LEFT JOIN kb_book_archives a ON a.book_id=b.id
  LEFT JOIN kb_nodes n ON n.book_id=b.id AND n.kind='document' AND n.deleted_at IS NULL
  WHERE b.deleted_at IS NULL` + filter + ` GROUP BY b.id ORDER BY docs DESC,b.sort_order,b.id`, nil, nil
	case "tags":
		return `SELECT t.id,t.name,'','',0,t.updated_at,count(v.id) AS docs
  FROM kb_tags t JOIN kb_document_tags dt ON dt.tag_id=t.id
  JOIN kb_visible_edits v ON v.id=dt.node_id GROUP BY t.id ORDER BY docs DESC,t.name,t.id`, nil, nil
	case "attachments":
		return `SELECT a.id,a.name,'','',0,a.updated_at,0,a.size,a.mime
  FROM kb_attachments a WHERE a.deleted_at IS NULL AND ` + orphan + ` ORDER BY a.size DESC,a.id`, nil, nil
	default:
		return "", nil, errInput
	}
}

func statsList(ctx context.Context, tx *sql.Tx, f statsOptions) (statsPage, error) {
	var page statsPage
	query, args, err := statsSQL(f)
	if err != nil {
		return page, err
	}
	// 没有先打开概览也可直接使用整理清单。未计算完时不将部分重复组误报为完整结果。
	if f.part == "blank" || f.part == "sameBody" {
		if err = refreshMetrics(ctx, tx); err != nil {
			return page, err
		}
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM kb_nodes n JOIN kb_books b ON n.book_id=b.id WHERE `+
			visibleStatsDocuments+` AND NOT EXISTS(SELECT 1 FROM kb_body_metrics m WHERE m.node_id=n.id AND m.revision=n.revision)`).Scan(&page.Pending)
		if err != nil || page.Pending > 0 {
			page.Items = []statsItem{}
			return page, err
		}
	}
	rows, err := tx.QueryContext(ctx, query+" LIMIT ? OFFSET ?", append(args, f.limit+1, f.offset)...)
	if err != nil {
		return page, err
	}
	items, err := collect(rows, func(row scanner) (statsItem, error) {
		var s statsItem
		values := []any{&s.ID, &s.Title, &s.BookID, &s.Book, &s.Revision, &s.UpdatedAt, &s.Count}
		switch f.part {
		case "broken":
			values = append(values, &s.Raw, &s.Line, &s.Offset)
		case "books", "archived":
			values = append(values, &s.Archived)
		case "attachments":
			values = append(values, &s.Size, &s.MIME)
		case "sameBody":
			values = append(values, &s.Group)
		}
		err := row.Scan(values...)
		return s, err
	})
	page.Items = items[:min(len(items), f.limit)]
	page.More = len(items) > f.limit
	return page, err
}
