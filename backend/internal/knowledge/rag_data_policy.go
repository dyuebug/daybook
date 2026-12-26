package knowledge

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
)

type ragBookPolicy struct {
	BookID   string   `json:"bookId"`
	Name     string   `json:"name"`
	Mode     string   `json:"mode"`
	ModelIDs []string `json:"modelIds"`
}

type ragPolicyInput struct {
	BookID   string
	Mode     string
	ModelIDs []string
	Revision int64
}

// 地址、协议、模型或配置 ID 任一变化，原授权即不能用于新的发送目标。
func ragDestination(m aiProfile) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(m.ID+"\x00"+m.Provider+"\x00"+m.BaseURL+"\x00"+m.Model)))
}

// 未配置时仅允许本机模型。授权判断在检索前完成，不依赖浏览器提供的模型或白名单。
func allowedRAGBooks(tx *sql.Tx, model aiProfile) ([]string, error) {
	rows, err := tx.Query(`SELECT b.id FROM kb_books b
 LEFT JOIN kb_ai_book_policies p ON p.book_id=b.id
 WHERE b.deleted_at IS NULL AND (
  (? AND COALESCE(p.mode,'local') IN ('local','selected')) OR
  (p.mode='selected' AND EXISTS(SELECT 1 FROM kb_ai_book_grants g
    WHERE g.book_id=b.id AND g.model_id=? AND g.destination=?)))
 ORDER BY b.sort_order,b.id`, model.local(), model.ID, ragDestination(model))
	if err != nil {
		return nil, err
	}
	return collect(rows, func(r scanner) (string, error) {
		var id string
		err := r.Scan(&id)
		return id, err
	})
}

func listRAGPolicies(tx *sql.Tx) ([]ragBookPolicy, error) {
	settings, err := loadAI(tx)
	if err != nil {
		return nil, err
	}
	destinations := map[string]string{}
	for _, m := range settings.Models {
		if !m.local() {
			destinations[m.ID] = ragDestination(m)
		}
	}
	rows, err := tx.Query(`SELECT b.id,b.name,COALESCE(p.mode,'local'),
 COALESCE(g.model_id,''),COALESCE(g.destination,'')
 FROM kb_books b LEFT JOIN kb_ai_book_policies p ON b.id=p.book_id
 LEFT JOIN kb_ai_book_grants g ON p.mode='selected' AND p.book_id=g.book_id
 WHERE b.deleted_at IS NULL ORDER BY b.sort_order,b.id,g.model_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	policies := []ragBookPolicy{}
	for rows.Next() {
		var p ragBookPolicy
		var id, dest string
		if err = rows.Scan(&p.BookID, &p.Name, &p.Mode, &id, &dest); err != nil {
			return nil, err
		}
		if len(policies) == 0 || policies[len(policies)-1].BookID != p.BookID {
			p.ModelIDs = []string{}
			policies = append(policies, p)
		}
		if id != "" && destinations[id] == dest {
			row := &policies[len(policies)-1]
			row.ModelIDs = append(row.ModelIDs, id)
		}
	}
	return policies, rows.Err()
}

func saveRAGPolicy(tx *sql.Tx, p ragPolicyInput) (bool, error) {
	if _, err := book(tx, p.BookID, false); err != nil {
		return false, err
	}
	switch p.Mode {
	case "deny", "local":
		if len(p.ModelIDs) != 0 {
			return false, errInput
		}
	case "selected":
		if len(p.ModelIDs) == 0 || len(p.ModelIDs) > 32 {
			return false, errInput
		}
	default:
		return false, errInput
	}
	if _, err := tx.Exec(`INSERT INTO kb_ai_book_policies(book_id,mode) VALUES(?,?)
 ON CONFLICT(book_id) DO UPDATE SET mode=excluded.mode`, p.BookID, p.Mode); err != nil {
		return false, err
	}
	if _, err := tx.Exec("DELETE FROM kb_ai_book_grants WHERE book_id=?", p.BookID); err != nil {
		return false, err
	}
	if p.Mode != "selected" {
		return true, nil
	}
	settings, err := loadAI(tx)
	if err != nil {
		return false, err
	}
	if p.Revision != settings.Revision {
		return false, errAIChanged
	}
	for _, id := range p.ModelIDs {
		i := settings.index(id)
		if i < 0 || settings.Models[i].local() || !settings.Models[i].valid() {
			return false, errInput
		}
		_, err = tx.Exec(`INSERT INTO kb_ai_book_grants(book_id,model_id,destination)
 VALUES(?,?,?) ON CONFLICT DO NOTHING`, p.BookID, id, ragDestination(settings.Models[i]))
		if err != nil {
			return false, err
		}
	}
	return true, nil
}
