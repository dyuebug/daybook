package knowledge

import (
	"database/sql"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"daybook/backend/internal/storage"
)

// 语义检索实现也必须先应用 allowed 与 scope 的交集，不允许模型决定候选集。
type Retriever interface {
	Retrieve(tx *sql.Tx, question string, scope RAGScope, allowed []string, budget int) ([]RAGSource, error)
}

type KeywordRetriever struct{}

var ragWords = regexp.MustCompile("[\\p{Han}]+|[\\p{L}\\p{N}][a-zA-Z0-9_+.#-]*")
var ragNoise = regexp.MustCompile("请问|请帮我|请告诉我|帮我|告诉我|我想知道|为什么|是什么|怎么样|怎么|怎样|如何|有哪些|哪些|什么|多少|几个|哪里|哪个|是否|能否|关于|分别|以及|一下|可以|需要|有关|相关|的|了|吗|呢|和|与|在|是|有|请")
var ragStop = map[string]bool{"what": true, "which": true, "where": true, "how": true, "why": true, "the": true,
	"is": true, "are": true, "this": true, "do": true, "does": true, "can": true, "you": true, "i": true, "to": true,
	"and": true, "about": true, "in": true, "of": true, "for": true, "my": true, "a": true}

func ragTerms(question string) []string {
	terms := []string{}
	seen := map[string]bool{}
	add := func(term string) {
		if term != "" && !seen[term] && !ragStop[term] && len(terms) < 20 {
			seen[term] = true
			terms = append(terms, term)
		}
	}
	words := ragWords.FindAllString(ragNoise.ReplaceAllString(strings.ToLower(question), " "), 64)
	for _, word := range words {
		word = strings.TrimRight(word, ".-")
		n := utf8.RuneCountInString(word)
		if n <= 64 && (n >= 2 || len(words) == 1 || word == "c" || word == "r") {
			add(word)
		}
	}
	// 复用双链的中文双字特征，同时保留完整短语，优先匹配连续词组。
	for _, word := range words {
		first, _ := utf8.DecodeRuneInString(word)
		if unicode.Is(unicode.Han, first) && utf8.RuneCountInString(word) > 2 {
			for _, k := range titleKeys(word) {
				add(k)
			}
		}
	}
	return terms
}

func ragScopeSQL(scope RAGScope, allowed []string) (string, []any, error) {
	branch, filter := "", ""
	args := []any{ragJSON(allowed)}
	switch scope.Kind {
	case "document":
		filter = "AND v.id=?"
		args = append(args, scope.DocumentID)
	case "book", "folder":
		if scope.Kind == "folder" && scope.FolderID != "" {
			branch = "branch(id) AS (" +
				"SELECT id FROM kb_nodes WHERE id=? AND kind='folder' AND book_id=? AND deleted_at IS NULL " +
				"UNION SELECT n.id FROM kb_nodes n JOIN branch p ON n.parent_id=p.id WHERE n.kind='folder' AND n.deleted_at IS NULL AND n.book_id=?), "
			args = []any{scope.FolderID, scope.BookID, scope.BookID, ragJSON(allowed)}
			filter = "AND n.parent_id IN (SELECT id FROM branch) "
		}
		filter += "AND v.book_id=?"
		args = append(args, scope.BookID)
	case "books":
		filter = "AND v.book_id IN (SELECT value FROM json_each(?))"
		args = append(args, ragJSON(scope.BookIDs))
	case "tags":
		filter = "AND v.id IN (SELECT node_id FROM kb_document_tags WHERE tag_id IN (SELECT value FROM json_each(?)))"
		args = append(args, ragJSON(scope.TagIDs))
	case "all":
	default:
		return "", nil, errInput
	}
	return "WITH RECURSIVE " + branch + `eligible AS MATERIALIZED (
 SELECT v.id,v.book_id,v.book,v.title,n.revision,v.edited_at
 FROM kb_visible_edits v JOIN kb_nodes n ON v.id=n.id
 WHERE v.book_id IN (SELECT value FROM json_each(?)) ` + filter + ")", args, nil
}

