package weixin

import (
	"bytes"
	"context"
	"crypto/aes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type responder func(*http.Request) string

func (r responder) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(r(req))), Header: http.Header{}, Request: req}, nil
}

var account = Account{Token: "fake-token", BaseURL: base, BotID: "bot", UserID: "owner"}

func TestLogin(t *testing.T) {
	step := 0
	client := Client{transport: responder(func(req *http.Request) string {
		step++
		if req.Header.Get("Authorization") != "" || req.Header.Get("iLink-App-Id") != "bot" {
			t.Fatal("unexpected login headers")
		}
		if step == 1 {
			if req.Method != "POST" || req.URL.Path != "/ilink/bot/get_bot_qrcode" || req.URL.Query().Get("bot_type") != "3" {
				t.Fatal("start request")
			}
			return `{"qrcode":"A?&B","qrcode_img_content":"https://ilinkai.weixin.qq.com/ilink/q/fixture"}`
		}
		if req.Method != "GET" || req.URL.Query().Get("qrcode") != "A?&B" {
			t.Fatal("poll request")
		}
		switch step {
		case 2:
			return `{"status":"scaned_but_redirect","redirect_host":"ilinkai2.weixin.qq.com"}`
		case 3:
			if req.URL.Host != "ilinkai2.weixin.qq.com" {
				t.Fatal("redirect ignored")
			}
			return `{"status":"confirmed_but_need_verifycode"}`
		case 4:
			if req.URL.Query().Get("verify_code") != "012345" {
				t.Fatal("verification missing")
			}
			return `{"status":"confirmed","bot_token":"fake-token","ilink_user_id":"owner","ilink_bot_id":"bot","baseurl":"https://ilinkai.weixin.qq.com"}`
		}
		t.Fatal("unexpected poll")
		return ""
	})}
	ctx := context.Background()
	login, err := client.Start(ctx)
	if err != nil || login.Status != "wait" || login.QR == "" {
		t.Fatal("missing QR")
	}
	for _, want := range []string{"scaned", "need_verifycode", "confirmed"} {
		if login.Status == "need_verifycode" {
			login.VerifyCode = "012345"
		}
		login, err = client.Poll(ctx, login)
		if err != nil || login.Status != want {
			t.Fatalf("expected %s, got error %v", want, err)
		}
	}
	if login.Account != account || login.VerifyCode != "" || login.Code != "" || login.QR != "" {
		t.Fatal("invalid login result")
	}
}

func TestDirectMessages(t *testing.T) {
	call := 0
	client := Client{transport: responder(func(req *http.Request) string {
		call++
		if req.URL.Host == "novac2c.cdn.weixin.qq.com" {
			if req.Header.Get("Authorization") != "" || req.URL.Query().Get("encrypted_query_param") != "a&b" {
				t.Fatal("invalid CDN request")
			}
			return "学习资料"
		}
		if req.Header.Get("Authorization") != "Bearer fake-token" || req.Header.Get("X-WECHAT-UIN") == "" {
			t.Fatal("missing bot headers")
		}
		var body struct {
			Cursor string `json:"get_updates_buf"`
			Msg    struct {
				To      string `json:"to_user_id"`
				Context string `json:"context_token"`
				Items   []item `json:"item_list"`
			}
		}
		if json.NewDecoder(req.Body).Decode(&body) != nil {
			t.Fatal("invalid body")
		}
		switch req.URL.Path {
		case "/ilink/bot/getupdates":
			if body.Cursor != "prev" {
				t.Fatal("lost cursor")
			}
			return `{"ret":0,"get_updates_buf":"next","msgs":[
				{"message_type":2,"from_user_id":"owner","message_id":2,"item_list":[{"type":1,"text_item":{"text":"echo"}}]},
				{"message_type":1,"from_user_id":"other","message_id":3,"item_list":[{"type":2,"image_item":{"media":{"encrypt_query_param":"ignored"}}}]},
				{"message_type":1,"from_user_id":"owner","message_id":4,"group_id":"g","item_list":[{"type":2,"image_item":{"media":{"encrypt_query_param":"ignored"}}}]},
				{"message_type":1,"from_user_id":"owner","message_id":18446744073709551615,"context_token":"cx","item_list":[{"type":1,"text_item":{"text":"/help"}}]},
				{"message_type":1,"from_user_id":"owner","message_id":"123","item_list":[{"type":4,"file_item":{"file_name":"folder/test.md","media":{"encrypt_query_param":"a&b"}}}]}
			]}`
		case "/ilink/bot/sendmessage":
			if body.Msg.To != "owner" || body.Msg.Context != "cx" || len(body.Msg.Items) != 1 || body.Msg.Items[0].Text.Text != "欢迎" {
				t.Fatal("invalid reply")
			}
			return ""
		}
		t.Fatal("unexpected endpoint")
		return ""
	})}
	ctx := context.Background()
	msgs, cursor, err := client.Updates(ctx, account, "prev")
	if err != nil || cursor != "next" || len(msgs) != 2 || msgs[0].ID != "18446744073709551615" || msgs[0].Text != "/help" || msgs[1].ID != "123" || msgs[1].Name != "test.md" || string(msgs[1].Data) != "学习资料" {
		t.Fatal("invalid message batch")
	}
	if client.Send(ctx, account, "other", "cx", "欢迎") == nil || client.Send(ctx, account, msgs[0].From, msgs[0].ContextToken, "欢迎") != nil || call != 3 {
		t.Fatal("unexpected reply")
	}
}

