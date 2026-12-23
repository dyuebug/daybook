//go:build !windows

package credentials

// 非 Windows 自行构建时依赖本地用户目录权限，需使用加密文件系统保护数据。
func protectConfig(data []byte) (string, error) { return string(data), nil }
func readConfig(raw string) ([]byte, error)     { return []byte(raw), nil }
