package knowledge

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"daybook/backend/internal/webapi"
)

type operation func(*sql.Tx) (any, error)

// 在获取唯一数据库连接之前读完请求体，避免慢客户端阻塞其他业务。
func post[P, R any](w http.ResponseWriter, r *http.Request, fn func(*sql.Tx, P) (R, error)) (operation, error) {
	var p P
	limit := int64(128 << 10)
	switch r.URL.Path {
	case "/api/knowledge/documents/save", "/api/knowledge/documents/create", "/api/knowledge/notes/save", "/api/knowledge/templates/save":
		limit = 6*maxBody + (128 << 10) // JSON 控制字符最多展开为六字节
	case "/api/knowledge/nodes/reorder", "/api/knowledge/pins/reorder":
		limit = 2 << 20
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(&p)
	if err == nil {
		err = decoder.Decode(new(any))
		if err == io.EOF {
			return func(tx *sql.Tx) (any, error) { return fn(tx, p) }, nil
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return nil, errRequestSize
	}
	return nil, errInput
}

func route(w http.ResponseWriter, r *http.Request) (operation, error) {
	q := r.URL.Query()
	id := q.Get("id")
	switch r.Method + " " + r.URL.Path {
	case "POST /api/knowledge/links/organize":
		return post(w, r, organizeLink)
	case "GET /api/knowledge/graph":
		return graphRoute(r)
	case "GET /api/knowledge/stats":
		return statsRoute(r)
	case "POST /api/knowledge/books/archive":
		return post(w, r, archiveBook)
	case "GET /api/knowledge/templates":
		return listTemplates, nil
	case "POST /api/knowledge/templates/save":
		return post(w, r, saveTemplate)
	case "POST /api/knowledge/templates/delete":
		return post(w, r, deleteTemplate)
	case "POST /api/knowledge/templates/favorite":
		return post(w, r, favoriteTemplate)
	case "GET /api/knowledge/attachments":
		return func(tx *sql.Tx) (any, error) { return listAttachments(tx, q) }, nil
	case "GET /api/knowledge/attachment":
		return func(tx *sql.Tx) (any, error) {
			return scanAttachment(tx.QueryRow("SELECT "+attachmentColumns+" FROM kb_attachments a WHERE id=? AND deleted_at IS NULL", id))
		}, nil
	case "GET /api/knowledge/attachments/refs":
		return func(tx *sql.Tx) (any, error) { return attachmentRefs(tx, id) }, nil
	case "POST /api/knowledge/attachments/delete":
		return post(w, r, markRemoval)
	case "GET /api/knowledge/books":
		return func(tx *sql.Tx) (any, error) { return books(tx, q.Get("deleted") == "1") }, nil
	case "GET /api/knowledge/scope":
		return func(tx *sql.Tx) (any, error) { return readScope(tx) }, nil
	case "GET /api/knowledge/book":
		return func(tx *sql.Tx) (any, error) { return book(tx, id, false) }, nil
	case "GET /api/knowledge/node":
		return func(tx *sql.Tx) (any, error) { return node(tx, id, false) }, nil
	case "GET /api/knowledge/document":
		return func(tx *sql.Tx) (any, error) { return document(tx, id) }, nil
	case "GET /api/knowledge/history":
		return func(tx *sql.Tx) (any, error) { return history(tx, id) }, nil
	case "GET /api/knowledge/version":
		rev, err := strconv.ParseInt(q.Get("revision"), 10, 64)
		if err != nil || rev <= 0 {
			return nil, errInput
		}
		return func(tx *sql.Tx) (any, error) { return version(tx, id, rev) }, nil
	case "GET /api/knowledge/tree":
		return func(tx *sql.Tx) (any, error) { return tree(tx, q.Get("bookId"), q.Get("parentId")) }, nil
	case "GET /api/knowledge/trash":
		return func(tx *sql.Tx) (any, error) { return deletedNodes(tx, q.Get("bookId")) }, nil
	case "POST /api/knowledge/books/save":
		return post(w, r, saveBook)
	case "POST /api/knowledge/books/delete":
		return post(w, r, bookVisibility(false))
	case "POST /api/knowledge/books/restore":
		return post(w, r, bookVisibility(true))
	case "POST /api/knowledge/folders/create":
		return post(w, r, createFolder)
	case "POST /api/knowledge/documents/create":
		return post(w, r, createRequested)
	case "POST /api/knowledge/documents/save":
		return post(w, r, saveDocument)
	case "POST /api/knowledge/documents/restore-version":
		return post(w, r, restoreVersion)
	case "POST /api/knowledge/nodes/rename":
		return post(w, r, rename)
	case "POST /api/knowledge/nodes/copy":
		return post(w, r, duplicateNode)
	case "POST /api/knowledge/nodes/move":
		return post(w, r, move)
	case "POST /api/knowledge/nodes/reorder":
		return post(w, r, reorder)
	case "POST /api/knowledge/nodes/delete":
		return post(w, r, deleteNode)
	case "POST /api/knowledge/nodes/restore":
		return post(w, r, restoreNode)
	}
	switch {
	case strings.HasPrefix(r.URL.Path, "/api/knowledge/recycle"):
		return recycleRoute(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/knowledge/note"):
		return noteRoute(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/knowledge/links"):
		return linkRoute(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/knowledge/daily"):
		return dailyRoute(w, r)
	}
	return discoveryRoute(w, r)
}

func execute(ctx context.Context, db *sql.DB, op operation) (any, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result, err := op(tx)
	if err != nil {
		return nil, err
	}
	return result, tx.Commit()
}

var errRequestSize = errors.New("请求内容过大")

func replyError(w http.ResponseWriter, err error) {
	var dbErr interface{ Code() int }
	switch {
	case errors.Is(err, errDailyHidden):
		w.WriteHeader(409)
		webapi.Reply(w, map[string]string{"code": "DAILY_HIDDEN", "error": err.Error()})
	case errors.Is(err, errDailyZone), errors.Is(err, errDailyBook):
		webapi.Fail(w, 400, err.Error())
	case err == errTagExists:
		w.WriteHeader(http.StatusConflict)
		webapi.Reply(w, map[string]string{"code": "TAG_EXISTS", "error": err.Error()})
	case err == errProtected || err == errRemoved:
		w.WriteHeader(http.StatusConflict)
		webapi.Reply(w, map[string]string{"code": "ATTACHMENT_CONFLICT", "error": err.Error()})
	case errors.Is(err, sql.ErrNoRows):
		webapi.Fail(w, 404, "知识库、节点或接口不存在")
	case err == errConflict || err == errTree || err == errRestore || err == errScope:
		code := "REVISION_CONFLICT"
		if err == errTree {
			code = "TREE_CONFLICT"
		}
		if err == errRestore {
			code = "RESTORE_CONFLICT"
		}
		if err == errScope {
			code = "SCOPE_CONFLICT"
		}
		w.WriteHeader(409)
		webapi.Reply(w, map[string]string{"error": err.Error(), "code": code})
	case err == errInput || err == errParent || err == errCycle || err == errDepth || err == errLinkPosition:
		webapi.Fail(w, 400, err.Error())
	case err == errSize || err == errRequestSize:
		webapi.Fail(w, 413, err.Error())
	case errors.As(err, &dbErr) && (dbErr.Code()&255 == 5 || dbErr.Code()&255 == 6):
		webapi.Fail(w, 503, "数据库繁忙，请稍后重试")
	default:
		webapi.Fail(w, 500, "知识库操作失败，请稍后重试")
	}
}

// ServeHTTP 由统一的 webapi.Guard 校验本机和配对访问。
func ServeHTTP(db *sql.DB, dir string, w http.ResponseWriter, r *http.Request) {
	ServeKnowledge(db, dir, false, w, r)
}

func serveBusiness(db *sql.DB, dir string, w http.ResponseWriter, r *http.Request) {
	switch r.Method + " " + r.URL.Path {
	case "POST /api/knowledge/attachments/upload":
		uploadFile(db, dir, w, r)
		return
	case "GET /api/knowledge/attachments/file":
		downloadFile(db, dir, w, r)
		return
	case "GET /api/knowledge/documents/export":
		exportDocument(db, dir, w, r)
		return
	}
	op, err := route(w, r)
	if err != nil {
		replyError(w, err)
		return
	}
	value, err := execute(r.Context(), db, op)
	if err != nil {
		replyError(w, err)
		return
	}
	if files, ok := value.([]attachment); ok {
		if err = finishRemoval(db, dir, files); err != nil {
			webapi.Fail(w, 500, "部分文件删除未完成，请刷新附件管理并重试")
			return
		}
		value = map[string]int{"deleted": len(files)}
	}
	webapi.Reply(w, value)
}
