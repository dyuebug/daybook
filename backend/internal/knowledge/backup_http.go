package knowledge

import (
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"daybook/backend/internal/webapi"
)

func ServeKnowledge(db *sql.DB, dir string, local bool, w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/knowledge/backups") {
		if dir == "" {
			replyError(w, errInput)
			return
		}
		backupHTTP(db, dir, local, w, r)
		return
	}
	if !knowledgeGate.TryRLock() {
		backupError(w, errBackupBusy)
		return
	}
	defer knowledgeGate.RUnlock()
	// 进度只返回随机任务的内存计数，避免等待正在写入的唯一 SQLite 连接。
	if r.Method == "GET" && r.URL.Path == "/api/knowledge/import/progress" {
		importHTTP(db, dir, w, r)
		return
	}
	if _, err := checkInstance(db, w, r); err != nil {
		replyError(w, err)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/knowledge/integrity" {
		integrityHTTP(db, dir, local, w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/knowledge/portable") {
		portableHTTP(db, dir, w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/knowledge/import") {
		importHTTP(db, dir, w, r)
		return
	}
	serveBusiness(db, dir, w, r)
}

func checkInstance(db *sql.DB, w http.ResponseWriter, r *http.Request) (string, error) {
	var instance string
	if err := db.QueryRowContext(r.Context(), "SELECT instance_id FROM kb_scope WHERE id=1").Scan(&instance); err != nil {
		return "", err
	}
	sent := r.Header.Get("X-KB-Instance")
	if sent != "" && sent != instance || sent == "" && r.Method == "POST" && strings.HasPrefix(instance, "restored-") {
		return "", errScope
	}
	w.Header().Set("X-KB-Instance", instance)
	return instance, nil
}

func backupError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errBackupBusy):
		webapi.Fail(w, 503, errBackupBusy.Error())
	case errors.Is(err, errBackupChanged):
		webapi.Fail(w, 409, errBackupChanged.Error())
	case errors.Is(err, errArchive), errors.Is(err, errBackupFile):
		webapi.Fail(w, 400, err.Error())
	default:
		replyError(w, err)
	}
}

func storedBackupPath(base, id string) (string, error) {
	if !backupName.MatchString(id) {
		return "", errInput
	}
	path := filepath.Join(base, id)
	f, err := os.Lstat(path)
	if err != nil || !f.Mode().IsRegular() || f.Size() > maxBackupBytes {
		return "", errArchive
	}
	return path, nil
}

type backupRequest struct {
	ID      string `json:"id"`
	Note    string `json:"note"`
	Confirm string `json:"confirm"`
	Token   string `json:"token"`
	Enabled bool   `json:"enabled"`
	Hours   int    `json:"hours"`
	Keep    int    `json:"keep"`
}

