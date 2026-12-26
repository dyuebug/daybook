package knowledge

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode"
)

type ragSessionInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	UpdatedAt int64  `json:"updatedAt"`
}

type ragSession struct {
	ragSessionInfo
	Messages []RAGTurn `json:"messages"`
}

type ragSessionInput struct {
	ID, Name string
	Remove   bool
}

func ragDataRoute(w http.ResponseWriter, r *http.Request) (operation, error) {
	switch r.Method + " " + r.URL.Path {
	case "GET /api/knowledge/ai/sessions":
		return listRAGSessions, nil
	case "GET /api/knowledge/ai/session":
		id := r.URL.Query().Get("id")
		return func(tx *sql.Tx) (any, error) { return readRAGSession(tx, id) }, nil
	case "POST /api/knowledge/ai/session":
		return post(w, r, saveRAGSession)
	case "GET /api/knowledge/ai/policies":
		return func(tx *sql.Tx) (any, error) { return listRAGPolicies(tx) }, nil
	case "POST /api/knowledge/ai/policy":
		return post(w, r, saveRAGPolicy)
	default:
		return nil, sql.ErrNoRows
	}
}

func listRAGSessions(tx *sql.Tx) (any, error) {
	rows, err := tx.Query("SELECT id,name,updated_at FROM kb_ai_sessions ORDER BY updated_at DESC,id")
	if err != nil {
		return nil, err
	}
	return collect(rows, func(r scanner) (ragSessionInfo, error) {
		var s ragSessionInfo
		err := r.Scan(&s.ID, &s.Name, &s.UpdatedAt)
		return s, err
	})
}

func saveRAGSession(tx *sql.Tx, p ragSessionInput) (any, error) {
	if p.Remove {
		if p.ID == "" {
			return nil, errInput
		}
		return true, changed(tx.Exec("DELETE FROM kb_ai_sessions WHERE id=?", p.ID))
	}
	s := ragSessionInfo{ID: p.ID, Name: strings.TrimSpace(p.Name), UpdatedAt: time.Now().UnixMilli()}
	if !validTitle(s.Name) {
		return nil, errInput
	}
	if s.ID != "" {
		return s, changed(tx.Exec("UPDATE kb_ai_sessions SET name=?,updated_at=? WHERE id=?", s.Name, s.UpdatedAt, s.ID))
	}
	s.ID = rand.Text()
	_, err := tx.Exec("INSERT INTO kb_ai_sessions(id,name,updated_at) VALUES(?,?,?)", s.ID, s.Name, s.UpdatedAt)
	return s, err
}

func validRAGTurn(t RAGTurn) bool {
	if t.CreatedAt <= 0 || !validAIContent(t.Question, 8192) || !validAIContent(t.Answer, 7<<20) ||
		t.Model == "" || (t.Mode != "strict" && t.Mode != "mixed") || len(t.Sources) > 0 {
		return false
	}
	switch t.Scope.Kind {
	case "document", "folder", "book", "books", "tags", "all":
		return true
	default:
		return false
	}
}

