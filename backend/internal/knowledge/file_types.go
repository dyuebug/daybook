package knowledge

import (
	"archive/zip"
	"bufio"
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	_ "golang.org/x/image/webp"
)

var fileTypes = map[string]string{
	"png":      "image/png",
	"jpg":      "image/jpeg",
	"jpeg":     "image/jpeg",
	"gif":      "image/gif",
	"webp":     "image/webp",
	"txt":      "text/plain",
	"md":       "text/markdown",
	"markdown": "text/markdown",
	"pdf":      "application/pdf",
	"zip":      "application/zip",
	"doc":      "application/msword",
	"xls":      "application/vnd.ms-excel",
	"docx":     "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xlsx":     "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
}

// 扩展名只决定验证器。客户端声明的 Content-Type 不作为识别依据。
func verifyFile(f *os.File, size int64, ext string) (width, height int, ok bool) {
	if size <= 0 || fileTypes[ext] == "" {
		return 0, 0, false
	}
	r := io.NewSectionReader(f, 0, size)
	switch ext {
	case "txt", "md", "markdown":
		return 0, 0, textFile(r)
	case "zip", "docx", "xlsx":
		return 0, 0, zipFile(r, size, ext)
	case "doc", "xls":
		return 0, 0, officeFile(r, ext)
	case "pdf":
		var header [8]byte
		tail := make([]byte, min(size, 1024))
		_, err := r.ReadAt(header[:], 0)
		_, tailErr := r.ReadAt(tail, size-int64(len(tail)))
		return 0, 0, err == nil && tailErr == nil && bytes.HasPrefix(header[:], []byte("%PDF-")) && bytes.Contains(tail, []byte("%%EOF"))
	default:
		cfg, kind, err := image.DecodeConfig(r)
		if err != nil || fileTypes[ext] != "image/"+kind || cfg.Width < 1 || cfg.Height < 1 ||
			cfg.Width > 32768 || cfg.Height > 32768 || int64(cfg.Width)*int64(cfg.Height) > 64_000_000 {
			return 0, 0, false
		}
		return cfg.Width, cfg.Height, true
	}
}

func textFile(r io.Reader) bool {
	reader := bufio.NewReader(r)
	for {
		c, n, err := reader.ReadRune()
		if err != nil {
			return err == io.EOF
		}
		if c == 0 || c == utf8.RuneError && n == 1 {
			return false
		}
	}
}

// 只校验 ZIP 目录，不解压附件。OOXML 还须有对应主文档和内容类型目录项。
func zipFile(r io.ReaderAt, size int64, ext string) bool {
	var magic [4]byte
	if _, err := r.ReadAt(magic[:], 0); err != nil || (string(magic[:]) != "PK\x03\x04" && string(magic[:]) != "PK\x05\x06") {
		return false
	}
	z, err := zip.NewReader(r, size)
	if err != nil {
		return false
	}
	if ext == "zip" {
		return true
	}
	main := "word/document.xml"
	if ext == "xlsx" {
		main = "xl/workbook.xml"
	}
	var content, document bool
	for _, f := range z.File {
		if f.UncompressedSize64 == 0 {
			continue
		}
		switch f.Name {
		case "[Content_Types].xml":
			content = true
		case main:
			document = true
		}
	}
	return content && document
}

// 旧版 Word/Excel 共用 OLE 容器，按 128 字节对齐的目录项检查主数据流名称。
func officeFile(r io.Reader, ext string) bool {
	var header [512]byte
	if _, err := io.ReadFull(r, header[:]); err != nil || string(header[:8]) != "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1" {
		return false
	}
	reader := bufio.NewReader(r)
	var entry [128]byte
	for {
		if _, err := io.ReadFull(reader, entry[:]); err != nil {
			return false
		}
		length := int(entry[64])
		if entry[66] != 2 || length < 4 || length > 64 || length%2 != 0 {
			continue
		}
		name := strings.ReplaceAll(string(entry[:length]), "\x00", "")
		if ext == "doc" && name == "WordDocument" || ext == "xls" && (name == "Workbook" || name == "Book") {
			return true
		}
	}
}
