package knowledge

import "database/sql"

type graphBuilder struct {
	graphResult
	limit int
	index map[string]int
}

// 旧备份若在不同实体表中重复使用同一 ID，拒绝把两个不同类型拼成错误关系。
func (g *graphBuilder) add(n graphNode) error {
	if i, ok := g.index[n.ID]; ok {
		if n.Kind != g.Nodes[i].Kind {
			return errInput
		}
		return nil
	}
	g.index[n.ID] = len(g.Nodes)
	g.Nodes = append(g.Nodes, n)
	return nil
}

func (g *graphBuilder) edge(e graphEdge) {
	g.Nodes[g.index[e.Source]].Degree++
	g.Nodes[g.index[e.Target]].Degree++
	g.Edges = append(g.Edges, e)
}

func (g *graphBuilder) takeDocuments(docs []graphNode, tags []graphTag, p graphOptions) ([]graphNode, error) {
	byDoc := make(map[string][]graphNode)
	for _, t := range tags {
		n := graphNode{ID: t.id, Kind: "tag", Title: t.name}
		if t.id == p.tagID || t.id == graphScopeID(p, "tag") {
			if err := g.add(n); err != nil {
				return nil, err
			}
		}
		byDoc[t.doc] = append(byDoc[t.doc], n)
	}
	// 每篇文档都保留所属库。先给标签约四分之一预算，文档不足时再填余位。
	tagCount := len(g.Nodes)
	for i, d := range docs {
		_, hasBook := g.index[d.BookID]
		if len(g.Nodes) >= g.limit || (!hasBook && len(g.Nodes)+2 > g.limit) {
			g.Truncated = true
			docs = docs[:i]
			break
		}
		if err := g.add(d); err != nil {
			return nil, err
		}
		if err := g.add(graphNode{ID: d.BookID, Title: d.Book, Kind: "book"}); err != nil {
			return nil, err
		}
		g.edge(graphEdge{d.ID, d.BookID, "book", 1})
		for _, t := range byDoc[d.ID] {
			if tagCount >= max(1, g.limit/4) || len(g.Nodes) == g.limit {
				break
			}
			if _, ok := g.index[t.ID]; ok {
				continue
			}
			if err := g.add(t); err != nil {
				return nil, err
			}
			tagCount++
		}
	}
	for _, d := range docs {
		for _, t := range byDoc[d.ID] {
			if _, ok := g.index[t.ID]; !ok && len(g.Nodes) == g.limit {
				g.Truncated = true
				continue
			}
			if err := g.add(t); err != nil {
				return nil, err
			}
			g.edge(graphEdge{d.ID, t.ID, "tag", 1})
		}
	}
	return docs, nil
}

// 无筛选的全局视图也保留空库和未使用的标签。达到上限时不补无边的占位节点。
func (g *graphBuilder) addRemaining(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT id,name,'book' FROM kb_books WHERE deleted_at IS NULL
 UNION ALL SELECT id,name,'tag' FROM kb_tags LIMIT ?`, g.limit+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var n graphNode
		if err = rows.Scan(&n.ID, &n.Title, &n.Kind); err != nil {
			return err
		}
		if _, ok := g.index[n.ID]; !ok && len(g.Nodes) == g.limit {
			g.Truncated = true
			break
		}
		if err = g.add(n); err != nil {
			return err
		}
	}
	return rows.Err()
}

func queryGraph(tx *sql.Tx, p graphOptions) (graphResult, error) {
	g := graphBuilder{
		graphResult: graphResult{Nodes: []graphNode{}, Edges: []graphEdge{}},
		limit:       p.limit, index: make(map[string]int),
	}
	docs, err := graphCandidates(tx, p)
	if err != nil {
		return graphResult{}, err
	}
	if len(docs) > p.limit {
		docs = docs[:p.limit]
		g.Truncated = true
	}
	tags, err := graphTags(tx, docs, 4*p.limit+1)
	if err != nil {
		return graphResult{}, err
	}
	if len(tags) > 4*p.limit {
		tags = tags[:4*p.limit]
		g.Truncated = true
	}
	docs, err = g.takeDocuments(docs, tags, p)
	if err != nil {
		return graphResult{}, err
	}
	if !g.Truncated && p.scope == "global" && p.bookID == "" && p.tagID == "" && !p.hideIsolated {
		if err = g.addRemaining(tx); err != nil {
			return graphResult{}, err
		}
	}
	remaining := 8*p.limit - len(g.Edges)
	links, err := graphLinks(tx, docs, remaining+1)
	if err != nil {
		return graphResult{}, err
	}
	if len(links) > remaining {
		links = links[:remaining]
		g.Truncated = true
	}
	for _, link := range links {
		g.edge(link)
	}
	return g.graphResult, nil
}
