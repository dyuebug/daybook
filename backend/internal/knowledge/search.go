package knowledge

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"daybook/backend/internal/storage"
)

type searchItem struct {
	ID        string          `json:"id"`
	Kind      string          `json:"kind"`
	Title     string          `json:"title"`
	Book      string          `json:"book"`
	BookID    string          `json:"bookId"`
	Path      string          `json:"path"`
	Summary   string          `json:"summary"`
	UpdatedAt int64           `json:"updatedAt"`
	Day       string          `json:"day,omitempty"`
	Tags      json.RawMessage `json:"tags"`
}
type searchPage struct {
	Items  []searchItem `json:"items"`
	More   bool         `json:"more"`
	Engine string       `json:"engine"`
}
type filters struct {
	text, scope, book, sort string
	tags                    []string
	daily                   bool
	from, to, offset        int64
}

func parseSearch(q url.Values) (filters, error) {
	f := filters{text: strings.TrimSpace(q.Get("q")), scope: q.Get("scope"), book: q.Get("bookId"), sort: q.Get("sort"), tags: []string{}}
	if f.scope == "" {
		f.scope = "all"
	}
	if f.scope == "daily" {
		f.daily = true
		f.scope = "all"
	}
	if (f.scope != "all" && f.scope != "title" && f.scope != "body") || (f.sort != "" && f.sort != "recent" && f.sort != "relevance") || utf8.RuneCountInString(f.text) > 200 || strings.ContainsRune(f.text, 0) || !utf8.ValidString(f.text) {
		return f, errInput
	}
	for key, target := range map[string]*int64{"from": &f.from, "to": &f.to, "offset": &f.offset} {
		if value := q.Get(key); value != "" {
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil || n < 0 {
				return f, errInput
			}
			*target = n
		}
	}
	if f.to > 0 && f.from >= f.to {
		return f, errInput
	}
	seen := map[string]bool{}
	for _, id := range strings.Split(q.Get("tags"), ",") {
		if id == "" || seen[id] {
			continue
		}
		if len(id) > 128 || len(f.tags) >= 64 {
			return f, errInput
		}
		f.tags = append(f.tags, id)
		seen[id] = true
	}
	return f, nil
}

func search(tx *sql.Tx, q url.Values) (searchPage, error) {
	f, err := parseSearch(q)
	if err != nil {
		return searchPage{}, err
	}
	if utf8.RuneCountInString(f.text) < 3 {
		return f.run(tx, "literal")
	}
	ok, err := storage.EnsureKnowledgeSearch(tx, false)
	if err != nil {
		return searchPage{}, err
	}
	if ok {
		if result, err := f.run(tx, "trigram"); err == nil {
			return result, nil
		}
	}
	// 缺少模块、索引异常或驱动不支持当前 tokenizer 时仍返回一致的可见结果。
	return f.run(tx, "fallback")
}

const titleHit = `instr(lower(n.title),lower(?1))>0`

// 所有用户输入都作为参数。FTS 的查询语法独立于 SQL，双引号按短语规则再转义一次。
func (f filters) candidates(engine string) (string, []any) {
	tags, _ := json.Marshal(f.tags)
	args := []any{f.text, f.book, string(tags), f.from, f.to, f.offset}
	if f.text == "" {
		return "", args
	}
	if engine == "trigram" {
		literal := "\"" + strings.ReplaceAll(f.text, "\"", "\"\"") + "\""
		if f.scope != "all" {
			literal = f.scope + " : " + literal
		}
		return `SELECT r.node_id,-bm25(kb_document_fts,8.0,1.0) AS score
    FROM kb_document_fts JOIN kb_search_rows r ON r.seq=kb_document_fts.rowid WHERE kb_document_fts MATCH ?7`, append(args, literal)
	}
	// 中文短词没有大小写，避免为每篇文档转换整段正文。
	bodyHit := `instr(lower(d.body),lower(?1))>0`
	if strings.IndexFunc(f.text, func(r rune) bool { return !unicode.Is(unicode.Han, r) }) == -1 {
		bodyHit = `instr(d.body,?1)>0`
	}
	condition := map[string]string{"all": titleHit + " OR " + bodyHit, "title": titleHit, "body": bodyHit}[f.scope]
	return `SELECT d.node_id,0 AS score FROM kb_documents d JOIN kb_nodes n ON n.id=d.node_id WHERE ` + condition, args
}