type ragMatch struct {
	source RAGSource
	score  int
}

func ragScore(text string, terms []string) int {
	text = strings.ToLower(text)
	score := 0
	for _, term := range terms {
		if strings.Contains(text, term) {
			score += min(8, utf8.RuneCountInString(term))
		}
	}
	return score
}

// 索引只用于召回。候选关联、标签、可见性及最终正文全部来自同一事务的当前版本。
func ragCandidates(tx *sql.Tx, scope RAGScope, allowed, terms []string, indexed bool) (*sql.Rows, error) {
	prefix, args, err := ragScopeSQL(scope, allowed)
	if err != nil {
		return nil, err
	}
	phrases, literals := []string{}, []string{}
	for _, term := range terms {
		if indexed && utf8.RuneCountInString(term) >= 3 {
			phrases = append(phrases, `"`+strings.ReplaceAll(term, `"`, `""`)+`"`)
		} else {
			literals = append(literals, term)
		}
	}
	prefix += `, words AS (SELECT value AS word FROM json_each(?)), hits(id,weight) AS (
 SELECT e.id,3*min(length(word),8) FROM eligible e CROSS JOIN words WHERE instr(lower(e.title),word)>0
 UNION ALL
 SELECT e.id,2*min(length(word),8) FROM eligible e JOIN kb_document_tags dt ON e.id=dt.node_id JOIN kb_tags t ON t.id=dt.tag_id
 CROSS JOIN words WHERE instr(t.normalized,word)>0`
	args = append(args, ragJSON(terms))
	if len(phrases) > 0 {
		prefix += ` UNION ALL
 SELECT e.id,min(length(p.value)-2,8) FROM json_each(?) p CROSS JOIN kb_document_fts
 JOIN kb_search_rows r ON r.seq=kb_document_fts.rowid
 JOIN eligible e ON e.id=r.node_id WHERE kb_document_fts MATCH p.value`
		args = append(args, ragJSON(phrases))
	}
	if len(literals) > 0 {
		prefix += ` UNION ALL
 SELECT e.id,min(length(w.value),8) FROM eligible e JOIN kb_documents d ON d.node_id=e.id
 CROSS JOIN json_each(?) w
 WHERE instr(CASE WHEN w.value=upper(w.value) THEN d.body ELSE lower(d.body) END,w.value)>0`
		args = append(args, ragJSON(literals))
	}
	stmt := prefix + `), best AS MATERIALIZED (
 SELECT e.*,sum(h.weight) AS weight FROM hits h JOIN eligible e ON e.id=h.id
 GROUP BY e.id ORDER BY weight DESC,e.edited_at DESC,e.id LIMIT 32)
 SELECT b.id,b.book_id,b.book,b.title,b.revision,b.edited_at,d.body,
 coalesce((SELECT group_concat(t.name,' ') FROM kb_document_tags dt JOIN kb_tags t ON t.id=dt.tag_id WHERE dt.node_id=b.id),''),
 EXISTS(SELECT 1 FROM kb_document_links l JOIN best a ON l.source_id=a.id
 WHERE l.target_id=b.id AND a.id!=b.id),
 EXISTS(SELECT 1 FROM kb_document_links l JOIN best a ON l.target_id=a.id
 WHERE l.source_id=b.id AND a.id!=b.id)
 FROM best b JOIN kb_documents d ON d.node_id=b.id`
	return tx.Query(stmt, args...)
}

