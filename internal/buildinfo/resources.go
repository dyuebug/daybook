package buildinfo

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"slices"
)

// ResourceVersion 为磁盘界面生成启动时摘要，规则与 scripts/verify-release.ps1 一致。
func ResourceVersion(files fs.FS) (string, error) {
	var paths []string
	err := fs.WalkDir(files, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			if !entry.Type().IsRegular() {
				return fmt.Errorf("前端资源包含非常规文件")
			}
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.Sort(paths)
	digest := sha256.New()
	for _, path := range paths {
		file, err := files.Open(path)
		if err != nil {
			return "", err
		}
		h := sha256.New()
		_, err = io.Copy(h, file)
		file.Close()
		if err != nil {
			return "", err
		}
		fmt.Fprintf(digest, "%x  %s\n", h.Sum(nil), path)
	}
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}
