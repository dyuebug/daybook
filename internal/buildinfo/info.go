// Package buildinfo 维护四个可执行程序共用的发布标识。
package buildinfo

// 普通 go run / go build 不具备整套产物信息，保持明确的未标记值。
var (
	buildID         = "unknown"
	commit          = "unknown"
	builtAt         = "unknown"
	resourceVersion = "unknown"
	dirty           = "unknown"
)

type Info struct {
	Version         string `json:"version"`
	BuildID         string `json:"buildId"`
	Commit          string `json:"commit"`
	BuiltAt         string `json:"builtAt"`
	ResourceVersion string `json:"resourceVersion"`
	Dirty           *bool  `json:"dirty"`
}

func Current() Info {
	i := Info{Version: "3.0.0-dev", BuildID: buildID, Commit: commit, BuiltAt: builtAt, ResourceVersion: resourceVersion}
	if dirty == "true" || dirty == "false" {
		modified := dirty == "true"
		i.Dirty = &modified
	}
	return i
}

// Compare 检查发布批次。不同批次仅表示需要核对，不推断接口一定不兼容。
func Compare(frontend, backend Info) string {
	if frontend.Dirty != nil && backend.Dirty != nil && *frontend.Dirty != *backend.Dirty {
		return "mismatch"
	}
	status := "matched"
	for _, pair := range [][2]string{
		{frontend.Version, backend.Version},
		{frontend.BuildID, backend.BuildID},
		{frontend.ResourceVersion, backend.ResourceVersion},
		{frontend.Commit, backend.Commit},
		{frontend.BuiltAt, backend.BuiltAt},
	} {
		a, b := pair[0], pair[1]
		if a == "" || a == "unknown" || b == "" || b == "unknown" {
			status = "unknown"
		} else if a != b {
			return "mismatch"
		}
	}
	return status
}
