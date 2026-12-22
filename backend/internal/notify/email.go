package notify

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

func sendMail(ctx context.Context, c Config, text string) error {
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return errors.New("SMTP 连接失败")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return errors.New("无法设置 SMTP 超时")
	}
	cfg := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	return deliver(conn, cfg, c, text)
}

func deliver(conn net.Conn, cfg *tls.Config, c Config, text string) error {
	if c.Port == 465 {
		conn = tls.Client(conn, cfg)
	}
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return errors.New("SMTP 握手失败，请检查服务器和端口")
	}
	defer client.Close()
	if c.Port == 587 && client.StartTLS(cfg) != nil {
		return errors.New("SMTP STARTTLS 升级失败")
	}
	if client.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)) != nil {
		return errors.New("SMTP 认证失败，请检查授权码和 AUTH PLAIN 支持")
	}
	if client.Mail(c.From) != nil || client.Rcpt(c.To) != nil {
		return errors.New("SMTP 拒绝了发件人或收件人")
	}
	w, err := client.Data()
	if err != nil {
		return errors.New("SMTP 拒绝接收邮件内容")
	}
	if _, err := io.WriteString(w, mailMessage(c, text)); err != nil || w.Close() != nil {
		return errors.New("SMTP 邮件提交失败")
	}
	// DATA 已被接受，QUIT 失败也不应重复投递。
	_ = client.Quit()
	return nil
}

func mailMessage(c Config, text string) string {
	var body strings.Builder
	subject := "日程提醒"
	if text == TestMessage {
		subject = "日序测试消息"
	}
	fmt.Fprintf(&body, "From: %s\r\nTo: %s\r\nDate: %s\r\nSubject: %s\r\n", c.From, c.To,
		time.Now().Format(time.RFC1123Z), mime.BEncoding.Encode("UTF-8", subject))
	body.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
	data := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")))
	for len(data) > 0 {
		n := min(76, len(data))
		body.WriteString(data[:n])
		body.WriteString("\r\n")
		data = data[n:]
	}
	return body.String()
}
