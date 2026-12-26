package knowledge

import (
	"database/sql"
	"net/http"

	"daybook/backend/internal/storage"
)

func discoveryRoute(w http.ResponseWriter, r *http.Request) (operation, error) {
	q := r.URL.Query()
	switch r.Method + " " + r.URL.Path {
	case "GET /api/knowledge/tags":
		return func(tx *sql.Tx) (any, error) { return tags(tx, q.Get("q"), q.Get("documentId")) }, nil
	case "POST /api/knowledge/tags/save":
		return post(w, r, saveTag)
	case "POST /api/knowledge/tags/set":
		return post(w, r, setTag)
	case "POST /api/knowledge/tags/delete":
		return post(w, r, removeTag(false))
	case "POST /api/knowledge/tags/merge":
		return post(w, r, removeTag(true))
	case "GET /api/knowledge/search":
		return func(tx *sql.Tx) (any, error) { return search(tx, q) }, nil
	case "POST /api/knowledge/search/rebuild":
		return post(w, r, func(tx *sql.Tx, _ struct{}) (map[string]string, error) {
			ok, err := storage.SyncKnowledgeSearch(tx, true)
			engine := "fallback"
			if ok {
				engine = "trigram"
			}
			return map[string]string{"engine": engine}, err
		})
	}
	return personalRoute(w, r)
}
