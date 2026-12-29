package knowledge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"daybook/backend/internal/jobs"
)

// 本机和配对监听器共用同一个知识库。普通请求并发，快照及恢复独占写入边界。
var knowledgeGate sync.RWMutex

type backupPolicy struct {
	Enabled bool   `json:"enabled"`
	Hours   int    `json:"hours"`
	Keep    int    `json:"keep"`
	Last    int64  `json:"last"`
	Failure string `json:"failure,omitempty"`
}

func getPolicy(base string) (backupPolicy, error) {
	p := backupPolicy{Hours: 24, Keep: 7}
	data, err := os.ReadFile(filepath.Join(base, "schedule.json"))
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil || json.Unmarshal(data, &p) != nil || !p.valid() {
		return p, errInput
	}
	return p, nil
}
func (p backupPolicy) valid() bool {
	return p.Hours >= 1 && p.Hours <= 24*30 && p.Keep >= 1 && p.Keep <= 365
}
func writePolicy(base string, p backupPolicy) error {
	if !p.valid() {
		return errInput
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(base, ".policy-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = json.NewEncoder(f).Encode(p); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(base, "schedule.json"))
}

func autoBackup(ctx context.Context, db *sql.DB, assets string, now time.Time) error {
	return backupOnce(ctx, db, assets, now, nil)
}

func backupOnce(ctx context.Context, db *sql.DB, assets string, now time.Time, job *jobs.Job) (err error) {
	// 未启用、未到期或独占锁忙时保留最近一次真实备份结果。
	started := false
	defer func() {
		if ctx.Err() != nil {
			return
		}
		if !started && err != nil {
			job.Start(now)
		}
		if started || err != nil {
			job.Finish(time.Now(), err)
		}
	}()
	base := backupDir(assets)
	p, err := getPolicy(base)
	if err != nil || !p.Enabled || now.UnixMilli()-p.Last < int64(p.Hours)*3600000 {
		return err
	}
	if !knowledgeGate.TryLock() {
		return nil
	}
	defer knowledgeGate.Unlock()
	// 再读一次，避免同时关闭计划时仍按旧配置执行。
	p, err = getPolicy(base)
	if err != nil || !p.Enabled || now.UnixMilli()-p.Last < int64(p.Hours)*3600000 {
		return err
	}
	started = true
	job.Start(now)
	_, err = createBackup(ctx, db, assets, "auto", "自动备份")
	if ctx.Err() != nil && err != nil {
		return ctx.Err()
	}
	if err != nil {
		p.Failure = "自动备份失败，请检查磁盘空间、附件和服务权限"
		if e := writePolicy(base, p); e != nil {
			return e
		}
		return err
	}
	p.Last = now.UnixMilli()
	p.Failure = ""
	list, err := listBackups(base)
	if err != nil {
		return err
	}
	count := 0
	for _, m := range list {
		if m.Type != "auto" || m.Invalid {
			continue
		}
		count++
		if count > p.Keep {
			if err = os.Remove(filepath.Join(base, m.ID)); err != nil {
				p.Failure = "旧自动备份清理失败"
				break
			}
		}
	}
	return errors.Join(err, writePolicy(base, p))
}

func BackupScheduler(ctx context.Context, db *sql.DB, assets string, job *jobs.Job) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	defer job.Stop()
	for ctx.Err() == nil {
		backupOnce(ctx, db, assets, time.Now(), job)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// 只在本机创建整个项目的独立快照，不经过知识库下载和在线恢复入口。
func projectSnapshot(ctx context.Context, db *sql.DB, assets string) (string, error) {
	base := filepath.Join(backupDir(assets), "project")
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(base, ".project-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "daybook.db")
	if _, err = db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return "", err
	}
	snap, err := sql.Open("sqlite", path)
	if err != nil {
		return "", err
	}
	defer snap.Close()
	if err = checkDatabase(ctx, snap); err != nil {
		return "", err
	}
	files, err := backupFiles(snap)
	if err != nil {
		return "", err
	}
	if err = snap.Close(); err != nil {
		return "", err
	}
	if err = os.Mkdir(filepath.Join(dir, "assets"), 0700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(assets)
	if err != nil {
		return "", err
	}
	defer root.Close()
	for _, a := range files {
		if !validAsset(a) {
			return "", errBackupFile
		}
		f, e := os.OpenFile(filepath.Join(dir, a.Path), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return "", e
		}
		e = streamAsset(ctx, root, a, f)
		if e == nil {
			e = f.Sync()
		}
		closeErr := f.Close()
		if e != nil {
			return "", e
		}
		if closeErr != nil {
			return "", closeErr
		}
	}
	name := time.Now().Format("20060102-150405") + "-" + strings.TrimPrefix(filepath.Base(dir), ".project-")
	meta, err := json.Marshal(map[string]any{"format": "daybook-project", "version": 1, "createdAt": time.Now().UnixMilli(), "attachments": len(files)})
	if err != nil {
		return "", err
	}
	if err = os.WriteFile(filepath.Join(dir, "project.json"), meta, 0600); err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	return name, os.Rename(dir, filepath.Join(base, name))
}

func snapshotDigest(tx *sql.Tx) (string, error) {
	var schema int
	if err := tx.QueryRow("SELECT max(version) FROM kb_migrations").Scan(&schema); err != nil {
		return "", err
	}
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, table := range snapshotTables(schema) {
		fmt.Fprintln(h, table)
		if err := walkSnapshot(tx, table, func(values []any) error { return enc.Encode(values) }); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func previewKey(scopeID, current string, m backupInfo) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%s:%d:%s", scopeID, current, m.Schema, m.Digest))))
}

func installAssets(ctx context.Context, stage *stagedBackup, assets string) (func(), error) {
	files, err := backupFiles(stage.db)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(assets)
	if err != nil {
		return nil, err
	}
	var added []string
	rollback := func() {
		for _, name := range added {
			_ = root.Remove(name)
		}
		root.Close()
	}
	for _, a := range files {
		if err = ctx.Err(); err != nil {
			rollback()
			return nil, err
		}
		name := a.ID + "." + a.Ext
		_, err = root.Stat(name)
		if err == nil {
			if err = streamAsset(ctx, root, a, io.Discard); err != nil {
				rollback()
				return nil, err
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			rollback()
			return nil, err
		}
		// 已校验文件与目标同卷，原子添加且绝不覆盖同名文件。
		if err = os.Link(filepath.Join(stage.dir, name), filepath.Join(assets, name)); err != nil {
			src, e := os.Open(filepath.Join(stage.dir, name))
			if e != nil {
				rollback()
				return nil, e
			}
			info := storedFile{Ext: a.Ext}
			e = writeFile(root, name, backupReader{ctx, src}, maxFileSize, &info)
			src.Close()
			if e != nil {
				rollback()
				return nil, e
			}
			if info.SHA256 != a.SHA256 {
				root.Remove(name)
				rollback()
				return nil, errBackupFile
			}
		}
		added = append(added, name)
	}
	root.Close()
	return func() {
		for _, name := range added {
			_ = os.Remove(filepath.Join(assets, name))
		}
	}, nil
}

func restoreSnapshot(ctx context.Context, db *sql.DB, assets string, s *stagedBackup, key, instance string) (backupInfo, error) {
	safety, err := createBackup(ctx, db, assets, "safety", "恢复前自动保护")
	if err != nil {
		return safety, err
	}
	if key != previewKey(instance, safety.Digest, s.meta) {
		return safety, errBackupChanged
	}
	cleanup, err := installAssets(ctx, s, assets)
	if err != nil {
		return safety, err
	}
	// 内容已验证且文件已经落盘才提交数据库。旧文件不在此删除，恢复前副本仍可使用。
	_, err = execute(ctx, db, func(tx *sql.Tx) (any, error) {
		return nil, applySnapshot(tx, s.db, s.schema)
	})
	if err != nil {
		cleanup()
	}
	return safety, err
}
