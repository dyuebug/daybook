package knowledge

import (
	"database/sql"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

const orphan = `NOT EXISTS(SELECT 1 FROM kb_document_attachments WHERE attachment_id=a.id)
 AND NOT EXISTS(SELECT 1 FROM kb_note_attachments WHERE attachment_id=a.id)
 AND NOT EXISTS(SELECT 1 FROM kb_template_attachments WHERE attachment_id=a.id)
 AND NOT EXISTS(SELECT 1 FROM kb_version_attachments WHERE attachment_id=a.id)`

const attachmentColumns = `a.id,a.name,a.ext,a.mime,a.size,a.width,a.height,a.path,a.created_at,a.updated_at,
 a.deleted_at IS NOT NULL,(` + orphan + `),a.sha256`

type attachment struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Ext       string `json:"ext"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	SHA256    string `json:"-"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Path      string `json:"path"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
	Pending   bool   `json:"pending"`
	Orphan    bool   `json:"orphan"`
	Eligible  bool   `json:"eligible"`
	Until     int64  `json:"until"`
}

func scanAttachment(row scanner) (attachment, error) {
	var a attachment
	err := row.Scan(&a.ID, &a.Name, &a.Ext, &a.Mime, &a.Size, &a.Width, &a.Height, &a.Path, &a.CreatedAt, &a.UpdatedAt, &a.Pending, &a.Orphan, &a.SHA256)
	a.Until = a.UpdatedAt + protection
	a.Eligible = a.Orphan && (a.Pending || a.Until <= time.Now().UnixMilli())
	return a, err
}

func listAttachments(tx *sql.Tx, q url.Values) (any, error) {
	var total, images, size, unused, count int64
	err := tx.QueryRow(`SELECT count(*),count(*) FILTER (WHERE width>0),coalesce(sum(size),0),
 count(*) FILTER (WHERE `+orphan+`) FROM kb_attachments a`).Scan(&total, &images, &size, &unused)
	if err != nil {
		return nil, err
	}
	offset, err := strconv.Atoi(q.Get("offset"))
	if q.Get("offset") != "" && (err != nil || offset < 0) {
		return nil, errInput
	}
	order := map[string]string{"": "created_at DESC", "oldest": "created_at", "largest": "size DESC", "smallest": "size"}[q.Get("sort")]
	if order == "" || len(q.Get("q")) > 1024 {
		return nil, errInput
	}
	filter := " FROM kb_attachments a WHERE instr(lower(name),lower(?))>0"
	args := []any{strings.TrimSpace(q.Get("q"))}
	switch q.Get("type") {
	case "":
	case "images":
		filter += " AND width>0"
	case "files":
		filter += " AND width=0"
	case "unused":
		filter += " AND " + orphan
	case "eligible":
		filter += " AND (deleted_at IS NOT NULL OR updated_at<=?) AND " + orphan
		args = append(args, time.Now().UnixMilli()-protection)
	default:
		if fileTypes[q.Get("type")] == "" {
			return nil, errInput
		}
		filter += " AND ext=?"
		args = append(args, q.Get("type"))
	}
	if err = tx.QueryRow("SELECT count(*)"+filter, args...).Scan(&count); err != nil {
		return nil, err
	}
	rows, err := tx.Query("SELECT "+attachmentColumns+filter+" ORDER BY "+order+",id LIMIT 20 OFFSET ?", append(args, offset)...)
	if err != nil {
		return nil, err
	}
	files, err := collect(rows, scanAttachment)
	return map[string]any{"total": total, "images": images, "bytes": size, "unused": unused, "count": count, "items": files}, err
}

type removal struct {
	IDs     []string
	Confirm bool
}

// 整批先复核并提交删除标记。未完成的操作可在重启后用同一入口继续。
func markRemoval(tx *sql.Tx, p removal) ([]attachment, error) {
	if !p.Confirm || len(p.IDs) == 0 || len(p.IDs) > 20 {
		return nil, errInput
	}
	files := make([]attachment, 0, len(p.IDs))
	seen := make(map[string]bool, len(p.IDs))
	for _, id := range p.IDs {
		if seen[id] {
			return nil, errInput
		}
		seen[id] = true
		item, err := scanAttachment(tx.QueryRow("SELECT "+attachmentColumns+" FROM kb_attachments a WHERE id=?", id))
		if err != nil {
			return nil, err
		}
		if !item.Eligible {
			return nil, errProtected
		}
		if !safeFile(item) {
			return nil, errInput
		}
		if _, err = tx.Exec("UPDATE kb_attachments SET deleted_at=? WHERE id=?", time.Now().UnixMilli(), id); err != nil {
			return nil, err
		}
		files = append(files, item)
	}
	return files, nil
}

func safeFile(a attachment) bool {
	return fileTypes[a.Ext] != "" && assetPattern.FindString(a.Path) == a.Path && a.Path == "assets/"+a.ID+"."+a.Ext
}

func finishRemoval(db *sql.DB, dir string, files []attachment) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, a := range files {
		if err = root.Remove(a.ID + "." + a.Ext); err != nil && !os.IsNotExist(err) {
			return err
		}
		if _, err = db.Exec("DELETE FROM kb_attachments WHERE id=? AND deleted_at IS NOT NULL", a.ID); err != nil {
			return err
		}
	}
	return nil
}
