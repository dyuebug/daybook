package weixin

import (
	"bytes"
	"context"
	"crypto/aes"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

const maxMedia = 2 << 20

type media struct {
	URL   string `json:"full_url"`
	Query string `json:"encrypt_query_param"`
	Key   string `json:"aes_key"`
}

func (m media) downloadURL() string {
	if m.URL != "" {
		u, err := url.Parse(m.URL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" ||
			!strings.HasSuffix(u.Host, ".cdn.weixin.qq.com") || !strings.HasPrefix(u.Path, "/c2c/") || path.Clean(u.Path) != u.Path {
			return ""
		}
		return m.URL
	}
	if m.Query == "" {
		return ""
	}
	return "https://novac2c.cdn.weixin.qq.com/c2c/download?encrypted_query_param=" + url.QueryEscape(m.Query)
}

// 仅用于微信协议附件互通。图片优先使用 image_item.aeskey，兼容两种 media.aes_key 编码。
func decodeMedia(data []byte, imageKey, mediaKey string) []byte {
	var key []byte
	var err error
	if imageKey != "" {
		key, err = hex.DecodeString(imageKey)
	} else {
		key, err = base64.StdEncoding.DecodeString(mediaKey)
		if err == nil && len(key) == 32 {
			key, err = hex.DecodeString(string(key))
		}
	}
	if err != nil || len(key) != 16 || len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	for i := 0; i < len(data); i += aes.BlockSize {
		block.Decrypt(data[i:], data[i:])
	}
	pad := int(data[len(data)-1])
	if pad == 0 || pad > aes.BlockSize || !bytes.Equal(data[len(data)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
		return nil
	}
	return data[:len(data)-pad]
}

func (c Client) attachment(ctx context.Context, part item) (string, string, []byte) {
	m, name := part.File.Media, path.Base(strings.ReplaceAll(part.File.Name, "\\", "/"))
	imageKey := ""
	if part.Type == 2 {
		m, name, imageKey = part.Image.Media, "微信图片", part.Image.AESKey
	}
	if name == "." || name == ".." || name == "/" || len(name) > 255 || strings.ContainsAny(name, "\r\n\x00") {
		name = "微信附件"
	}
	dest := m.downloadURL()
	if dest == "" || len(dest) > 8192 {
		return name, "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", dest, nil)
	if err != nil {
		return name, "", nil
	}
	data, err := c.read(req, maxMedia+aes.BlockSize)
	if err != nil {
		return name, "", nil
	}
	if imageKey != "" || m.Key != "" {
		data = decodeMedia(data, imageKey, m.Key)
	}
	if len(data) == 0 || len(data) > maxMedia {
		return name, "", nil
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		if part.Type == 2 {
			name += "." + strings.TrimPrefix(mime, "image/")
		}
		return name, mime, data
	}
	if part.Type == 4 && utf8.Valid(data) && bytes.IndexByte(data, 0) < 0 {
		return name, "text/plain", data
	}
	return name, "", nil
}
