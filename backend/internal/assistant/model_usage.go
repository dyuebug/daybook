package assistant

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"daybook/backend/internal/modelapi"
)

const usagePrefix = "assistant.model-usage."

type modelUsage struct {
	Calls      int64  `json:"calls"`
	Failed     int64  `json:"failed"`
	Reported   int64  `json:"reported"`
	Prompt     int64  `json:"promptTokens"`
	Completion int64  `json:"completionTokens"`
	Total      int64  `json:"totalTokens"`
	LastCode   string `json:"lastCode,omitempty"`
	LastAt     int64  `json:"lastAt"`
}

// 不记录消息、密钥、服务地址和原始错误。后台统计失败不改写已完成的模型结果。
func (a *Service) recordModelUsage(id, scene string, u *modelapi.Usage, failure error) {
	if id == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := a.writeUsage(ctx, id, scene, u, failure); err != nil {
		a.lastModelIssue.Store(&modelIssue{At: time.Now().Unix(), Status: 500, Operation: "usage"})
	}
}

func (a *Service) writeUsage(ctx context.Context, id, scene string, u *modelapi.Usage, failure error) error {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	raw := ""
	key := usagePrefix + id
	byScene := map[string]modelUsage{}
	err = tx.QueryRowContext(ctx, "SELECT value FROM prefs WHERE key=?", key).Scan(&raw)
	if err == nil {
		if json.Unmarshal([]byte(raw), &byScene) != nil || byScene == nil {
			return errModelRead
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	count := byScene[scene]
	count.Calls++
	count.LastAt = time.Now().Unix()
	count.LastCode = ""
	if failure != nil {
		count.Failed++
		count.LastCode = "MODEL_ERROR"
		var cause *modelapi.Error
		if errors.As(failure, &cause) {
			count.LastCode = cause.Code
		}
	}
	if u != nil && u.PromptTokens >= 0 && u.CompletionTokens >= 0 && u.TotalTokens > 0 &&
		u.TotalTokens <= 1<<30 && u.PromptTokens <= u.TotalTokens && u.CompletionTokens <= u.TotalTokens-u.PromptTokens {
		count.Reported++
		count.Prompt += int64(u.PromptTokens)
		count.Completion += int64(u.CompletionTokens)
		count.Total += int64(u.TotalTokens)
	}
	byScene[scene] = count
	data, err := json.Marshal(byScene)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO prefs(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, string(data)); err != nil {
		return err
	}
	return tx.Commit()
}

func (a *Service) modelUsage() (map[string]map[string]modelUsage, error) {
	rows, err := a.DB.Query("SELECT key,value FROM prefs WHERE key GLOB ?", usagePrefix+"*")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	totals := map[string]map[string]modelUsage{}
	for rows.Next() {
		var key, raw string
		var group map[string]modelUsage
		if rows.Scan(&key, &raw) != nil || json.Unmarshal([]byte(raw), &group) != nil || group == nil {
			return nil, errModelRead
		}
		totals[strings.TrimPrefix(key, usagePrefix)] = group
	}
	return totals, rows.Err()
}

// 同时检查原文和 JSON 解码后的字符串，避免转义字符隐藏回显凭据。
func containsCredential(text, key string) bool {
	if key == "" {
		return false
	}
	if strings.Contains(text, key) {
		return true
	}
	if !strings.Contains(text, "\\") {
		return false
	}
	d := json.NewDecoder(strings.NewReader(text))
	for {
		value, err := d.Token()
		if err != nil {
			return false
		}
		if s, ok := value.(string); ok && strings.Contains(s, key) {
			return true
		}
	}
}
