package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

type entry struct {
	Path   string
	Dir    bool
	Size   int64
	SHA256 string
}

func requireDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("必须使用常规目录，不能是链接")
	}
	return nil
}

// 目标父目录必须已存在。检查每级真实目录，避免别名、链接或大小写差异造成递归复制。
func publish(src, dst string, write func(string) error) error {
	if err := requireDir(src); err != nil {
		return err
	}
	source, err := os.Stat(src)
	if err != nil {
		return err
	}
	dst, err = filepath.Abs(dst)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(dst); !os.IsNotExist(err) {
		return errors.New("目标目录必须不存在，不允许覆盖")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(dst))
	if err != nil {
		return err
	}
	for dir := parent; ; dir = filepath.Dir(dir) {
		st, err := os.Stat(dir)
		if err != nil {
			return err
		}
		if os.SameFile(st, source) {
			return errors.New("目标目录不能在源目录内")
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	tmp, err := os.MkdirTemp(parent, ".daybook-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err = write(tmp); err != nil {
		return err
	}
	// Windows 下刚关闭的副本可能短暂无法改名。仅重试发布，绝不清理或替换目标。
	for attempt := 0; ; attempt++ {
		if _, err := os.Lstat(dst); !os.IsNotExist(err) {
			return errors.New("目标目录已出现或不可访问，不允许覆盖")
		}
		err := os.Rename(tmp, dst)
		if runtime.GOOS != "windows" || !errors.Is(err, os.ErrPermission) || attempt >= 5 {
			return err
		}
		time.Sleep((25 * time.Millisecond) << attempt)
	}
}

// 枚举受限根目录中的实际文件。清单只参与比较，不把其中的路径用于写入。
func tree(src, dst string) ([]entry, error) {
	root, err := os.OpenRoot(src)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var out *os.Root
	if dst != "" {
		out, err = os.OpenRoot(dst)
		if err != nil {
			return nil, err
		}
		defer out.Close()
	}
	var files []entry
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		file := entry{Path: name, Dir: info.IsDir()}
		switch {
		case info.IsDir():
			if out != nil {
				err = out.Mkdir(name, 0700)
			}
		case info.Mode().IsRegular():
			file.Size, file.SHA256, err = copyFile(root, out, name)
		default:
			return errors.New("数据目录含链接或特殊文件，已中止")
		}
		files = append(files, file)
		return err
	})
	return files, err
}

func copyFile(root, out *os.Root, name string) (int64, string, error) {
	f, err := root.Open(name)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	digest := sha256.New()
	var target io.Writer = digest
	var dst *os.File
	if out != nil {
		dst, err = out.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return 0, "", err
		}
		target = io.MultiWriter(dst, digest)
	}
	n, err := io.Copy(target, f)
	if dst != nil {
		if err == nil {
			err = dst.Sync()
		}
		err = errors.Join(err, dst.Close())
	}
	return n, hex.EncodeToString(digest.Sum(nil)), err
}