func (f filters) query(engine string) (string, []any) {
	base, args := f.candidates(engine)
	// 同一份文档可同时命中标题、正文、书名和标签。先合并候选，再做多标签交集及分页。
	extras, entities := "", ""
	if f.scope == "all" && f.text != "" {
		extras = ` UNION ALL
   SELECT n.id,1 FROM kb_books b CROSS JOIN kb_nodes n ON n.book_id=b.id WHERE instr(lower(b.name),lower(?1))>0
   UNION ALL
   SELECT dt.node_id,3 FROM kb_tags t CROSS JOIN kb_document_tags dt ON dt.tag_id=t.id WHERE instr(lower(t.name),lower(?1))>0`
		extras += ` UNION ALL SELECT node_id,4 FROM kb_daily_notes WHERE instr(day,?1)>0`
		if !f.daily && len(f.tags) == 0 && f.book == "" && f.from == 0 && f.to == 0 {
			entities = ` UNION ALL
    SELECT id,'book',name,name,id,updated_at,6 FROM kb_books WHERE deleted_at IS NULL AND instr(lower(name),lower(?1))>0
    UNION ALL
    SELECT id,'tag',name,'','',updated_at,5 FROM kb_tags WHERE instr(lower(name),lower(?1))>0`
		}
	}
	dailyFilter := ""
	if f.daily {
		dailyFilter = " AND EXISTS (SELECT 1 FROM kb_daily_notes dn WHERE dn.node_id=n.id)"
	} else if f.book == "" && f.scope != "title" {
		noteMatch := `instr(lower(x.body),lower(?1))>0`
		if f.scope == "all" {
			noteMatch += ` OR EXISTS (SELECT 1 FROM kb_note_tags nt JOIN kb_tags t ON t.id=nt.tag_id
             WHERE nt.note_id=x.id AND instr(lower(t.name),lower(?1))>0)`
		}
		entities += ` UNION ALL
		 SELECT x.id,'note',substr(trim(x.body),1,44),'快速笔记','',x.updated_at,0
		 FROM kb_notes x WHERE x.deleted_at IS NULL AND x.updated_at>=?4 AND (?5=0 OR x.updated_at<?5)
		 AND (?1='' OR ` + noteMatch + `)
		 AND NOT EXISTS (SELECT 1 FROM json_each(?3) wanted WHERE NOT EXISTS (
		 SELECT 1 FROM kb_note_tags nt WHERE nt.note_id=x.id AND nt.tag_id=wanted.value))`
	}
	order := "p.score DESC, p.updated DESC, p.kind, p.id"
	if f.sort == "recent" {
		order = "p.updated DESC, p.kind, p.id"
	}
	bonus := "0"
	if f.text != "" && f.scope != "body" {
		bonus = `CASE WHEN lower(n.title)=lower(?1) THEN 100 WHEN ` + titleHit + ` THEN 30 ELSE 0 END`
	}
	condition := ` WHERE n.deleted_at IS NULL AND b.deleted_at IS NULL ` + dailyFilter + `
   AND (?2='' OR b.id=?2) AND e.edited_at>=?4 AND (?5=0 OR e.edited_at<?5)`
	if len(f.tags) > 0 {
		condition += ` AND NOT EXISTS (SELECT 1 FROM json_each(?3) wanted WHERE NOT EXISTS (
    SELECT 1 FROM kb_document_tags dt WHERE dt.node_id=n.id AND dt.tag_id=wanted.value))`
	}
	var hits, docs string
	if f.text == "" {
		// 无关键词时所有分数相同。按时间索引取前 offset+21 篇，再与笔记合并分页。
		docs = `SELECT * FROM (SELECT n.id,'document',n.title,b.name,b.id,e.edited_at,0
   FROM kb_document_edits e CROSS JOIN kb_nodes n ON n.id=e.node_id
   CROSS JOIN kb_books b ON b.id=n.book_id` + condition + `
   ORDER BY e.edited_at DESC,e.node_id LIMIT CAST(?6+21 AS INTEGER))`
	} else {
		hits = `hits(node_id,score) AS MATERIALIZED (` + base + extras + `),
 matches AS (SELECT node_id,max(score) score FROM hits GROUP BY node_id),`
		docs = `SELECT n.id,'document',n.title,b.name,b.id,e.edited_at,m.score+` + bonus + `
   FROM matches m JOIN kb_nodes n ON n.id=m.node_id
   JOIN kb_books b ON b.id=n.book_id JOIN kb_document_edits e ON e.node_id=n.id` + condition
	}
	// 内容摘要只读取当前页，位置按 SQLite 字符偏移计算，避免切断 UTF-8。
	query := `WITH RECURSIVE ` + hits + `
 results(id,kind,title,book,book_id,updated,score) AS (
   ` + docs + entities + `
 ), page AS MATERIALIZED (SELECT * FROM results p ORDER BY ` + order + ` LIMIT 21 OFFSET ?6),
 parents(doc,parent,path,depth) AS (
  SELECT p.id,n.parent_id,'',0 FROM page p JOIN kb_nodes n ON n.id=p.id WHERE p.kind='document'
  UNION ALL SELECT a.doc,n.parent_id,n.title||CASE WHEN a.path='' THEN '' ELSE ' / '||a.path END,a.depth+1
   FROM parents a JOIN kb_nodes n ON n.id=a.parent WHERE a.depth<64
 )
 SELECT p.id,p.kind,p.title,p.book,p.book_id,p.updated,coalesce(dn.day,''),
   coalesce((SELECT path FROM parents WHERE doc=p.id ORDER BY depth DESC LIMIT 1),''),
   coalesce(substr(coalesce(d.body,x.body),CASE WHEN ?1='' THEN 1 ELSE max(1,instr(lower(coalesce(d.body,x.body)),lower(?1))-48) END,260),''),
   (SELECT json_group_array(json_object('id',t.id,'name',t.name,'color',t.color) ORDER BY t.normalized)
     FROM (SELECT tag_id FROM kb_document_tags WHERE node_id=p.id AND p.kind='document'
       UNION ALL SELECT tag_id FROM kb_note_tags WHERE note_id=p.id AND p.kind='note') dt JOIN kb_tags t ON t.id=dt.tag_id)
 FROM page p LEFT JOIN kb_documents d ON p.kind='document' AND d.node_id=p.id
 LEFT JOIN kb_daily_notes dn ON dn.node_id=d.node_id
 LEFT JOIN kb_notes x ON p.kind='note' AND x.id=p.id
 ORDER BY ` + order
	return query, args
}

func (f filters) run(tx *sql.Tx, engine string) (searchPage, error) {
	query, args := f.query(engine)
	rows, err := tx.Query(query, args...)
	if err != nil {
		return searchPage{}, err
	}
	items, err := collect(rows, func(r scanner) (searchItem, error) {
		var s searchItem
		var labels string
		err := r.Scan(&s.ID, &s.Kind, &s.Title, &s.Book, &s.BookID, &s.UpdatedAt, &s.Day, &s.Path, &s.Summary, &labels)
		s.Tags = json.RawMessage(labels)
		return s, err
	})
	if err != nil {
		return searchPage{}, err
	}
	more := len(items) > 20
	if more {
		items = items[:20]
	}
	return searchPage{items, more, engine}, nil
}
