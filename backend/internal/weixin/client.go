// Package weixin 通过微信 ClawBot iLink 接入扫码人的私聊。
// 对照 Tencent/openclaw-weixin ffc7ae1 的 auth/login-qr、api 和 messaging。
package weixin

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	base     = "https://ilinkai.weixin.qq.com"
	pollWait = 35 * time.Second
)

var (
	ErrExpired = errors.New("微信授权已失效，请重新扫码")
	errReply   = errors.New("微信服务响应无效，请重试")
	apiHost    = regexp.MustCompile(`^https://ilink[a-z0-9-]*\.(weixin\.qq\.com|wechat\.com)/?$`)
	pin        = regexp.MustCompile(`^[0-9]{1,12}$`)
)

type Client struct {
	transport       http.RoundTripper
	AllowAttachment func() bool
}

type Account struct {
	Token, BaseURL, BotID, UserID string
}

type Login struct {
	Code, QR, Status, BaseURL string
	Account                   Account `json:"-"`
	VerifyCode                string  `json:"-"`
}

type Message struct {
	ID, From, ContextToken, Text, Name, MIME string
	Data                                     []byte
}

func (c Client) read(req *http.Request, limit int64) ([]byte, error) {
	client := http.Client{
		Transport:     c.transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		// 原始网络错误可能包含二维码和验证信息。
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
		return nil, errors.New("无法连接微信服务，请检查网络")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 && req.Header.Get("Authorization") != "" {
		return nil, ErrExpired
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("微信服务返回 HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errReply
	}
	return b, nil
}

func (c Client) call(ctx context.Context, timeout time.Duration, host, path, token string, payload, result any) error {
	if !apiHost.MatchString(host) {
		return errors.New("微信接入地址无效")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	method := http.MethodGet
	var body []byte
	if payload != nil {
		method = http.MethodPost
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return errReply
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimSuffix(host, "/")+"/ilink/bot/"+path, bytes.NewReader(body))
	if err != nil {
		return errReply
	}
	req.Header.Set("iLink-App-Id", "bot")
	req.Header.Set("iLink-App-ClientVersion", "196608") // 3.0.0
	if payload != nil {
		var random [4]byte
		rand.Read(random[:])
		uin := fmt.Sprint(binary.BigEndian.Uint32(random[:]))
		req.Header.Set("X-WECHAT-UIN", base64.StdEncoding.EncodeToString([]byte(uin)))
		req.Header.Set("AuthorizationType", "ilink_bot_token")
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	data, err := c.read(req, 2<<20)
	if err != nil {
		return err
	}
	// 官方 sendmessage 允许成功响应体为空。
	if len(bytes.TrimSpace(data)) == 0 && path == "sendmessage" {
		return nil
	}
	var meta struct{ Ret, ErrCode int }
	if json.Unmarshal(data, &meta) != nil || bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return errReply
	}
	if meta.Ret == -14 || meta.ErrCode == -14 {
		return ErrExpired
	}
	if meta.Ret != 0 || meta.ErrCode != 0 {
		return fmt.Errorf("微信请求未受理（%d/%d）", meta.Ret, meta.ErrCode)
	}
	if result != nil && json.Unmarshal(data, result) != nil {
		return errReply
	}
	return nil
}

func (c Client) Start(ctx context.Context) (Login, error) {
	var qr struct {
		Code string `json:"qrcode"`
		QR   string `json:"qrcode_img_content"`
	}
	err := c.call(ctx, 12*time.Second, base, "get_bot_qrcode?bot_type=3", "", map[string][]string{"local_token_list": {}}, &qr)
	if err != nil {
		return Login{}, err
	}
	u, err := url.Parse(qr.QR)
	if err != nil || u.Scheme != "https" || u.User != nil || !(u.Host == "weixin.qq.com" || strings.HasSuffix(u.Host, ".weixin.qq.com") || strings.HasSuffix(u.Host, ".wechat.com")) ||
		qr.Code == "" || len(qr.Code) > 4096 || len(qr.QR) > 2048 {
		return Login{}, errReply
	}
	return Login{Code: qr.Code, QR: qr.QR, BaseURL: base, Status: "wait"}, nil
}

func (c Client) Poll(ctx context.Context, login Login) (Login, error) {
	var reply struct {
		Status, BaseURL string
		Redirect        string `json:"redirect_host"`
		Token           string `json:"bot_token"`
		UserID          string `json:"ilink_user_id"`
		BotID           string `json:"ilink_bot_id"`
	}
	path := "get_qrcode_status?qrcode=" + url.QueryEscape(login.Code)
	if login.VerifyCode != "" {
		if !pin.MatchString(login.VerifyCode) {
			return Login{}, errors.New("请输入微信显示的数字配对码")
		}
		path += "&verify_code=" + login.VerifyCode
		login.VerifyCode = ""
	}
	err := c.call(ctx, pollWait, login.BaseURL, path, "", nil, &reply)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return login, nil
	}
	if err != nil {
		return login, err
	}
	login.Status = reply.Status
	switch reply.Status {
	case "wait", "scaned", "expired":
	case "need_verifycode", "confirmed_but_need_verifycode":
		login.Status = "need_verifycode"
	case "verify_code_blocked":
		return Login{}, errors.New("验证次数过多，请稍后重新扫码")
	case "binded_redirect":
		return Login{}, errors.New("该账号已绑定，请在微信中查看连接")
	case "scaned_but_redirect":
		login.BaseURL = "https://" + reply.Redirect
		if !apiHost.MatchString(login.BaseURL) {
			return Login{}, errReply
		}
		login.Status = "scaned"
	case "confirmed":
		if reply.BaseURL == "" {
			reply.BaseURL = login.BaseURL
		}
		if !apiHost.MatchString(reply.BaseURL) || reply.Token == "" || reply.BotID == "" || reply.UserID == "" {
			return Login{}, errReply
		}
		login.Account = Account{Token: reply.Token, BaseURL: reply.BaseURL, BotID: reply.BotID, UserID: reply.UserID}
		login.QR, login.Code = "", ""
	default:
		return Login{}, errReply
	}
	return login, nil
}
