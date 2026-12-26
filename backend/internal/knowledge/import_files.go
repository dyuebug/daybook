package knowledge

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"os"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	importRequestLimit  = 256 << 20
	importExpandedLimit = 512 << 20
	importTextLimit     = 64 << 20
	importItemLimit     = 5000
)

type importDataError string

func (e importDataError) Error() string { return string(e) }
func badImport(format string, values ...any) error {
	return importDataError(fmt.Sprintf(format, values...))
}

// ZIP 条目只作为逻辑路径。磁盘文件一律由服务端随机命名。
type importAsset struct {
	storedFile
	id, nameOnDisk string
	used           bool
}
type importSource struct {
	books    []portableBook
	nodes    []portableNode
	bodies   map[string]string
	assets   map[string]*importAsset
	links    map[string]map[string]portableLink
	textSize int
	digest   string
	manifest bool
}

func safeImportPath(s string) bool {
	if s == "." || !fs.ValidPath(s) || len(s) > 4096 || strings.ContainsAny(s, "\\:\u202a\u202b\u202d\u202e") || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return false
	}
	for _, c := range strings.Split(s, "/") {
		if strings.TrimSpace(c) == "" || strings.HasSuffix(c, ".") {
			return false
		}
	}
	return true
}
func importText(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".txt", ".markdown", ".md":
		return true
	}
	return false
}

func readImportText(src io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(src, limit+1))
	if int64(len(data)) > limit {
		return nil, errRequestSize
	}
	if err != nil || !utf8.Valid(data) {
		return nil, badImport("文件损坏或不是 UTF-8 文本")
	}
	return data, nil
}

func (s *importSource) readDocument(src io.Reader, n portableNode) error {
	data, err := readImportText(src, maxBody+256<<10)
	if err != nil {
		return err
	}
	if n.SHA256 != "" && fmt.Sprintf("%x", sha256.Sum256(data)) != n.SHA256 {
		return badImport("校验失败，请检查文档 %s", n.Path)
	}
	if len(data) < len(n.Prefix) || string(data[:len(n.Prefix)]) != n.Prefix {
		return badImport("文档头与清单不符，请检查 %s", n.Path)
	}
	body := string(data[len(n.Prefix):])
	if !s.manifest {
		body = strings.TrimPrefix(body, "\ufeff")
	}
	s.textSize += len(body)
	if s.textSize > importTextLimit {
		return errRequestSize
	}
	if err := validateBody(body); err != nil {
		return err
	}
	s.bodies[n.ID] = body
	return nil
}

func (s *importSource) readAsset(root *os.Root, src io.Reader, a portableAsset) error {
	name, ext, err := fileName(a.Name)
	if err != nil || name != a.Name || !strings.EqualFold(path.Ext(a.Path), "."+ext) {
		return badImport("不支持的附件名称或类型 %s", a.Path)
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	f := &importAsset{id: hex.EncodeToString(nonce[:]), storedFile: storedFile{Name: name, Ext: ext}}
	f.nameOnDisk = f.id + "." + ext
	if err := writeFile(root, f.nameOnDisk, src, maxFileSize, &f.storedFile); err != nil {
		if errors.Is(err, errRequestSize) {
			return err
		}
		return badImport("附件校验或写入失败，请检查文件和磁盘空间 %s", a.Path)
	}
	s.assets[a.Path] = f
	if s.manifest && (a.SHA256 != f.SHA256 || a.Size != f.Size) {
		return badImport("附件与清单不符 %s", a.Path)
	}
	return nil
}

func (s *importSource) cleanup(root *os.Root, committed bool) {
	for _, f := range s.assets {
		if !committed || !f.used {
			root.Remove(f.nameOnDisk)
		}
	}
}

func importZIPFiles(z *zip.Reader) (map[string]*zip.File, error) {
	if len(z.File) > importItemLimit {
		return nil, errRequestSize
	}
	files := make(map[string]*zip.File)
	seen := map[string]bool{}
	var total uint64
	for _, entry := range z.File {
		name := strings.TrimSuffix(entry.Name, "/")
		if !safeImportPath(name) || seen[name] || entry.Flags&1 != 0 {
			return nil, badImport("压缩包包含不安全、重复或加密的路径")
		}
		seen[name] = true
		if entry.UncompressedSize64 > maxFileSize || total+entry.UncompressedSize64 > importExpandedLimit {
			return nil, errRequestSize
		}
		total += entry.UncompressedSize64
		if entry.Mode().IsDir() && entry.UncompressedSize64 == 0 {
			continue
		}
		if !entry.Mode().IsRegular() || name != entry.Name {
			return nil, badImport("压缩包中不能含符号链接和特殊文件")
		}
		if name != "manifest.json" && fileTypes[strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))] == "" {
			return nil, badImport("不支持的文件类型 %s", name)
		}
		files[name] = entry
	}
	return files, nil
}

