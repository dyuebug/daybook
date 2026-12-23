package credentials

import (
	"encoding/base64"
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const prefix = "dpapi:"

// 使用当前登录用户的 DPAPI，不申请机器级解密权限。输出必须在 LocalFree 前复制。
func transform(data []byte, protect bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("通知凭据为空")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, errors.New("无法访问通知凭据，请使用原 Windows 账户或重新配置")
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
func protectConfig(data []byte) (string, error) {
	encrypted, e := transform(data, true)
	if e != nil {
		return "", e
	}
	return prefix + base64.StdEncoding.EncodeToString(encrypted), nil
}
func readConfig(raw string) ([]byte, error) {
	encoded, ok := strings.CutPrefix(raw, prefix)
	if !ok {
		return []byte(raw), nil
	}
	data, e := base64.StdEncoding.DecodeString(encoded)
	if e != nil {
		return nil, e
	}
	return transform(data, false)
}
