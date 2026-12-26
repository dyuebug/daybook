package knowledge

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"

	"daybook/backend/internal/webapi"
)

const maxFileSize = 32 << 20

// 每个请求只接收一个文件，其他表单项也有独立限制。客户端断开后由调用方清理临时结果。
func receiveFile(root *os.Root, w http.ResponseWriter, r *http.Request, id string, info *storedFile, fields map[string]string) error {
	const maxRequest = maxFileSize + 64<<10
	if r.ContentLength > maxRequest {
		return errRequestSize
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequest)
	reader, err := r.MultipartReader()
	if err != nil {
		return errInput
	}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			if info.SHA256 == "" {
				return errInput
			}
			return nil
		}
		if err != nil {
			var large *http.MaxBytesError
			if errors.As(err, &large) {
				return errRequestSize
			}
			return errInput
		}
		key := part.FormName()
		switch key {
		case "file":
			if info.SHA256 != "" {
				return errInput
			}
			info.Name, info.Ext, err = fileName(part.FileName())
			if err != nil {
				return err
			}
			if err = writeFile(root, id+"."+info.Ext, part, maxFileSize, info); err != nil {
				return err
			}
		case "instanceId", "userId", "documentId":
			if _, seen := fields[key]; seen || part.FileName() != "" {
				return errInput
			}
			val, err := io.ReadAll(io.LimitReader(part, 257))
			if err != nil || len(val) > 256 {
				return errInput
			}
			fields[key] = string(val)
		default:
			return errInput
		}
	}
}

func uploadFile(db *sql.DB, dir string, w http.ResponseWriter, r *http.Request) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		replyError(w, err)
		return
	}
	defer root.Close()
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		webapi.Fail(w, 500, "无法生成附件 ID")
		return
	}
	id := hex.EncodeToString(nonce[:])
	var info storedFile
	fields := map[string]string{}
	err = receiveFile(root, w, r, id, &info, fields)
	committed := false
	defer func() {
		if !committed && info.SHA256 != "" {
			root.Remove(id + "." + info.Ext)
		}
	}()
	if err == errFileType {
		webapi.Fail(w, 400, err.Error())
		return
	}
	if err != nil {
		replyError(w, err)
		return
	}
	now := time.Now().UnixMilli()
	_, err = execute(r.Context(), db, func(tx *sql.Tx) (any, error) {
		actual, err := readScope(tx)
		if err != nil {
			return nil, err
		}
		if err = (scope{fields["instanceId"], fields["userId"]}).checkScope(actual); err != nil {
			return nil, err
		}
		if doc := fields["documentId"]; doc != "" {
			n, err := node(tx, doc, false)
			if err != nil {
				return nil, err
			}
			if n.Kind != "document" {
				return nil, errInput
			}
		}
		_, err = tx.Exec(`INSERT INTO kb_attachments(id,name,ext,mime,size,sha256,width,height,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?)`, id, info.Name, info.Ext, fileTypes[info.Ext], info.Size, info.SHA256, info.Width, info.Height, now, now)
		return nil, err
	})
	if err != nil {
		replyError(w, err)
		return
	}
	committed = true
	webapi.Reply(w, map[string]any{
		"id": id, "name": info.Name, "ext": info.Ext, "mime": fileTypes[info.Ext], "size": info.Size, "width": info.Width, "height": info.Height,
		"path": "assets/" + id + "." + info.Ext, "createdAt": now, "updatedAt": now,
	})
}

func downloadFile(db *sql.DB, dir string, w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	var name, ext string
	var size int64
	err := db.QueryRowContext(r.Context(), `SELECT name,ext,size FROM kb_attachments WHERE id=? AND deleted_at IS NULL`, id).Scan(&name, &ext, &size)
	if err != nil {
		replyError(w, err)
		return
	}
	if len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" || fileTypes[ext] == "" {
		replyError(w, errInput)
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		replyError(w, err)
		return
	}
	defer root.Close()
	file, err := root.Open(id + "." + ext)
	if err != nil {
		if os.IsNotExist(err) {
			webapi.Fail(w, 404, "附件文件不存在")
		} else {
			replyError(w, err)
		}
		return
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() != size {
		webapi.Fail(w, 500, "附件文件异常，请核对备份")
		return
	}
	disposition := "attachment"
	if strings.HasPrefix(fileTypes[ext], "image/") && r.URL.Query().Get("download") != "1" {
		disposition = "inline"
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": name}))
	w.Header().Set("Content-Type", fileTypes[ext])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	http.ServeContent(w, r, "", time.Time{}, file)
}