// 只有完整生成且用户要求保留时才调用。问题、回答和编号片段共用调用方事务。
func saveRAGTurn(tx *sql.Tx, sessionID string, t RAGTurn) (string, error) {
	if t.CreatedAt == 0 {
		t.CreatedAt = time.Now().UnixMilli()
	}
	sources := t.Sources
	t.Sources = nil
	if !validRAGTurn(t) {
		return "", errInput
	}
	if sessionID == "" {
		name := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return ' '
			}
			return r
		}, t.Question)
		runes := []rune(strings.TrimSpace(name))
		name = string(runes[:min(len(runes), 40)])
		if name == "" {
			name = "新会话"
		}
		item, err := saveRAGSession(tx, ragSessionInput{Name: name})
		if err != nil {
			return "", err
		}
		sessionID = item.(ragSessionInfo).ID
	} else if err := changed(tx.Exec("UPDATE kb_ai_sessions SET updated_at=? WHERE id=?", time.Now().UnixMilli(), sessionID)); err != nil {
		// 在模型生成时被删除的会话不能重新出现。
		return "", err
	}
	raw, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	var messageID int64
	if err = tx.QueryRow("INSERT INTO kb_ai_messages(session_id,turn) VALUES(?,?) RETURNING id", sessionID, string(raw)).Scan(&messageID); err != nil {
		return "", err
	}
	for i, s := range sources {
		if !validRAGSource(s) {
			return "", errInput
		}
		_, err = tx.Exec(`INSERT INTO kb_ai_message_sources
 (message_id,number,chunk_id,node_id,book_id,book_name,title,section,excerpt,revision,updated_at,ordinal)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, messageID, i+1, s.ChunkID, s.DocumentID, s.BookID, s.BookName, s.Title, s.Section, s.Text, s.Revision, s.UpdatedAt, s.Ordinal)
		if err != nil {
			return "", err
		}
	}
	return sessionID, nil
}

func readRAGSession(tx *sql.Tx, id string) (ragSession, error) {
	s := ragSession{Messages: []RAGTurn{}}
	err := tx.QueryRow("SELECT id,name,updated_at FROM kb_ai_sessions WHERE id=?", id).Scan(&s.ID, &s.Name, &s.UpdatedAt)
	if err != nil {
		return s, err
	}
	rows, err := tx.Query("SELECT id,turn FROM kb_ai_messages WHERE session_id=? ORDER BY id", id)
	if err != nil {
		return s, err
	}
	index := map[int64]int{}
	s.Messages, err = collect(rows, func(r scanner) (RAGTurn, error) {
		var t RAGTurn
		var messageID int64
		var data []byte
		if e := r.Scan(&messageID, &data); e != nil {
			return t, e
		}
		if e := json.Unmarshal(data, &t); e != nil {
			return t, e
		}
		t.Sources = []RAGSource{}
		index[messageID] = len(index)
		return t, nil
	})
	if err != nil {
		return s, err
	}

	// 只比对现存版本，不以当前正文替换历史证据；分两次查询避免逐条取来源或重复加载长回答。
	rows, err = tx.Query(`SELECT s.message_id,s.chunk_id,s.node_id,s.book_id,s.book_name,s.title,s.section,s.excerpt,s.revision,s.updated_at,s.ordinal,
 n.id IS NULL OR n.deleted_at IS NOT NULL OR n.book_id<>s.book_id OR n.revision<>s.revision OR n.title<>s.title
 OR b.id IS NULL OR b.deleted_at IS NOT NULL OR b.name<>s.book_name
 FROM kb_ai_messages m JOIN kb_ai_message_sources s ON s.message_id=m.id
 LEFT JOIN kb_nodes n ON n.id=s.node_id LEFT JOIN kb_books b ON b.id=s.book_id
 WHERE m.session_id=? ORDER BY s.message_id,s.number`, id)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var messageID int64
		var src RAGSource
		if err = rows.Scan(&messageID, &src.ChunkID, &src.DocumentID, &src.BookID, &src.BookName, &src.Title, &src.Section, &src.Text, &src.Revision, &src.UpdatedAt, &src.Ordinal, &src.Stale); err != nil {
			return s, err
		}
		msg := &s.Messages[index[messageID]]
		msg.Sources = append(msg.Sources, src)
	}
	return s, rows.Err()
}

func validRAGSource(s RAGSource) bool {
	return validAIContent(s.DocumentID, 128) && validAIContent(s.BookID, 128) &&
		validAIContent(s.Text, 1<<20) && s.ChunkID == ragChunkID(s)
}

// 恢复时历史原文可能已删除，使用片段自身的文档、版本、位置及内容重新计算校验值。
func validateRAGHistory(db *sql.DB) error {
	if err := validateRAGMessages(db); err != nil {
		return err
	}
	rows, err := db.Query("SELECT chunk_id,node_id,book_id,excerpt,revision,ordinal FROM kb_ai_message_sources")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var s RAGSource
		if rows.Scan(&s.ChunkID, &s.DocumentID, &s.BookID, &s.Text, &s.Revision, &s.Ordinal) != nil || !validRAGSource(s) {
			return errArchive
		}
	}
	return rows.Err()
}

func validateRAGMessages(db *sql.DB) error {
	rows, err := db.Query("SELECT turn FROM kb_ai_messages")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var turn RAGTurn
		if rows.Scan(&raw) != nil || json.Unmarshal(raw, &turn) != nil || !validRAGTurn(turn) {
			return errArchive
		}
	}
	return rows.Err()
}
