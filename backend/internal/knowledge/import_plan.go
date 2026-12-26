package knowledge

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

type importOptions struct {
	BookID, ParentID, Strategy string
}
type importStep struct {
	Path     string `json:"path"`
	Title    string `json:"title"`
	Kind     string `json:"kind"`
	Action   string `json:"action"`
	Conflict bool   `json:"conflict,omitempty"`
	Target   string `json:"target,omitempty"`
	Revision int64  `json:"revision,omitempty"`
	source   portableNode
	depth    int
}
type importPlan struct {
	Token       string       `json:"token"`
	Books       int          `json:"books"`
	Folders     int          `json:"folders"`
	Documents   int          `json:"documents"`
	Attachments int          `json:"attachments"`
	Conflicts   int          `json:"conflicts"`
	Overwrite   int          `json:"overwrite"`
	Skipped     int          `json:"skipped"`
	Items       []importStep `json:"items"`
	BookID      string       `json:"bookId,omitempty"`
	Warning     []string     `json:"warnings,omitempty"`
}

type importSibling struct {
	ID, Kind string
	Revision int64
}

// 同名多项或已经占用的名称使用零值，不能作为合并或覆盖目标。
type importNames map[string]importSibling

func (names importNames) unique(title, suffix string) string {
	runes := []rune(title)
	for i := 1; ; i++ {
		end := suffix
		if i > 1 {
			end += fmt.Sprintf(" (%d)", i)
		}
		s := string(runes[:min(len(runes), 200-len([]rune(end)))]) + end
		if _, found := names[strings.ToLower(s)]; !found {
			return s
		}
	}
}

func importSiblings(tx *sql.Tx, bookID, parentID string) (importNames, error) {
	// plan 已验证目标库和父目录。下级仅来自该事务中明确匹配的可见目录。
	rows, err := tx.Query(`SELECT id,kind,title,revision FROM kb_nodes
 WHERE book_id=? AND parent_id IS NULLIF(?,'') AND deleted_at IS NULL`, bookID, parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := importNames{}
	for rows.Next() {
		var n importSibling
		var title string
		if err := rows.Scan(&n.ID, &n.Kind, &title, &n.Revision); err != nil {
			return nil, err
		}
		k := strings.ToLower(title)
		if _, used := result[k]; used {
			n = importSibling{}
		}
		result[k] = n
	}
	return result, rows.Err()
}

func (p *importPlan) appendStep(step importStep) {
	if step.Conflict {
		p.Conflicts++
	}
	if step.Action == "overwrite" {
		p.Overwrite++
	}
	if step.Action == "skip" {
		p.Skipped++
	}
	switch step.Kind {
	case "book":
		p.Books++
	case "folder":
		p.Folders++
	case "document":
		p.Documents++
	}
	p.Items = append(p.Items, step)
}

func importDecision(n portableNode, siblings importNames, strategy string, claimed map[string]bool) importStep {
	title := strings.TrimSpace(n.Title)
	old, found := siblings[strings.ToLower(title)]
	step := importStep{source: n, Title: title, Path: n.Path, Kind: n.Kind, Action: "create", Conflict: found}
	same := old.ID != "" && old.Kind == n.Kind && !claimed[old.ID]
	switch {
	case strategy == "copy" && n.Kind == "document":
		step.Action = "copy"
		step.Title = siblings.unique(title, "（副本）")
	case !found:
	case n.Kind == "folder" && same && strategy != "copy":
		step.Action = "merge"
	case n.Kind == "document" && strategy == "skip":
		step.Action = "skip"
	case n.Kind == "document" && same && strategy == "overwrite":
		step.Action = "overwrite"
	default:
		step.Action = "rename"
		step.Title = siblings.unique(title, "")
	}
	if step.Action == "overwrite" || step.Action == "merge" || step.Action == "skip" {
		if same {
			step.Target = old.ID
			step.Revision = old.Revision
			claimed[step.Target] = true
		}
	} else {
		siblings[strings.ToLower(step.Title)] = importSibling{}
	}
	return step
}

// 预览和提交必须根据同一目标状态算出相同计划。目标文档的 revision 参与指纹。
// 不信任客户端回传的目标 ID 或动作清单。
func (s *importSource) plan(tx *sql.Tx, opt importOptions) (importPlan, error) {
	p := importPlan{Attachments: len(s.assets), BookID: opt.BookID}
	switch opt.Strategy {
	case "skip", "rename", "overwrite", "copy":
	default:
		return p, errInput
	}
	actual, err := readScope(tx)
	if err != nil {
		return p, err
	}
	sourceNodes := s.nodes
	levels := map[string]importNames{}
	steps := map[string]importStep{}
	root := importStep{Target: opt.ParentID}
	var target Book
	if opt.BookID == "" {
		if opt.ParentID != "" {
			return p, errInput
		}
		list, err := books(tx, false)
		if err != nil {
			return p, err
		}
		used := importNames{}
		for _, b := range list {
			used[strings.ToLower(b.Name)] = importSibling{}
		}
		for _, b := range s.books {
			name := used.unique(strings.TrimSpace(b.Name), "")
			used[strings.ToLower(name)] = importSibling{}
			p.appendStep(importStep{source: portableNode{Node: Node{ID: b.ID}}, Path: b.Path, Kind: "book", Title: name, Action: "create", Conflict: name != b.Name})
		}
	} else {
		target, err = book(tx, opt.BookID, false)
		if err != nil {
			return p, err
		}
		root.depth, err = parentDepth(tx, opt.BookID, opt.ParentID, "")
		if err != nil {
			return p, err
		}
		if len(s.books) > 1 {
			// 多库合并到一个目标时分别加一层来源库目录，保留原有边界。
			sourceNodes = make([]portableNode, 0, len(s.books)+len(s.nodes))
			for _, b := range s.books {
				sourceNodes = append(sourceNodes, portableNode{Node: Node{ID: "\x00" + b.ID, BookID: b.ID, Kind: "folder", Title: b.Name}, Path: b.Path})
			}
			for _, n := range s.nodes {
				if n.ParentID == "" {
					n.ParentID = "\x00" + n.BookID
				}
				sourceNodes = append(sourceNodes, n)
			}
		}
	}
	claimed := map[string]bool{}
	for _, n := range sourceNodes {
		parent := root
		if n.ParentID != "" {
			parent = steps[n.ParentID]
		}
		if parent.depth >= maxDepth {
			return p, errDepth
		}
		key := "node:" + n.ParentID
		if n.ParentID == "" {
			key = "book:" + n.BookID
			if opt.BookID != "" {
				key = "destination"
			}
		}
		if levels[key] == nil {
			levels[key] = importNames{}
			if opt.BookID != "" && (n.ParentID == "" || parent.Target != "") {
				levels[key], err = importSiblings(tx, opt.BookID, parent.Target)
				if err != nil {
					return p, err
				}
			}
		}
		step := importDecision(n, levels[key], opt.Strategy, claimed)
		step.depth = parent.depth + 1
		steps[n.ID] = step
		p.appendStep(step)
	}
	h := sha256.New()
	if err := json.NewEncoder(h).Encode([]any{s.digest, opt, actual, target, p.Items}); err != nil {
		return p, err
	}
	p.Token = hex.EncodeToString(h.Sum(nil))
	return p, nil
}
