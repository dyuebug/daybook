package knowledge

import (
	"database/sql"
	"time"
)

const (
	maxSnapshots     = 50
	snapshotInterval = int64(5 * time.Minute / time.Millisecond)
)

type versionInfo struct {
	Revision  int64  `json:"revision"`
	Title     string `json:"title"`
	CreatedAt int64  `json:"createdAt"`
	Reason    string `json:"reason"`
}

type storedVersion struct {
	versionInfo
	Body string `json:"body"`
}

type restoreVersionInput struct {
	change
	scope
	Version int64
}

func history(tx *sql.Tx, id string) ([]versionInfo, error) {
	n, err := node(tx, id, false)
	if err != nil {
		return nil, err
	}
	if n.Kind != "document" {
		return nil, sql.ErrNoRows
	}
	rows, err := tx.Query(`SELECT revision,title,created_at,reason FROM kb_versions
		WHERE node_id=? ORDER BY revision DESC`, id)
	if err != nil {
		return nil, err
	}
	return collect(rows, func(row scanner) (versionInfo, error) {
		var v versionInfo
		err := row.Scan(&v.Revision, &v.Title, &v.CreatedAt, &v.Reason)
		return v, err
	})
}

func version(tx *sql.Tx, id string, revision int64) (storedVersion, error) {
	if id == "" || revision < 1 {
		return storedVersion{}, errInput
	}
	var v storedVersion
	err := tx.QueryRow(`SELECT v.revision,v.title,v.created_at,v.reason,v.body FROM kb_versions v
		JOIN kb_nodes n ON n.id=v.node_id JOIN kb_books b ON b.id=n.book_id
		WHERE v.node_id=? AND v.revision=? AND n.deleted_at IS NULL AND b.deleted_at IS NULL`,
		id, revision).Scan(&v.Revision, &v.Title, &v.CreatedAt, &v.Reason, &v.Body)
	return v, err
}

// 首次修改备份原文；主动覆盖、重命名或恢复之前，保留尚未形成快照的自动保存。
func preserveCurrent(tx *sql.Tx, d Document, reason string) (int64, error) {
	var revision, last int64
	err := tx.QueryRow(`SELECT revision,created_at FROM kb_versions
		WHERE node_id=? ORDER BY revision DESC LIMIT 1`, d.ID).Scan(&revision, &last)
	if err == sql.ErrNoRows {
		return d.UpdatedAt, snapshot(tx, d, "initial")
	}
	if err != nil || revision == d.Revision {
		return last, err
	}
	if reason == "auto" && time.Now().UnixMilli()-d.UpdatedAt < snapshotInterval {
		return last, nil
	}
	// 两次编辑相隔较长时，也保留上次会话结束时尚未进入快照的内容。
	before := "before_save"
	if reason == "restore" {
		before = "before_restore"
	}
	return last, snapshot(tx, d, before)
}

func snapshot(tx *sql.Tx, d Document, reason string) error {
	// 自动保存后又改回最近快照或只发生移动时，不重复存相同的标题和正文。
	if reason == "auto" || reason == "before_save" {
		var same bool
		err := tx.QueryRow(`SELECT title=? AND body=? FROM kb_versions
			WHERE node_id=? ORDER BY revision DESC LIMIT 1`, d.Title, d.Body, d.ID).Scan(&same)
		if err != nil || same {
			return err
		}
	}
	_, err := tx.Exec(`INSERT INTO kb_versions(node_id,revision,created_at,reason,title,body)
		VALUES(?,?,?,?,?,?)`, d.ID, d.Revision, d.UpdatedAt, reason, d.Title, d.Body)
	if err != nil {
		return err
	}
	if err = linkAttachments(tx, d.ID, d.Revision, d.Body); err != nil {
		return err
	}
	_, err = tx.Exec(`DELETE FROM kb_versions WHERE node_id=?1 AND revision < (
		SELECT revision FROM kb_versions WHERE node_id=?1 ORDER BY revision DESC LIMIT 1 OFFSET ?2
	)`, d.ID, maxSnapshots-1)
	return err
}

func restoreVersion(tx *sql.Tx, p restoreVersionInput) (Document, error) {
	d, err := document(tx, p.ID)
	if err != nil {
		return Document{}, err
	}
	if err = p.checkScope(d.scope); err != nil {
		return Document{}, err
	}
	if err = p.check(d.Revision); err != nil {
		return Document{}, err
	}
	// 先取出目标内容，避免保存恢复前快照时裁剪到最旧的目标版本。
	v, err := version(tx, p.ID, p.Version)
	if err != nil {
		return Document{}, err
	}
	return writeDocument(tx, d, v.Title, v.Body, "restore")
}
