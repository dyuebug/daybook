// Package webapi 统一接口的令牌比较、JSON 大小限制和错误响应。
package webapi

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

func Match(value, want string) bool {
	return want != "" && subtle.ConstantTimeCompare([]byte(value), []byte(want)) == 1
}

func Reply(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(value)
}

func Fail(w http.ResponseWriter, code int, message string) {
	w.WriteHeader(code)
	Reply(w, map[string]string{"error": message})
}

func Decode(w http.ResponseWriter, r *http.Request, v any) error {
	limit := int64(128 << 10)
	if r.URL.Path == "/api/assistant" && r.Method == "POST" {
		limit = 3 << 20 // 2 MiB 图片的 base64 与 JSON 包装
	}
	if (r.URL.Path == "/api/tasks/batch" || r.URL.Path == "/api/tasks/layout") && r.Method == "POST" {
		limit = 1 << 20 // 批量提交仅允许任务编号与版本，最多一万项。
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(&struct{}{}) != io.EOF {
		return errors.New("提交格式或内容长度有误")
	}
	return nil
}

// Result 保持普通写接口的成功响应与校验错误格式一致。
func Result(w http.ResponseWriter, value any, err error) {
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if value == nil {
		value = map[string]bool{"ok": true}
	}
	Reply(w, value)
}
