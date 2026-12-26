package knowledge

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode"
)

const portableFormat = "daybook-knowledge"
const portableVersion = 1
const portableItemLimit = 5000

type portableManifest struct {
	Format      string          `json:"format"`
	Version     int             `json:"version"`
	Books       []portableBook  `json:"books"`
	Nodes       []portableNode  `json:"nodes"`
	Attachments []portableAsset `json:"attachments"`
	Links       []portableLink  `json:"links"`
}
type portableBook struct {
	Book
	Path     string `json:"path"`
	Favorite bool   `json:"favorite,omitempty"`
}
type portableNode struct {
	Node
	Path     string        `json:"path"`
	Tags     []portableTag `json:"tags,omitempty"`
	Favorite bool          `json:"favorite,omitempty"`
	PinOrder int64         `json:"pinOrder,omitempty"`
	Prefix   string        `json:"prefix,omitempty"`
	SHA256   string        `json:"sha256,omitempty"`
}
type portableTag struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}
type portableAsset struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}
type portableLink struct {
	SourceID string `json:"sourceId"`
	TargetID string `json:"targetId"`
	Label    string `json:"label"`
	Section  string `json:"section"`
	Path     string `json:"path"`
}

var errPortableSize = errors.New("导出超出迁移包限制，请按知识库、目录或选中文档分批导出")

func portableHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// 仅使用不会影响 Markdown 路径或 Windows 解压的字符。显示标题原样写入清单。
func portableName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
		if b.Len() >= 68 {
			break
		}
	}
	name := strings.Trim(b.String(), "-")
	if name == "" {
		return "未命名"
	}
	upper := strings.ToUpper(name)
	switch upper {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return "_" + name
	}
	return name
}

type portableNames map[string]int

func (used portableNames) reserve(dir, title, ext string) string {
	base := path.Join(dir, portableName(title))
	key := strings.ToLower(base + ext)
	if used[key] == 0 {
		used[key] = 1
		return base + ext
	}
	for {
		used[key]++
		next := base + "-" + strconv.Itoa(used[key]) + ext
		if used[strings.ToLower(next)] == 0 {
			used[strings.ToLower(next)] = 1
			return next
		}
	}
}

func portableRelative(src, dst string) string {
	a, b := strings.Split(path.Dir(src), "/"), strings.Split(dst, "/")
	if a[0] == "." {
		a = nil
	}
	for len(a) > 0 && len(b) > 1 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	return strings.Repeat("../", len(a)) + strings.Join(b, "/")
}

// 树和导出共用可见性和混排顺序。先收集元数据，正文按实际导出范围逐篇读取。
func portableTree(tx *sql.Tx, bookID string) ([]Node, error) {
	if bookID != "" {
		if _, err := book(tx, bookID, false); err != nil {
			return nil, err
		}
	}
	rows, err := tx.Query("SELECT "+nodeColumns+` FROM kb_nodes n JOIN kb_books b ON b.id=n.book_id
 WHERE (?1='' OR n.book_id=?1) AND b.deleted_at IS NULL AND n.deleted_at IS NULL ORDER BY n.sort_order,n.id`, bookID)
	if err != nil {
		return nil, err
	}
	return collect(rows, scanNode)
}

