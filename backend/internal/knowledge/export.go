package knowledge

import (
	"archive/zip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"time"

	"daybook/backend/internal/webapi"
)

type bundle struct {
	docs  []markdownEntry
	files []attachment
}

func (b bundle) write(w io.Writer, dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	z := zip.NewWriter(w)
	for _, doc := range b.docs {
		md, err := z.Create(doc.name)
		if err != nil {
			return err
		}
		if _, err = io.WriteString(md, doc.body); err != nil {
			return err
		}
	}
	for _, a := range b.files {
		if !safeFile(a) {
			return errInput
		}
		entry, err := z.CreateHeader(&zip.FileHeader{Name: a.Path, Method: zip.Store})
		if err != nil {
			return err
		}
		f, err := root.Open(a.ID + "." + a.Ext)
		if err != nil {
			return err
		}
		h := sha256.New()
		n, err := io.Copy(io.MultiWriter(entry, h), io.LimitReader(f, a.Size+1))
		f.Close()
		if err != nil {
			return err
		}
		if n != a.Size || hex.EncodeToString(h.Sum(nil)) != a.SHA256 {
			return io.ErrUnexpectedEOF
		}
	}
	return z.Close()
}

func exportDocument(db *sql.DB, dir string, w http.ResponseWriter, r *http.Request) {
	value, err := execute(r.Context(), db, func(tx *sql.Tx) (any, error) {
		q := r.URL.Query()
		return exportBundle(tx, q.Get("id"), q.Get("linked") == "1")
	})
	if err == errBundleSize {
		webapi.Fail(w, 413, err.Error())
		return
	}
	if err != nil {
		replyError(w, err)
		return
	}
	serveBundle(value.(bundle), dir, w, r, 0)
}

func serveBundle(b bundle, dir string, w http.ResponseWriter, r *http.Request, limit int64) {
	// 打包结束才发送响应。磁盘异常时返回 JSON，避免把缺文件的 ZIP 当作成功备份。
	f, err := os.CreateTemp(dir, ".export-*")
	if err != nil {
		replyError(w, err)
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = b.write(f, dir); err != nil {
		webapi.Fail(w, 500, "无法打包，请检查附件完整性和磁盘空间")
		return
	}
	if size, err := f.Seek(0, io.SeekCurrent); err != nil {
		replyError(w, err)
		return
	} else if limit > 0 && size > limit {
		webapi.Fail(w, 413, errPortableSize.Error())
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="document.zip"`)
	w.Header().Set("Content-Type", "application/zip")
	http.ServeContent(w, r, "", time.Time{}, f)
}
