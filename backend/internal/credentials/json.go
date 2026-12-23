// Package credentials 保存受平台保护的 JSON，并兼容历史明文配置。
package credentials

import (
	"encoding/json"
)

func Encode(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return protectConfig(data)
}

func Decode(raw string, target any) error {
	data, err := readConfig(raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}
