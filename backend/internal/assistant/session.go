package assistant

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/webapi"
)

type chatLine struct {
	Role      string `json:"role"`
	Text      string `json:"text"`
	At        int64  `json:"at"`
	Source    string `json:"source"`
	LocalOnly bool   `json:"localOnly,omitempty"`
}

type conversation struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	At    int64  `json:"at"`
	Count int    `json:"count"`
}

type state struct {
	Ledgers                map[string]*ledgerContext `json:"ledgers,omitempty"`
	source, scope, request string
	private                bool
	Agent                  string         `json:"agent"`
	Model                  string         `json:"model"`
	Welcome                string         `json:"welcome"`
	Current                []chatLine     `json:"current"`
	Logs                   []chatLine     `json:"logs"`
	Sessions               []conversation `json:"sessions"`
}

func (a *Service) readState() (state, error) {
	s := state{Agent: "日程", Welcome: "你好，我是日序小助手。可以发「今日待办」，也可以发学习资料给我。发送 /help 查看指令。", Current: []chatLine{}, Logs: []chatLine{}, Sessions: []conversation{}}
	var raw string
	err := a.DB.QueryRow("SELECT value FROM prefs WHERE key='assistant'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return s, nil
	}
	if err != nil || json.Unmarshal([]byte(raw), &s) != nil {
		return s, errors.New("无法读取助手记录")
	}
	return s, nil
}

// 网页与微信对话串行更新，模型等待期间不占用数据库连接。
func (a *Service) run(ctx context.Context, in input, source string, first bool) (string, error) {
	s, err := a.readState()
	if err != nil {
		return "", err
	}
	if in.Action == "configure" {
		// 仅比较设置字段，消息收发不应造成无关冲突。旧客户端仍允许省略快照。
		if before := in.Expected; before != nil && (before.Agent != s.Agent || before.Welcome != s.Welcome ||
			!webapi.Match(before.Instance, storage.Pref(a.DB, "tasks.instance"))) {
			return "", errConfigChanged
		}
		if !knownAgent(in.Agent) || !validModel(in.Model) || utf8.RuneCountInString(in.Welcome) > 500 {
			return "", errors.New("请选择有效助手，检查本机模型名称和欢迎语（最多 500 字）")
		}
		s.Agent, s.Welcome = in.Agent, strings.TrimSpace(in.Welcome)
		if in.Model != "" {
			// 兼容仅指定本机 Ollama 名称的旧客户端，不允许绕过模型设置开关。
			set, err := readModels(a.DB, "")
			if err != nil {
				return "", err
			}
			if set.Revision == 0 && (set.ID == "" || set.Provider == "ollama" && set.BaseURL == defaultOllamaURL) {
				s.Model = in.Model
			}
		}
		return "", a.saveSession(s, nil)
	}
	now := time.Now()
	text := strings.TrimSpace(in.Text)
	if text == "" || len(text) > 60000 {
		return "", errors.New("消息不能为空或超过 60000 字节")
	}
	s.source, s.scope, s.request = source, in.scope, in.RequestID
	if len(in.RequestID) > 512 {
		return "", errors.New("请求编号过长")
	}
	var answer string
	var archive []chatLine
	switch {
	case in.Action == "attachment" || in.Action == "photo":
		answer, err = a.importAttachment(ctx, s.Model, in)
	case text == "/new" || text == "/clear":
		answer, archive = s.resetConversation(text, now)
	default:
		answer, err = a.reply(ctx, &s, in.Text, now)
	}
	if err != nil {
		if source != "wechat" {
			return "", err
		}
		answer = err.Error()
	}
	if first && s.Welcome != "" {
		answer = s.Welcome + "\n\n" + answer
	}
	// 本地仍可查看记账消息和回执，后续普通问答不将其作为模型上下文。
	private := s.private || ledgerMessage(text)
	lines := []chatLine{
		{Role: "user", Text: fmt.Sprintf("%.2500s", text), At: now.Unix(), Source: source, LocalOnly: private},
		{Role: "assistant", Text: fmt.Sprintf("%.3500s", answer), At: time.Now().Unix(), Source: source, LocalOnly: private},
	}
	s.Logs = append(s.Logs, lines...)
	s.Logs = s.Logs[max(0, len(s.Logs)-200):]
	if text != "/clear" && text != "/new" {
		s.Current = append(s.Current, lines...)
		s.Current = s.Current[max(0, len(s.Current)-60):]
	}
	return answer, a.saveSession(s, archive)
}

func (s *state) resetConversation(command string, now time.Time) (string, []chatLine) {
	s.Ledgers = nil
	previous := s.Current
	s.Current = []chatLine{}
	if command == "/clear" {
		return "已清空上下文，消息记录仍可查看。", nil
	}
	if len(previous) == 0 {
		return "已开始新对话。", nil
	}
	item := conversation{rand.Text(), fmt.Sprintf("%.36s", previous[0].Text), now.Unix(), len(previous)}
	s.Sessions = append([]conversation{item}, s.Sessions...)
	return "已归档上一段对话，开始新对话。", previous
}

// 存档正文与索引同一事务提交，避免恢复时出现空链接。
func (a *Service) saveSession(s state, archive []chatLine) error {
	tx, err := a.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if archive != nil {
		b, _ := json.Marshal(archive)
		if _, err = tx.Exec("INSERT INTO prefs VALUES(?,?)", "assistant.session."+s.Sessions[0].ID, string(b)); err != nil {
			return err
		}
	}
	b, _ := json.Marshal(s)
	if _, err = tx.Exec("INSERT OR REPLACE INTO prefs VALUES('assistant',?)", string(b)); err != nil {
		return err
	}
	return tx.Commit()
}
