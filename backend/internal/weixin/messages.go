package weixin

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type item struct {
	Type  int
	Text  struct{ Text string } `json:"text_item"`
	Image struct {
		Media  media
		AESKey string
	} `json:"image_item"`
	File struct {
		Media media
		Name  string `json:"file_name"`
	} `json:"file_item"`
}

type incoming struct {
	ID           json.RawMessage `json:"message_id"` // 保留未加引号的 uint64
	ClientID     string          `json:"client_id"`
	From         string          `json:"from_user_id"`
	Group        string          `json:"group_id"`
	ContextToken string          `json:"context_token"`
	Type         int             `json:"message_type"`
	Items        []item          `json:"item_list"`
}

func (in incoming) id() string {
	id := string(in.ID)
	if strings.HasPrefix(id, "\"") {
		if json.Unmarshal(in.ID, &id) != nil {
			return ""
		}
	} else if id != "null" && strings.Trim(id, "0123456789") != "" {
		return ""
	}
	if id == "" || id == "null" || id == "0" {
		if strings.TrimSpace(in.ClientID) == "" || in.ClientID == "0" {
			return ""
		}
		return "client:" + in.ClientID
	}
	if strings.TrimSpace(id) == "" || strings.HasPrefix(id, "client:") {
		return ""
	}
	return id
}

func baseInfo() map[string]string {
	return map[string]string{"channel_version": "3.0.0-beta-1", "bot_agent": "Daybook/1.0"}
}

func (c Client) Updates(ctx context.Context, account Account, cursor string) ([]Message, string, error) {
	if account.Token == "" || account.UserID == "" {
		return nil, cursor, ErrExpired
	}
	var reply struct {
		Messages []incoming `json:"msgs"`
		Cursor   string     `json:"get_updates_buf"`
	}
	body := map[string]any{"get_updates_buf": cursor, "base_info": baseInfo()}
	err := c.call(ctx, pollWait, account.BaseURL, "getupdates", account.Token, body, &reply)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return nil, cursor, nil
	}
	if err != nil {
		return nil, cursor, err
	}
	if reply.Cursor == "" {
		reply.Cursor = cursor
	}
	var messages []Message
	downloads := 0
	for _, in := range reply.Messages {
		if in.From != account.UserID || in.Group != "" || in.Type != 1 {
			continue
		}
		m := Message{ID: in.id(), From: in.From, ContextToken: in.ContextToken}
		if m.ID == "" || len(m.ID) > 256 {
			continue
		}
		var text []string
		for _, part := range in.Items {
			switch part.Type {
			case 1:
				text = append(text, part.Text.Text)
			case 2, 4:
				if m.Name != "" {
					continue
				}
				m.Name = "附件"
				// 控制单轮轮询占用；失败保留名称供上层提示重新上传。
				if downloads < 4 && (c.AllowAttachment == nil || c.AllowAttachment()) {
					downloads++
					m.Name, m.MIME, m.Data = c.attachment(ctx, part)
				}
			}
		}
		if ctx.Err() != nil {
			return nil, cursor, ctx.Err()
		}
		m.Text = strings.Join(text, "\n")
		if strings.TrimSpace(m.Text) != "" || m.Name != "" {
			messages = append(messages, m)
		}
	}
	return messages, reply.Cursor, nil
}

func (c Client) Send(ctx context.Context, account Account, to, contextToken, text string) error {
	if account.Token == "" || account.UserID == "" {
		return ErrExpired
	}
	if to != account.UserID || strings.TrimSpace(text) == "" {
		return errors.New("微信回复目标或内容无效")
	}
	msg := map[string]any{
		"from_user_id": "", "to_user_id": to, "client_id": "daybook-" + rand.Text(),
		"message_type": 2, "message_state": 2,
		"item_list": []any{map[string]any{"type": 1, "text_item": map[string]string{"text": text}}},
	}
	if contextToken != "" {
		msg["context_token"] = contextToken
	}
	return c.call(ctx, 12*time.Second, account.BaseURL, "sendmessage", account.Token, map[string]any{"msg": msg, "base_info": baseInfo()}, nil)
}
