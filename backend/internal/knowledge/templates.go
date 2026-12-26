package knowledge

import (
	"crypto/rand"
	"database/sql"
	"strings"
	"time"
)

type documentTemplate struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Body     string `json:"body"`
	Builtin  bool   `json:"builtin"`
	Favorite bool   `json:"favorite"`
	Revision int64  `json:"revision"`
}

type templateInput struct {
	change
	Name, Category string
	Body           *string
}

type templateFavorite struct {
	ID      string
	Enabled *bool
}

func isBuiltinTemplate(id string) bool {
	for _, item := range builtinTemplates {
		if id == item.ID {
			return true
		}
	}
	return false
}

func listTemplates(tx *sql.Tx) (any, error) {
	rows, err := tx.Query("SELECT template_id FROM kb_template_favorites")
	if err != nil {
		return nil, err
	}
	favorites := map[string]bool{}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		favorites[id] = true
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query("SELECT id,name,category,body,revision FROM kb_templates ORDER BY updated_at DESC,id")
	if err != nil {
		return nil, err
	}
	custom, err := collect(rows, func(row scanner) (documentTemplate, error) {
		var t documentTemplate
		err := row.Scan(&t.ID, &t.Name, &t.Category, &t.Body, &t.Revision)
		return t, err
	})
	if err != nil {
		return nil, err
	}
	// 内置模板跨请求共享，收藏只设置在本次返回的副本上。
	items := make([]documentTemplate, 0, len(builtinTemplates)+len(custom))
	items = append(items, builtinTemplates...)
	items = append(items, custom...)
	for i := range items {
		items[i].Favorite = favorites[items[i].ID]
	}
	return items, nil
}

func saveTemplate(tx *sql.Tx, p templateInput) (documentTemplate, error) {
	t := documentTemplate{ID: p.ID, Name: strings.TrimSpace(p.Name), Category: strings.TrimSpace(p.Category), Revision: p.Revision}
	if !validTitle(t.Name) || !validTitle(t.Category) || p.Body == nil || strings.HasPrefix(t.ID, "builtin-") {
		return documentTemplate{}, errInput
	}
	t.Body = *p.Body
	if err := validateBody(t.Body); err != nil {
		return documentTemplate{}, err
	}
	now := time.Now().UnixMilli()
	if t.ID == "" {
		if t.Revision != 0 {
			return documentTemplate{}, errInput
		}
		t.ID = rand.Text()
		_, err := tx.Exec("INSERT INTO kb_templates(id,name,category,body,created_at,updated_at) VALUES(?,?,?,?,?,?)", t.ID, t.Name, t.Category, t.Body, now, now)
		if err != nil {
			return documentTemplate{}, err
		}
	} else {
		if t.Revision < 1 {
			return documentTemplate{}, errInput
		}
		err := changed(tx.Exec(`UPDATE kb_templates SET name=?,category=?,body=?,updated_at=?,revision=revision+1
 WHERE id=? AND revision=?`, t.Name, t.Category, t.Body, now, t.ID, t.Revision))
		if err != nil {
			return documentTemplate{}, err
		}
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM kb_template_favorites WHERE template_id=?)", t.ID).Scan(&t.Favorite); err != nil {
			return documentTemplate{}, err
		}
	}
	t.Revision++
	return t, updateRefs(tx, t.ID, 0, t.Body, "t")
}

func deleteTemplate(tx *sql.Tx, p change) (bool, error) {
	if p.ID == "" || p.Revision < 1 || strings.HasPrefix(p.ID, "builtin-") {
		return false, errInput
	}
	err := changed(tx.Exec("DELETE FROM kb_templates WHERE id=? AND revision=?", p.ID, p.Revision))
	return err == nil, err
}

func favoriteTemplate(tx *sql.Tx, p templateFavorite) (bool, error) {
	if p.ID == "" || p.Enabled == nil {
		return false, errInput
	}
	if !isBuiltinTemplate(p.ID) {
		var found int
		if err := tx.QueryRow("SELECT 1 FROM kb_templates WHERE id=?", p.ID).Scan(&found); err != nil {
			return false, err
		}
	}
	query := "DELETE FROM kb_template_favorites WHERE template_id=?"
	if *p.Enabled {
		query = "INSERT INTO kb_template_favorites(template_id) VALUES(?) ON CONFLICT DO NOTHING"
	}
	_, err := tx.Exec(query, p.ID)
	return err == nil, err
}

// 收藏同时指向程序内置和数据库中的模板，恢复时补全这部分外键校验。
func validateTemplates(db *sql.DB) error {
	rows, err := db.Query(`SELECT template_id FROM kb_template_favorites f
 LEFT JOIN kb_templates t ON t.id=f.template_id WHERE t.id IS NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) != nil || !isBuiltinTemplate(id) {
			return errArchive
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows, err = db.Query("SELECT name,category FROM kb_templates")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name, category string
		if rows.Scan(&name, &category) != nil || !validTitle(strings.TrimSpace(name)) || !validTitle(strings.TrimSpace(category)) {
			return errArchive
		}
	}
	return rows.Err()
}
