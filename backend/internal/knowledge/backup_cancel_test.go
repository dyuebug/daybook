package knowledge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// 以校验临时目录的生命周期为同步点，不依赖 sleep 或特定机器的磁盘速度。
type cancelVerification struct {
	context.Context
	cancel        context.CancelFunc
	base          string
	beforePublish bool
	seen          atomic.Bool
}

func (c *cancelVerification) Err() error {
	entries, _ := os.ReadDir(c.base)
	verifying := false
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".verify-") {
			verifying = true
			c.seen.Store(true)
			break
		}
	}
	if c.seen.Load() && verifying != c.beforePublish {
		c.cancel()
	}
	return c.Context.Err()
}

func TestBackupCancellation(t *testing.T) {
	db, assets, _, _, old := backupFixture(t)
	base := backupDir(assets)
	for _, beforePublish := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		req := &cancelVerification{Context: ctx, cancel: cancel, base: base, beforePublish: beforePublish}
		_, err := createBackup(req, db, assets, "manual", "取消")
		cancel()
		if !errors.Is(err, context.Canceled) || !req.seen.Load() {
			t.Fatalf("取消没有生效 beforePublish=%v err=%v", beforePublish, err)
		}
		entries, err := os.ReadDir(base)
		if err != nil || len(entries) != 1 || entries[0].Name() != old.ID {
			t.Fatalf("发布或遗留临时文件 %v %v", entries, err)
		}
	}
	stage, err := prepareBackup(filepath.Join(base, old.ID), base)
	if err != nil {
		t.Fatal(err)
	}
	stage.close()
}

type cancelAssetWriter struct {
	cancel  context.CancelFunc
	written int64
}

func (w *cancelAssetWriter) Write(p []byte) (int, error) {
	w.written += int64(len(p))
	w.cancel()
	return len(p), nil
}

func TestBackupCancelStreaming(t *testing.T) {
	db, assets, _, _, _ := backupFixture(t)
	a := portableUpload(t, portableHandler(db, assets), "大附件.txt", strings.Repeat("中文内容", 20000))
	root, err := os.OpenRoot(assets)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := &cancelAssetWriter{cancel: cancel}
	err = streamAsset(ctx, root, a, w)
	if !errors.Is(err, context.Canceled) || w.written == 0 || w.written >= a.Size {
		t.Fatalf("流式中断失败 %v, %d/%d", err, w.written, a.Size)
	}
}
