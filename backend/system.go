package backend

import (
	"net/http"

	"daybook/backend/internal/webapi"
	"daybook/internal/apierror"
	"daybook/internal/buildinfo"
)

// 只返回实际监听的端口和服务能力，不公开主机、证书、路径或配对信息。
type shareStatus struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port"`
	Web     bool `json:"web"`
}

// 仅 storage 查询 SQLite。主连接排队时仍可读取状态、作业及版本。
func (a *App) system(w http.ResponseWriter, r *http.Request) {
	if !a.local {
		apierror.Reply(w, 403, apierror.Forbidden, "仅本机可查看系统诊断")
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		apierror.Reply(w, 405, apierror.Invalid, "系统诊断只支持读取")
		return
	}
	switch r.URL.Path {
	case "/api/system/version":
		info := buildinfo.Current()
		if a.devResources != "" {
			info.ResourceVersion = a.devResources
		}
		webapi.Reply(w, info)
	case "/api/system/jobs":
		webapi.Reply(w, map[string]any{"jobs": a.jobs.Snapshot()})
	case "/api/system/status":
		stats := a.db.Stats()
		failures := 0
		for _, job := range a.jobs.Snapshot() {
			if job.ConsecutiveFailures > 0 {
				failures++
			}
		}
		webapi.Reply(w, map[string]any{"failedJobs": failures, "sharing": a.sharing, "database": map[string]any{
			"maxOpen": stats.MaxOpenConnections, "inUse": stats.InUse, "waitCount": stats.WaitCount, "waitMs": stats.WaitDuration.Milliseconds(),
		}})
	case "/api/system/storage":
		a.storageInfo(w, r)
	default:
		apierror.Reply(w, 404, apierror.NotFound, "诊断项不存在")
	}
}
