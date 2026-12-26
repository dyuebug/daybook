package knowledge

import (
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
)

var (
	assetPattern = regexp.MustCompile(`assets/[a-f0-9]{32}\.[a-z0-9]+`)
	errProtected = errors.New("附件仍有引用或处于保护期，请刷新清单")
	errRemoved   = errors.New("引用的附件已删除或正在删除，请检查文档中的附件链接")
)

const protection = int64(7 * 24 * time.Hour / time.Millisecond)

// 保守识别规范路径，连代码示例和引用式链接定义也保护，不依赖浏览器提交的关联清单。
func linkAttachments(tx *sql.Tx, node string, revision int64, body string) error {
	return updateRefs(tx, node, revision, body, "d")
}

func updateRefs(tx *sql.Tx, node string, revision int64, body string, kind string) error {
	if kind == "t" {
		if _, err := tx.Exec("DELETE FROM kb_template_attachments WHERE template_id=?", node); err != nil {
			return err
		}
	} else if kind == "n" {
		if _, err := tx.Exec("DELETE FROM kb_note_attachments WHERE note_id=?", node); err != nil {
			return err
		}
	} else if revision == 0 {
		if _, err := tx.Exec("DELETE FROM kb_document_attachments WHERE node_id=?", node); err != nil {
			return err
		}
	}
	if !strings.Contains(body, "assets/") {
		return nil
	}
	positions := attachmentPositions(body)
	if len(positions) == 0 {
		return nil
	}
	data, err := json.Marshal(positions)
	if err != nil {
		return err
	}
	// 单条 INSERT 兼顾重复引用和长文档。未知路径留给普通 Markdown，不影响旧文档保存。
	const refs = ` FROM json_each(?) r JOIN kb_attachments a ON a.path=r.key`
	var deleted bool
	if err = tx.QueryRow(`SELECT EXISTS(
 SELECT 1 FROM json_each(?) r
 LEFT JOIN kb_attachments a ON a.path=r.key
 LEFT JOIN kb_removed_attachments d ON d.path=r.key
 WHERE a.deleted_at IS NOT NULL OR d.path IS NOT NULL)`, string(data)).Scan(&deleted); err != nil {
		return err
	}
	if deleted {
		return errRemoved
	}
	if kind == "t" {
		_, err = tx.Exec("INSERT INTO kb_template_attachments(template_id,attachment_id,lines,created_at) SELECT ?,a.id,r.value,?"+refs, node, time.Now().UnixMilli(), string(data))
	} else if kind == "n" {
		_, err = tx.Exec("INSERT INTO kb_note_attachments(note_id,attachment_id,lines,created_at) SELECT ?,a.id,r.value,?"+refs, node, time.Now().UnixMilli(), string(data))
	} else if revision == 0 {
		_, err = tx.Exec("INSERT INTO kb_document_attachments(node_id,attachment_id,lines,created_at) SELECT ?,a.id,r.value,?"+refs, node, time.Now().UnixMilli(), string(data))
	} else {
		_, err = tx.Exec("INSERT INTO kb_version_attachments(node_id,revision,attachment_id,lines) SELECT ?,?,a.id,r.value"+refs, node, revision, string(data))
	}
	return err
}

func attachmentPositions(body string) map[string][]int {
	positions := map[string][]int{}
	line, offset := 1, 0
	for _, loc := range assetPattern.FindAllStringIndex(body, -1) {
		line += strings.Count(body[offset:loc[0]], "\n")
		offset = loc[1]
		path := body[loc[0]:offset]
		positions[path] = append(positions[path], line)
	}
	return positions
}

type attachmentRef struct {
	Template bool            `json:"template,omitempty"`
	Note     bool            `json:"note,omitempty"`
	ID       string          `json:"id"`
	BookID   string          `json:"bookId"`
	Book     string          `json:"book"`
	Title    string          `json:"title"`
	Revision int64           `json:"revision"`
	Deleted  bool            `json:"deleted"`
	Lines    json.RawMessage `json:"lines"`
}

func attachmentRefs(tx *sql.Tx, id string) ([]attachmentRef, error) {
	rows, err := tx.Query(`WITH refs AS (
 SELECT node_id,0 AS rev,lines FROM kb_document_attachments WHERE attachment_id=?1
 UNION ALL SELECT node_id,revision,lines FROM kb_version_attachments WHERE attachment_id=?1)
 SELECT * FROM (
 SELECT n.id,b.id,b.name,coalesce(v.title,n.title),r.rev,
 n.deleted_at IS NOT NULL OR b.deleted_at IS NOT NULL,r.lines,0
 FROM refs r JOIN kb_nodes n ON n.id=r.node_id JOIN kb_books b ON b.id=n.book_id
 LEFT JOIN kb_versions v ON v.node_id=r.node_id AND v.revision=r.rev
 UNION ALL
 SELECT n.id,'','快速笔记',substr(n.body,1,48),0,n.deleted_at IS NOT NULL,r.lines,1
 FROM kb_note_attachments r JOIN kb_notes n ON n.id=r.note_id WHERE r.attachment_id=?1
 UNION ALL
 SELECT t.id,'','文档模板',t.name,0,0,r.lines,2
 FROM kb_template_attachments r JOIN kb_templates t ON t.id=r.template_id WHERE r.attachment_id=?1)
 ORDER BY rev=0 DESC,id,rev DESC`, id)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row scanner) (attachmentRef, error) {
		var item attachmentRef
		var lines string
		var kind int
		err := row.Scan(&item.ID, &item.BookID, &item.Book, &item.Title, &item.Revision, &item.Deleted, &lines, &kind)
		item.Note, item.Template = kind == 1, kind == 2
		item.Lines = json.RawMessage(lines)
		return item, err
	})
}
