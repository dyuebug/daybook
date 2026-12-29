// Package apierror 为新增接口提供固定的错误分类。旧接口保留原有响应。
package apierror

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
)

type Code string

const (
	Invalid          Code = "INVALID"
	NotFound         Code = "NOT_FOUND"
	Forbidden        Code = "FORBIDDEN"
	InstanceConflict Code = "INSTANCE_CONFLICT"
	VersionConflict  Code = "VERSION_CONFLICT"
	RequestConflict  Code = "REQUEST_CONFLICT"
	Timeout          Code = "TIMEOUT"
	Internal         Code = "INTERNAL"
	Unavailable      Code = "UNAVAILABLE"
)

// Classify 只根据可识别的错误类型分类，避免解析或暴露业务错误原文。
func Classify(err error) Code {
	var timeout interface{ Timeout() bool }
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return Timeout
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, os.ErrNotExist):
		return NotFound
	case errors.Is(err, os.ErrPermission):
		return Forbidden
	case errors.Is(err, sql.ErrConnDone), errors.Is(err, context.Canceled):
		return Unavailable
	default:
		return Internal
	}
}

func Reply(w http.ResponseWriter, status int, code Code, publicMessage string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": string(code), "error": publicMessage})
}