func portableSelection(tx *sql.Tx, q url.Values) (portableManifest, error) {
	m := portableManifest{Format: portableFormat, Version: portableVersion, Books: []portableBook{}, Nodes: []portableNode{}, Links: []portableLink{}, Attachments: []portableAsset{}}
	scope, id, bookID := q.Get("scope"), q.Get("id"), ""
	var ids []string
	switch scope {
	case "book":
		bookID = q.Get("bookId")
		if bookID == "" {
			return m, errInput
		}
	case "folder", "markdown", "single":
		n, err := node(tx, id, false)
		if err != nil {
			return m, err
		}
		if (scope == "folder") != (n.Kind == "folder") {
			return m, errInput
		}
		bookID = n.BookID
		if scope != "folder" {
			// 单篇导出不展开目录，也不带出所在库的说明。
			b, err := book(tx, bookID, false)
			if err != nil {
				return m, err
			}
			b.Description = ""
			n.ParentID = ""
			m.Books = append(m.Books, portableBook{Book: b, Path: portableName(b.Name)})
			m.Nodes = append(m.Nodes, portableNode{Node: n, Path: portableName(n.Title) + ".md"})
			return m, nil
		}
		ids = []string{id}
	case "selected":
		ids = strings.Split(q.Get("ids"), ",")
		if len(ids) > portableItemLimit || ids[0] == "" {
			return m, errInput
		}
	case "all":
	default:
		return m, errInput
	}
	list, err := books(tx, false)
	if err != nil {
		return m, err
	}
	if scope == "book" || scope == "all" {
		// 仅整库范围能在构建目录树前计算下界。每库一个 README，另留一项给清单。
		count := len(list)
		if scope == "book" {
			count = 1
		}
		var exceeds bool
		err = tx.QueryRow(`SELECT EXISTS(
 SELECT 1 FROM kb_books b JOIN kb_nodes n ON n.book_id=b.id
 WHERE b.deleted_at IS NULL AND n.deleted_at IS NULL AND (?1='' OR b.id=?1)
 LIMIT 1 OFFSET ?2)`, bookID, max(0, portableItemLimit-count-1)).Scan(&exceeds)
		if err != nil {
			return m, err
		}
		if exceeds || count >= portableItemLimit {
			return m, errPortableSize
		}
	}
	items, err := portableTree(tx, bookID)
	if err != nil {
		return m, err
	}
	byID := map[string]Node{}
	children := map[string][]Node{}
	roots := map[string][]Node{}
	for _, n := range items {
		byID[n.ID] = n
		if n.ParentID == "" {
			roots[n.BookID] = append(roots[n.BookID], n)
		} else {
			children[n.ParentID] = append(children[n.ParentID], n)
		}
	}
	selected := map[string]bool{}
	includeBook := map[string]bool{}
	for _, key := range ids {
		n, ok := byID[key]
		if !ok || (scope == "selected" && n.Kind != "document") {
			return m, errInput
		}
		includeBook[n.BookID] = true
		for n.ID != "" && !selected[n.ID] {
			selected[n.ID] = true
			n = byID[n.ParentID]
		}
	}
	names := portableNames{"assets": 1}
	for _, b := range list {
		if scope != "all" && b.ID != bookID && !includeBook[b.ID] {
			continue
		}
		root := names.reserve("", b.Name, "")
		names[strings.ToLower(root+"/README.md")] = 1
		entry := portableBook{Book: b, Path: root}
		if q.Get("personal") == "1" {
			err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM kb_favorites WHERE book_id=?)", b.ID).Scan(&entry.Favorite)
			if err != nil {
				return m, err
			}
		}
		m.Books = append(m.Books, entry)
		var walk func([]Node, string, bool)
		walk = func(nodes []Node, dir string, whole bool) {
			for _, n := range nodes {
				if !whole && !selected[n.ID] {
					continue
				}
				base, ext := dir, ""
				if n.Kind == "document" {
					ext = ".md"
				}
				// 路径过深时折回库根，原始层级由 ParentID 保留。
				if len(base) > 119 {
					base = root
				}
				filename := names.reserve(base, n.Title, ext)
				n.HasChildren = false
				m.Nodes = append(m.Nodes, portableNode{Node: n, Path: filename})
				if n.Kind == "folder" {
					walk(children[n.ID], filename, whole || scope == "folder" && n.ID == id)
				}
			}
		}
		walk(roots[b.ID], root, len(ids) == 0)
	}
	if len(m.Nodes)+len(m.Books) > portableItemLimit {
		return m, errPortableSize
	}
	if len(m.Books) == 0 {
		return m, sql.ErrNoRows
	}
	return m, nil
}
