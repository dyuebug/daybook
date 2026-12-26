package knowledge

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"unicode/utf8"
)

var errFileType = errors.New("文件内容损坏、格式不匹配或不支持")

type storedFile struct {
	Name   string
	Ext    string
	Size   int64
	SHA256 string
	Width  int
	Height int
}

func fileName(name string) (string, string, error) {
	name = strings.TrimSpace(path.Base(strings.ReplaceAll(name, "\\", "/")))
	if !utf8.ValidString(name) || !validTitle(name) || strings.ContainsAny(name, "\u202a\u202b\u202d\u202e:") {
		return "", "", errInput
	}
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if fileTypes[ext] == "" {
		return "", "", errFileType
	}
	return name, ext, nil
}

// 在获取 SQLite 连接前限量写盘和验证。文件仅通过已提交的元数据可见。
func writeFile(root *os.Root, filename string, src io.Reader, maxSize int64, info *storedFile) error {
	f, err := root.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			f.Close()
			root.Remove(filename)
		}
	}()
	h := sha256.New()
	info.Size, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(src, maxSize+1))
	var tooLarge *http.MaxBytesError
	if info.Size > maxSize || errors.As(err, &tooLarge) {
		return errRequestSize
	}
	if err != nil {
		return err
	}
	var ok bool
	info.Width, info.Height, ok = verifyFile(f, info.Size, info.Ext)
	if !ok {
		return errFileType
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	info.SHA256 = hex.EncodeToString(h.Sum(nil))
	success = true
	return nil
}
