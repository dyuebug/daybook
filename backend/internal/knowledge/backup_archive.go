package knowledge

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"daybook/backend/internal/storage"
)

const maxBackupBytes int64 = 8 << 30
const maxBackupRows int64 = 1 << 30
const maxBackupEntries = 50000
const backupFormat = "daybook-kb-logical"

var backupName = regexp.MustCompile(`^[0-9]{13}-[a-z2-7]{26}\.zip$`)

type backupInfo struct {
	ID      string       `json:"id,omitempty"`
	Format  string       `json:"format"`
	Version int          `json:"version"`
	Schema  int          `json:"schema"`
	Created int64        `json:"createdAt"`
	Type    string       `json:"type"`
	Note    string       `json:"note"`
	Counts  backupCounts `json:"counts"`
	Digest  string       `json:"digest"`
	Size    int64        `json:"size,omitempty"`
	Invalid bool         `json:"invalid,omitempty"`
}

func backupDir(assets string) string {
	if filepath.Base(assets) == "assets" {
		return filepath.Join(filepath.Dir(assets), "knowledge-backups")
	}
	return filepath.Join(assets, ".knowledge-backups")
}

func backupFiles(q backupQuery) ([]attachment, error) {
	rows, err := q.Query("SELECT " + attachmentColumns + " FROM kb_attachments a ORDER BY a.id")
	if err != nil {
		return nil, err
	}
	return collect(rows, scanAttachment)
}

func validAsset(a attachment) bool {
	name, ext, err := fileName(a.Name)
	return err == nil && name == a.Name && ext == a.Ext && a.Mime == fileTypes[ext] && safeFile(a) && !a.Pending && a.Size > 0 && a.Size <= maxFileSize
}

// 检查每次流式读取，避免请求断开后继续复制或解压整个文件。
type backupReader struct {
	ctx context.Context
	src io.Reader
}

func (r backupReader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(buf)
}