func readImportEntry(f *zip.File, read func(io.Reader) error) error {
	if f == nil {
		return badImport("压缩包缺少清单中列出的文件")
	}
	r, err := f.Open()
	if err != nil {
		return badImport("无法读取 %s", f.Name)
	}
	defer r.Close()
	return read(r)
}

func (s *importSource) readManifest(root *os.Root, files map[string]*zip.File) error {
	var m portableManifest
	err := readImportEntry(files["manifest.json"], func(r io.Reader) error {
		data, err := readImportText(r, maxFileSize)
		if err != nil {
			return err
		}
		if json.Unmarshal(data, &m) != nil || m.Format != portableFormat || m.Version != portableVersion {
			return badImport("不支持此清单格式或版本，请选择知识库导出包")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(m.Books) == 0 || len(m.Nodes)+len(m.Books) > importItemLimit || len(m.Attachments) > importItemLimit {
		return badImport("清单为空或条目过多")
	}
	s.manifest = true
	s.books = m.Books
	bookIDs := map[string]bool{}
	byID := map[string]portableNode{}
	used := map[string]bool{"manifest.json": true}
	for _, b := range s.books {
		if !validTitle(b.ID) || bookIDs[b.ID] || !validTitle(strings.TrimSpace(b.Name)) || !safeImportPath(b.Path) {
			return badImport("知识库清单无效")
		}
		bookIDs[b.ID] = true
	}
	for _, n := range m.Nodes {
		if !validTitle(n.ID) || byID[n.ID].ID != "" || !bookIDs[n.BookID] || !validTitle(strings.TrimSpace(n.Title)) || !safeImportPath(n.Path) || used[n.Path] {
			return badImport("清单中的节点或路径无效")
		}
		parent := byID[n.ParentID]
		if n.ParentID != "" && (parent.BookID != n.BookID || parent.Kind != "folder") {
			return badImport("清单中的目录层级无效")
		}
		if n.Kind == "document" {
			if !importText(n.Path) || n.SHA256 == "" {
				return badImport("文档条目无效")
			}
			if err := readImportEntry(files[n.Path], func(r io.Reader) error { return s.readDocument(r, n) }); err != nil {
				return err
			}
		} else if n.Kind != "folder" {
			return badImport("不支持的节点类型")
		}
		used[n.Path] = true
		byID[n.ID] = n
		s.nodes = append(s.nodes, n)
	}
	for _, a := range m.Attachments {
		if used[a.Path] || !safeImportPath(a.Path) || assetPattern.FindString(a.Path) != a.Path || a.Path != "assets/"+a.ID+path.Ext(a.Path) {
			return badImport("附件映射无效")
		}
		used[a.Path] = true
		if err := readImportEntry(files[a.Path], func(r io.Reader) error { return s.readAsset(root, r, a) }); err != nil {
			return err
		}
	}
	for _, l := range m.Links {
		if byID[l.SourceID].Kind != "document" || byID[l.TargetID].Kind != "document" {
			continue
		}
		dest, _ := importPath(byID[l.SourceID].Path, l.Path)
		if dest != byID[l.TargetID].Path {
			return badImport("清单中的内部链接与目标路径不匹配")
		}
		if s.links[l.SourceID] == nil {
			s.links[l.SourceID] = map[string]portableLink{}
		}
		s.links[l.SourceID][l.Path] = l
	}
	return nil
}

// 普通 ZIP 的路径决定目录层级。散文件同名时保留独立来源 ID，交给冲突策略处理。
func (s *importSource) addPlain(src io.Reader, name string, dirs map[string]bool) error {
	parent := ""
	parts := strings.Split(name, "/")
	if len(parts) > maxDepth {
		return errDepth
	}
	for _, title := range parts[:len(parts)-1] {
		key := path.Join(parent, title)
		if !validTitle(strings.TrimSpace(title)) {
			return errInput
		}
		if !dirs[key] {
			s.nodes = append(s.nodes, portableNode{Node: Node{ID: key, BookID: "plain", ParentID: parent, Title: title, Kind: "folder"}, Path: key})
			dirs[key] = true
		}
		parent = key
	}
	title := strings.TrimSpace(strings.TrimSuffix(path.Base(name), path.Ext(name)))
	if !validTitle(title) {
		return badImport("文件名不能作为标题 %s", name)
	}
	n := portableNode{Node: Node{ID: fmt.Sprintf("doc:%d", len(s.nodes)), BookID: "plain", ParentID: parent, Title: title, Kind: "document"}, Path: name}
	s.nodes = append(s.nodes, n)
	if len(s.nodes) > importItemLimit {
		return errRequestSize
	}
	return s.readDocument(src, n)
}

func (s *importSource) readZIP(root *os.Root, src io.ReaderAt, size int64) error {
	z, err := zip.NewReader(src, size)
	if err != nil {
		return badImport("无法识别 ZIP 文件")
	}
	files, err := importZIPFiles(z)
	if err != nil {
		return err
	}
	if files["manifest.json"] != nil {
		return s.readManifest(root, files)
	}
	dirs := map[string]bool{}
	for _, f := range z.File {
		if files[f.Name] == nil {
			continue
		}
		err := readImportEntry(f, func(r io.Reader) error {
			if importText(f.Name) && !strings.HasPrefix(f.Name, "assets/") {
				return s.addPlain(r, f.Name, dirs)
			}
			return s.readAsset(root, r, portableAsset{Path: f.Name, Name: path.Base(f.Name)})
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// 摘要、ZIP 随机读取及普通文本共享取消检查，不修改上传文件的偏移。
type importReader struct {
	ctx context.Context
	src io.ReaderAt
}

func (r importReader) ReadAt(p []byte, offset int64) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.ReadAt(p, offset)
}

func (s *importSource) parse(ctx context.Context, root *os.Root, files []*multipart.FileHeader) error {
	s.assets = map[string]*importAsset{}
	s.bodies = map[string]string{}
	s.links = map[string]map[string]portableLink{}
	s.books = []portableBook{{Book: Book{ID: "plain", Name: "导入的文档"}}}
	if len(files) == 0 || len(files) > importItemLimit {
		return errInput
	}
	h := sha256.New()
	dirs := map[string]bool{}
	for _, f := range files {
		if !safeImportPath(f.Filename) {
			return badImport("文件名无效")
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%q:%d:", f.Filename, f.Size)
		reader := importReader{ctx, src}
		_, err = io.Copy(h, io.NewSectionReader(reader, 0, f.Size))
		if err == nil {
			switch {
			case len(files) == 1 && strings.EqualFold(path.Ext(f.Filename), ".zip"):
				err = s.readZIP(root, reader, f.Size)
			case importText(f.Filename):
				err = s.addPlain(io.NewSectionReader(reader, 0, f.Size), f.Filename, dirs)
			default:
				err = badImport("请选择一个 ZIP 或多个 Markdown、TXT 文件")
			}
		}
		src.Close()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
	}
	if len(s.nodes) == 0 && !s.manifest {
		return badImport("未找到 Markdown 或 TXT 文档")
	}
	s.digest = hex.EncodeToString(h.Sum(nil))
	return nil
}