func TestUpdatesPreserveNoteWhitespace(t *testing.T) {
	client := Client{transport: responder(func(*http.Request) string {
		return `{"get_updates_buf":"next","msgs":[
			{"message_type":1,"from_user_id":"owner","message_id":1,"item_list":[{"type":1,"text_item":{"text":"记一下：\n  保留原文。  \n"}}]},
			{"message_type":1,"from_user_id":"owner","message_id":2,"item_list":[{"type":1,"text_item":{"text":" \n\t "}}]}
		]}`
	})}
	messages, _, err := client.Updates(context.Background(), account, "prev")
	if err != nil || len(messages) != 1 || messages[0].Text != "记一下：\n  保留原文。  \n" {
		t.Fatalf("微信应保留笔记空白且忽略空消息，messages=%+v err=%v", messages, err)
	}
}

func TestErrorBoundaries(t *testing.T) {
	ctx := context.Background()
	for _, resp := range []string{`{"errcode":-14,"errmsg":"fake-token"}`, `{"ret":-5,"errmsg":"fake-token"}`, "fake-token", strings.Repeat("x", (2<<20)+1)} {
		c := Client{transport: responder(func(req *http.Request) string { return resp })}
		_, cursor, err := c.Updates(ctx, account, "previous")
		if err == nil || strings.Contains(err.Error(), "fake-token") || cursor != "previous" || errors.Is(err, ErrExpired) != strings.Contains(resp, "-14") {
			t.Fatal("invalid error state")
		}
	}
	client := Client{transport: responder(func(req *http.Request) string {
		return `{"status":"scaned_but_redirect","redirect_host":"ilinkai.weixin.qq.com.example.org"}`
	})}
	if _, err := client.Poll(ctx, Login{BaseURL: base, Code: "q"}); err == nil {
		t.Fatal("invalid redirect accepted")
	}
	for _, addr := range []string{"https://cdn.example.org/c2c/download", "http://novac2c.cdn.weixin.qq.com/c2c/download", "https://admin@novac2c.cdn.weixin.qq.com/c2c/download"} {
		if (media{URL: addr}).downloadURL() != "" {
			t.Fatal("invalid media URL accepted")
		}
	}
}

func TestMediaKeys(t *testing.T) {
	key := []byte("1234567890abcdef")
	block, _ := aes.NewCipher(key)
	plain := []byte("hello")
	ciphertext := append(bytes.Clone(plain), bytes.Repeat([]byte{11}, 11)...)
	block.Encrypt(ciphertext, ciphertext)
	hexKey := hex.EncodeToString(key)
	encode := base64.StdEncoding.EncodeToString
	for _, keys := range [][2]string{{hexKey, ""}, {"", encode(key)}, {"", encode([]byte(hexKey))}} {
		if !bytes.Equal(decodeMedia(bytes.Clone(ciphertext), keys[0], keys[1]), plain) {
			t.Fatal("media decode")
		}
	}
	if decodeMedia(ciphertext[:3], hexKey, "") != nil || decodeMedia(ciphertext, "bad", "") != nil {
		t.Fatal("malformed media accepted")
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestCancelAndRedirect(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := Client{transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		cancel()
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}
	if _, cursor, err := c.Updates(ctx, account, "old"); !errors.Is(err, context.Canceled) || cursor != "old" {
		t.Fatal("canceled polling advanced cursor")
	}
	c.transport = transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "ilinkai.weixin.qq.com" {
			t.Fatal("unexpected redirect")
		}
		return &http.Response{
			StatusCode: http.StatusFound, Request: req, Body: http.NoBody,
			Header: http.Header{"Location": {"https://example.org/"}},
		}, nil
	})
	if err := c.Send(context.Background(), account, "owner", "cx", "测试"); err == nil {
		t.Fatal("redirect accepted")
	}
}

func TestImageLimits(t *testing.T) {
	part := item{Type: 2}
	part.Image.Media.URL = "https://novac2c.cdn.weixin.qq.com/c2c/download?q=fixture"
	for _, size := range []int{maxMedia, maxMedia + 1} {
		c := Client{transport: responder(func(*http.Request) string {
			return "\x89PNG\r\n\x1a\n" + strings.Repeat("x", size-8)
		})}
		name, mime, data := c.attachment(context.Background(), part)
		if name == "" || (size == maxMedia) != (mime == "image/png" && len(data) == size) {
			t.Fatal("image size check")
		}
	}
}