func streamAsset(ctx context.Context, root *os.Root, a attachment, dst io.Writer) error {
	if !validAsset(a) {
		return errBackupFile
	}
	file, err := root.Open(a.ID + "." + a.Ext)
	if err != nil {
		return errBackupFile
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != a.Size {
		return errBackupFile
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(backupReader{ctx, file}, a.Size+1))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || n != a.Size || hex.EncodeToString(h.Sum(nil)) != a.SHA256 {
		return errBackupFile
	}
	return nil
}

func writeSnapshot(tx *sql.Tx, z *zip.Writer, m *backupInfo) error {
	var err error
	if err = tx.QueryRow("SELECT max(version) FROM kb_migrations").Scan(&m.Schema); err != nil {
		return err
	}
	if m.Counts, err = backupStats(tx); err != nil {
		return err
	}
	h := sha256.New()
	for _, name := range snapshotTables(m.Schema) {
		w, err := z.Create(name + ".jsonl")
		if err != nil {
			return err
		}
		fmt.Fprintln(h, name)
		enc := json.NewEncoder(io.MultiWriter(w, h))
		if err = walkSnapshot(tx, name, func(row []any) error { return enc.Encode(row) }); err != nil {
			return err
		}
	}
	m.Digest = hex.EncodeToString(h.Sum(nil))
	return nil
}

// 附件列表与表快照取自同一事务。磁盘复制期间仅持有知识库锁，释放项目共享连接。
func writeBackupFiles(ctx context.Context, assets string, files []attachment, z *zip.Writer, m *backupInfo) error {
	root, err := os.OpenRoot(assets)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, a := range files {
		if err = ctx.Err(); err != nil {
			return err
		}
		if !validAsset(a) {
			return errBackupFile
		}
		w, err := z.CreateHeader(&zip.FileHeader{Name: a.Path, Method: zip.Store})
		if err != nil {
			return err
		}
		if err = streamAsset(ctx, root, a, w); err != nil {
			return err
		}
	}
	w, err := z.Create("backup.json")
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(m)
}

func readBackupInfo(z *zip.Reader) (backupInfo, error) {
	var m backupInfo
	f, err := z.Open("backup.json")
	if err != nil {
		return m, errArchive
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil || len(b) > 8192 || json.Unmarshal(b, &m) != nil || m.Format != backupFormat || m.Version != 1 || m.Schema < 5 || m.Schema > storage.KnowledgeSchemaVersion() || len(m.Note) > 1024 {
		return m, errArchive
	}
	return m, nil
}

func extractBackupFile(ctx context.Context, file *zip.File, a attachment, root *os.Root) error {
	if !validAsset(a) || file == nil || file.UncompressedSize64 != uint64(a.Size) {
		return errArchive
	}
	src, err := file.Open()
	if err != nil {
		return errArchive
	}
	defer src.Close()
	info := storedFile{Name: a.Name, Ext: a.Ext}
	err = writeFile(root, a.ID+"."+a.Ext, backupReader{ctx, src}, maxFileSize, &info)
	if err != nil || info.SHA256 != a.SHA256 || info.Size != a.Size || info.Width != a.Width || info.Height != a.Height {
		return errArchive
	}
	return nil
}

type stagedBackup struct {
	dir    string
	db     *sql.DB
	meta   backupInfo
	schema int
}

func (s *stagedBackup) close() {
	if s.db != nil {
		s.db.Close()
	}
	if s.dir != "" {
		os.RemoveAll(s.dir)
	}
}

func prepareBackup(filename, base string) (*stagedBackup, error) {
	return prepareBackupContext(context.Background(), filename, base)
}

// 对外部 ZIP 仅按服务端预期条目读取，解压路径只根据校验通过的附件 ID 生成。
func prepareBackupContext(ctx context.Context, filename, base string) (*stagedBackup, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	z, err := zip.OpenReader(filename)
	if err != nil {
		return nil, errArchive
	}
	defer z.Close()
	if len(z.File) > maxBackupEntries {
		return nil, errArchive
	}
	entries := map[string]*zip.File{}
	var total uint64
	for _, f := range z.File {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if !f.Mode().IsRegular() || entries[f.Name] != nil || f.UncompressedSize64 > uint64(maxBackupBytes)-total {
			return nil, errArchive
		}
		total += f.UncompressedSize64
		entries[f.Name] = f
	}
	m, err := readBackupInfo(&z.Reader)
	if err != nil {
		return nil, err
	}
	delete(entries, "backup.json")
	dir, err := os.MkdirTemp(base, ".verify-")
	if err != nil {
		return nil, err
	}
	s := &stagedBackup{dir: dir, meta: m}
	ready := false
	defer func() {
		if !ready {
			s.close()
		}
	}()
	s.db, err = storage.OpenKnowledgeStage(filepath.Join(dir, "stage.db"), m.Schema)
	if err != nil {
		return nil, errArchive
	}
	// 临时库由本函数独占，主动检查取消并同步回滚。BeginTx(ctx) 的后台回滚
	// 可能在目录清理时仍持有 SQLite 文件句柄，导致 Windows 遗留 .verify-*。
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	h := sha256.New()
	err = loadSnapshot(tx, m.Schema, func(name string, insert backupInsert) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		key := name + ".jsonl"
		f := entries[key]
		if f == nil || f.UncompressedSize64 > uint64(maxBackupRows) {
			return errArchive
		}
		delete(entries, key)
		src, err := f.Open()
		if err != nil {
			return err
		}
		defer src.Close()
		fmt.Fprintln(h, name)
		return readSnapshotRows(io.TeeReader(backupReader{ctx, src}, h), insert)
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || hex.EncodeToString(h.Sum(nil)) != m.Digest || tx.Commit() != nil {
		return nil, errArchive
	}
	if err = storage.UpgradeKnowledgeStage(s.db); err != nil {
		return nil, errArchive
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = InitializeLinks(s.db); err != nil {
		return nil, errArchive
	}
	if err = validateSnapshotContext(ctx, s.db); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	counts, err := backupStats(s.db)
	if err != nil || counts != m.Counts {
		return nil, errArchive
	}
	if err = s.db.QueryRow("SELECT max(version) FROM kb_migrations").Scan(&s.schema); err != nil {
		return nil, err
	}
	files, err := backupFiles(s.db)
	if err != nil || len(files) != len(entries) {
		return nil, errArchive
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for _, a := range files {
		if err = extractBackupFile(ctx, entries[a.Path], a, root); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		}
		delete(entries, a.Path)
	}
	if len(entries) != 0 {
		return nil, errArchive
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	ready = true
	return s, nil
}

// 只有通过异地回读校验后才发布。知识库独占锁覆盖事务、附件拷贝和校验。
func createBackup(ctx context.Context, db *sql.DB, assets, kind, note string) (backupInfo, error) {
	m := backupInfo{Format: backupFormat, Version: 1, Type: kind, Note: strings.TrimSpace(note), Created: time.Now().UnixMilli()}
	if err := ctx.Err(); err != nil {
		return m, err
	}
	if len(m.Note) > 1024 {
		return m, errInput
	}
	base := backupDir(assets)
	if err := os.MkdirAll(base, 0700); err != nil {
		return m, err
	}
	f, err := os.CreateTemp(base, ".creating-")
	if err != nil {
		return m, err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	z := zip.NewWriter(f)
	var files []attachment
	_, err = execute(ctx, db, func(tx *sql.Tx) (any, error) {
		if e := writeSnapshot(tx, z, &m); e != nil {
			return nil, e
		}
		var e error
		files, e = backupFiles(tx)
		return nil, e
	})
	if err != nil {
		return m, err
	}
	if err = writeBackupFiles(ctx, assets, files, z, &m); err != nil {
		return m, err
	}
	if err = z.Close(); err != nil {
		return m, err
	}
	if err = f.Sync(); err != nil {
		return m, err
	}
	if err = f.Close(); err != nil {
		return m, err
	}
	st, err := os.Stat(f.Name())
	if err != nil || st.Size() > maxBackupBytes {
		return m, errArchive
	}
	stage, err := prepareBackupContext(ctx, f.Name(), base)
	if err != nil {
		return m, err
	}
	stage.close()
	if err = ctx.Err(); err != nil {
		return m, err
	}
	m.ID = fmt.Sprintf("%d-%s.zip", m.Created, strings.ToLower(rand.Text()))
	m.Size = st.Size()
	if !backupName.MatchString(m.ID) {
		return m, errArchive
	}
	return m, os.Rename(f.Name(), filepath.Join(base, m.ID))
}

func listBackups(base string) ([]backupInfo, error) {
	items := []backupInfo{}
	entries, err := os.ReadDir(base)
	if errors.Is(err, os.ErrNotExist) {
		return items, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !backupName.MatchString(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		st, err := e.Info()
		if err != nil {
			return nil, err
		}
		var m backupInfo
		z, err := zip.OpenReader(filepath.Join(base, e.Name()))
		if err == nil {
			m, err = readBackupInfo(&z.Reader)
			z.Close()
		}
		if err != nil {
			m = backupInfo{Invalid: true, Created: st.ModTime().UnixMilli()}
		}
		m.ID = e.Name()
		m.Size = st.Size()
		items = append(items, m)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Created > items[j].Created })
	return items, nil
}