func rankRAG(rows *sql.Rows, terms []string, budget int) ([]ragMatch, error) {
	defer rows.Close()
	var candidates []ragMatch
	for rows.Next() {
		var doc RAGSource
		var body, tags string
		var incoming, outgoing int
		err := rows.Scan(&doc.DocumentID, &doc.BookID, &doc.BookName, &doc.Title, &doc.Revision, &doc.UpdatedAt, &body, &tags, &incoming, &outgoing)
		if err != nil {
			return nil, err
		}
		meta := ragScore(doc.Title, terms)*4 + ragScore(tags, terms)*2
		best := []ragMatch{}
		var fallback ragMatch
		walkRAGChunks(doc, body, budget, func(s RAGSource) {
			bodyScore := ragScore(s.Text, terms) * 2
			sectionScore := ragScore(s.Section, terms) * 3
			score := meta + sectionScore + bodyScore + incoming*2 + outgoing
			// 仅章节、标题或标签命中时保留一个候补；正文有直接命中就不附带其他段落。
			if bodyScore == 0 {
				if (meta > 0 || sectionScore > 0) && score > fallback.score {
					fallback = ragMatch{s, score}
				}
				return
			}
			if len(best) >= 5 && score <= best[4].score {
				return
			}
			best = append(best, ragMatch{s, score})
			sort.SliceStable(best, func(i, j int) bool { return best[i].score > best[j].score })
			best = best[:min(len(best), 5)]
		})
		if len(best) == 0 && fallback.score > 0 {
			best = append(best, fallback)
		}
		for _, hit := range best {
			hit.source.Text = strings.Clone(hit.source.Text)
			candidates = append(candidates, hit)
		}
	}
	return candidates, rows.Err()
}

func ragSimilar(left, right string) bool {
	if left == right {
		return true
	}
	if len(left) < 100 || len(right) < 100 || min(len(left), len(right))*10 < max(len(left), len(right))*9 {
		return false
	}
	// 相同模板中数字或版本变动常是关键差异，不能简单视作副本。
	digits := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsDigit(r) {
				return r
			}
			return -1
		}, s)
	}
	if digits(left) != digits(right) {
		return false
	}
	grams := map[string]bool{}
	for i := 4; i <= len(left); i++ {
		grams[left[i-4:i]] = true
	}
	same, total := 0, len(grams)
	for i := 4; i <= len(right); i++ {
		word := right[i-4 : i]
		if seen, ok := grams[word]; !ok {
			total++
		} else if seen {
			same++
		}
		grams[word] = false
	}
	return same*100 >= total*90
}

func chooseRAG(candidates []ragMatch, budget int) []RAGSource {
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.source.UpdatedAt != b.source.UpdatedAt {
			return a.source.UpdatedAt > b.source.UpdatedAt
		}
		if a.source.DocumentID != b.source.DocumentID {
			return a.source.DocumentID < b.source.DocumentID
		}
		return a.source.Ordinal < b.source.Ordinal
	})
	out := []RAGSource{}
	count := map[string]int{}
	for pass := 1; pass <= 3; pass++ {
	next:
		for _, hit := range candidates {
			s := hit.source
			if len(out) >= 8 || budget <= 0 {
				return out
			}
			if count[s.DocumentID] != pass-1 || len(s.Text) > budget {
				continue
			}
			for _, previous := range out {
				if ragSimilar(previous.Text, s.Text) {
					continue next
				}
			}
			s.ChunkID = ragChunkID(s)
			out = append(out, s)
			count[s.DocumentID]++
			budget -= len(s.Text)
		}
	}
	return out
}

func (KeywordRetriever) Retrieve(tx *sql.Tx, question string, scope RAGScope, allowed []string, budget int) ([]RAGSource, error) {
	if len(allowed) == 0 || budget < 1 {
		return []RAGSource{}, nil
	}
	if (scope.Kind == "folder" || scope.Kind == "book") && !slices.Contains(allowed, scope.BookID) {
		return []RAGSource{}, nil
	}
	terms := ragTerms(question)
	if len(terms) == 0 {
		return []RAGSource{}, nil
	}
	indexed, err := storage.EnsureKnowledgeSearch(tx, false)
	if err != nil {
		return nil, err
	}
	run := func(fts bool) ([]ragMatch, error) {
		rows, err := ragCandidates(tx, scope, allowed, terms, fts)
		if err != nil {
			return nil, err
		}
		return rankRAG(rows, terms, budget)
	}
	hits, err := run(indexed)
	if err != nil && indexed {
		hits, err = run(false)
	}
	if err != nil {
		return nil, err
	}
	return chooseRAG(hits, budget), nil
}