func backupHTTP(db *sql.DB, assets string, local bool, w http.ResponseWriter, r *http.Request) {
	base := backupDir(assets)
	action := strings.TrimPrefix(r.URL.Path, "/api/knowledge/backups")
	var p backupRequest
	var source string
	if r.Method == http.MethodPost {
		if (action == "/preview" || action == "/restore") && strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			r.Body = http.MaxBytesReader(w, r.Body, maxBackupBytes+65536)
			err := r.ParseMultipartForm(1 << 20)
			if r.MultipartForm != nil {
				defer r.MultipartForm.RemoveAll()
			}
			if err != nil || len(r.MultipartForm.File["file"]) != 1 {
				replyError(w, errInput)
				return
			}
			p.Confirm = r.PostForm.Get("confirm")
			p.Token = r.PostForm.Get("token")
			upload, _, err := r.FormFile("file")
			if err != nil {
				replyError(w, errInput)
				return
			}
			defer upload.Close()
			if os.MkdirAll(base, 0700) != nil {
				replyError(w, errArchive)
				return
			}
			tmp, err := os.CreateTemp(base, ".upload-")
			if err != nil {
				replyError(w, err)
				return
			}
			defer os.Remove(tmp.Name())
			n, err := io.Copy(tmp, io.LimitReader(backupReader{r.Context(), upload}, maxBackupBytes+1))
			if closeErr := tmp.Close(); closeErr != nil || err != nil || n > maxBackupBytes {
				replyError(w, errRequestSize)
				return
			}
			source = tmp.Name()
		} else if webapi.Decode(w, r, &p) != nil {
			replyError(w, errInput)
			return
		}
	}
	if r.Method == "GET" && action == "/download" {
		if _, err := checkInstance(db, w, r); err != nil {
			replyError(w, err)
			return
		}
		path, err := storedBackupPath(base, r.URL.Query().Get("id"))
		if err != nil {
			backupError(w, err)
			return
		}
		w.Header().Set("Content-Disposition", "attachment; filename="+filepath.Base(path))
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Cache-Control", "private, no-store")
		http.ServeFile(w, r, path)
		return
	}
	var stage *stagedBackup
	if r.Method == "POST" && (action == "/preview" || action == "/restore") {
		if source == "" {
			path, err := storedBackupPath(base, p.ID)
			if err != nil {
				backupError(w, err)
				return
			}
			source = path
		}
		s, err := prepareBackupContext(r.Context(), source, base)
		if err != nil {
			backupError(w, err)
			return
		}
		defer s.close()
		stage = s
	}
	// 慢客户端传输和临时库校验都在加锁前完成。独占操作不与保存、附件清理或上传交错。
	if r.Method == "POST" && action != "/preview" {
		if !knowledgeGate.TryLock() {
			backupError(w, errBackupBusy)
			return
		}
		defer knowledgeGate.Unlock()
	} else {
		if !knowledgeGate.TryRLock() {
			backupError(w, errBackupBusy)
			return
		}
		defer knowledgeGate.RUnlock()
	}
	instance, err := checkInstance(db, w, r)
	if err != nil {
		replyError(w, err)
		return
	}
	var result any
	switch r.Method + " " + action {
	case "GET ":
		var rows []backupInfo
		var policy backupPolicy
		if rows, err = listBackups(base); err == nil {
			policy, err = getPolicy(base)
		}
		result = map[string]any{"items": rows, "policy": policy, "local": local}
	case "POST /policy":
		var policy backupPolicy
		if policy, err = getPolicy(base); err == nil {
			policy.Enabled = p.Enabled
			policy.Hours = p.Hours
			policy.Keep = p.Keep
			err = writePolicy(base, policy)
			result = policy
		}
	case "POST /create":
		result, err = createBackup(r.Context(), db, assets, "manual", p.Note)
	case "POST /project":
		if !local {
			webapi.Fail(w, 403, "仅本机可创建整项目快照")
			return
		}
		if p.Confirm != "项目快照" {
			err = errInput
			break
		}
		var name string
		name, err = projectSnapshot(r.Context(), db, assets)
		result = map[string]string{"directory": "knowledge-backups/project/" + name}
	case "POST /delete":
		if p.Confirm != "删除备份" {
			err = errInput
			break
		}
		var path string
		path, err = storedBackupPath(base, p.ID)
		if err == nil {
			err = os.Remove(path)
		}
		result = map[string]bool{"deleted": err == nil}
	case "POST /preview", "POST /restore":
		result, err = inspectOrRestore(db, assets, r, stage, p, instance, action == "/restore")
	default:
		err = sql.ErrNoRows
	}
	if err != nil {
		backupError(w, err)
		return
	}
	webapi.Reply(w, result)
}

func inspectOrRestore(db *sql.DB, assets string, r *http.Request, s *stagedBackup, p backupRequest, instance string, restore bool) (any, error) {
	if restore && (p.Confirm != "恢复知识库" || p.Token == "") {
		return nil, errInput
	}
	var key string
	value, err := execute(r.Context(), db, func(tx *sql.Tx) (any, error) {
		digest, e := snapshotDigest(tx)
		if e != nil {
			return nil, e
		}
		key = previewKey(instance, digest, s.meta)
		return backupStats(tx)
	})
	if err != nil {
		return nil, err
	}
	if !restore {
		var identity scope
		if err := db.QueryRow("SELECT instance_id,user_id FROM kb_scope WHERE id=1").Scan(&identity.InstanceID, &identity.UserID); err != nil {
			return nil, err
		}
		return map[string]any{"backup": s.meta, "current": value, "token": key, "scope": identity}, nil
	}
	if p.Token != key {
		return nil, errBackupChanged
	}
	safety, err := restoreSnapshot(r.Context(), db, assets, s, p.Token, instance)
	if err != nil {
		return nil, err
	}
	return map[string]any{"restored": true, "safety": safety}, nil
}
