package knowledge

import (
	"crypto/rand"
	"database/sql"
	"net/http"
	"strings"
	"unicode/utf8"
)

type aiSummary struct {
	ID          string `json:"id"`
	Revision    int64  `json:"revision"`
	Content     string `json:"content"`
	Model       string `json:"model"`
	GeneratedAt int64  `json:"generatedAt"`
}

type aiTemplate struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Remove  bool   `json:"remove,omitempty"`
}

type aiDocumentData struct {
	Summary   *aiSummary   `json:"summary"`
	Templates []aiTemplate `json:"templates"`
}

type aiTagSelection struct {
	change
	Names []string
}

// 这些操作只处理用户确认的本地数据，不加载密钥、不调用模型，也不取消正在生成的请求。
func aiDocumentRoute(w http.ResponseWriter, r *http.Request) (operation, error) {
	switch r.Method + " " + r.URL.Path {
	case "GET /api/knowledge/ai/document":
		id := r.URL.Query().Get("id")
		return func(tx *sql.Tx) (any, error) { return readAIDocument(tx, id) }, nil
	case "POST /api/knowledge/ai/summary":
		return post(w, r, saveAISummary)
	case "POST /api/knowledge/ai/template":
		return post(w, r, saveAITemplate)
	case "POST /api/knowledge/ai/tags":
		return post(w, r, applyAITags)
	default:
		return nil, sql.ErrNoRows
	}
}

func readAIDocument(tx *sql.Tx, id string) (aiDocumentData, error) {
	var data aiDocumentData
	n, err := node(tx, id, false)
	if err != nil {
		return data, err
	}
	if n.Kind != "document" {
		return data, errInput
	}
	s := aiSummary{ID: id}
	err = tx.QueryRow("SELECT revision,content,model,generated_at FROM kb_ai_summaries WHERE node_id=?", id).
		Scan(&s.Revision, &s.Content, &s.Model, &s.GeneratedAt)
	if err == nil {
		data.Summary = &s
	} else if err != sql.ErrNoRows {
		return data, err
	}
	rows, err := tx.Query("SELECT id,name,content FROM kb_ai_templates ORDER BY name,id")
	if err != nil {
		return data, err
	}
	data.Templates, err = collect(rows, func(r scanner) (aiTemplate, error) {
		var t aiTemplate
		e := r.Scan(&t.ID, &t.Name, &t.Content)
		return t, e
	})
	return data, err
}

func checkAIDocument(tx *sql.Tx, p change) error {
	n, err := currentNode(tx, p, false)
	if err != nil {
		return err
	}
	if n.Kind != "document" {
		return errInput
	}
	return nil
}

func validAIContent(s string, limit int) bool {
	return len(s) <= limit && strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0)
}

func saveAISummary(tx *sql.Tx, p aiSummary) (aiSummary, error) {
	p.Model = strings.TrimSpace(p.Model)
	if !validAIContent(p.Content, 96<<10) || !validTitle(p.Model) || p.GeneratedAt <= 0 || p.GeneratedAt > 8640000000000000 {
		return aiSummary{}, errInput
	}
	if err := checkAIDocument(tx, change{p.ID, p.Revision}); err != nil {
		return aiSummary{}, err
	}
	_, err := tx.Exec(`INSERT INTO kb_ai_summaries(node_id,revision,content,model,generated_at) VALUES(?,?,?,?,?)
 ON CONFLICT(node_id) DO UPDATE SET revision=excluded.revision,content=excluded.content,
 model=excluded.model,generated_at=excluded.generated_at`, p.ID, p.Revision, p.Content, p.Model, p.GeneratedAt)
	return p, err
}

func saveAITemplate(tx *sql.Tx, p aiTemplate) (any, error) {
	if p.Remove {
		if p.ID == "" {
			return nil, errInput
		}
		return true, changed(tx.Exec("DELETE FROM kb_ai_templates WHERE id=?", p.ID))
	}
	p.Name = strings.TrimSpace(p.Name)
	if !validTitle(p.Name) || utf8.RuneCountInString(p.Name) > 80 || !validAIContent(p.Content, 16<<10) {
		return nil, errInput
	}
	if p.ID != "" {
		return p, changed(tx.Exec("UPDATE kb_ai_templates SET name=?,content=? WHERE id=?", p.Name, p.Content, p.ID))
	}
	var count int
	if err := tx.QueryRow("SELECT count(*) FROM kb_ai_templates").Scan(&count); err != nil {
		return nil, err
	}
	if count >= 100 {
		return nil, aiError(400, "AI_LIMIT", "最多保存 100 个自定义指令")
	}
	p.ID = rand.Text()
	_, err := tx.Exec("INSERT INTO kb_ai_templates(id,name,content) VALUES(?,?,?)", p.ID, p.Name, p.Content)
	return p, err
}

func applyAITags(tx *sql.Tx, p aiTagSelection) (bool, error) {
	if len(p.Names) == 0 || len(p.Names) > 20 {
		return false, errInput
	}
	if err := checkAIDocument(tx, p.change); err != nil {
		return false, err
	}
	for _, name := range p.Names {
		if err := assignTagByName(tx, p.ID, name, ""); err != nil {
			return false, err
		}
	}
	return true, nil
}
