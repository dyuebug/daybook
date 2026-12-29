package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"slices"
)

// 与 scripts/verify-release.ps1 使用相同的相对路径、文件摘要和换行规则。
// 手动 -dir 可以指向其它目录，运行诊断需要报告实际读取的资源。
func resourceVersion(files fs.FS) (string, error) {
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
