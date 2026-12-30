// Package agent 只编排受控的计划，不直接读写领域数据。
package agent

import (
	"context"
	"errors"
	"time"
)

var (
	ErrInput     = errors.New("请补充或核对操作参数")
	ErrForbidden = errors.New("当前身份或业务设置不允许该操作")
	ErrConflict  = errors.New("请求、实例或计划已变化，请刷新核对")
	ErrUnknown   = errors.New("结果待核实，请回查原件，不要重复提交")
)

type Args struct {
	Time          string `json:"time,omitempty"`
	Minutes       int    `json:"minutes,omitempty"`
	OriginRequest string `json:"originRequest,omitempty"`
	Title         string `json:"title,omitempty"`
	Body          string `json:"body,omitempty"`
	Date          string `json:"date,omitempty"`
	From          string `json:"from,omitempty"`
	To            string `json:"to,omitempty"`
	Amount        string `json:"amount,omitempty"`
	Unit          string `json:"unit,omitempty"`
	Category      string `json:"category,omitempty"`
	Kind          string `json:"kind,omitempty"`
	ID            int64  `json:"id,omitempty"`
	Version       int64  `json:"version,omitempty"`
	ListID        int64  `json:"listId,omitempty"`
	AccountID     int64  `json:"accountId,omitempty"`
	CategoryID    int64  `json:"categoryId,omitempty"`
	ML            int    `json:"ml,omitempty"`
}

type PlanStep struct {
	Tool    string `json:"tool"`
	Args    Args   `json:"args"`
	Preview string `json:"preview"`
	Binding string `json:"-"`
}

type ChoicesError struct{ Options []PlanStep }

func (*ChoicesError) Error() string { return "匹配到多个对象，请选择" }

type Domain interface {
	Prepare(context.Context, PlanStep) (PlanStep, error)
	Execute(context.Context, PlanStep, string) (string, error)
}
type Model interface {
	AllowAgentInput(text string) bool
	PlanAgent(context.Context, string, string, int64) (string, error)
}

type Identity struct{ Channel, Subject, Instance string }
type Conversation struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}
type Message struct {
	ModelRevision  int64  `json:"modelRevision"`
	Action         string `json:"action"`
	Instance       string `json:"instance"`
	RequestID      string `json:"requestId"`
	ConversationID string `json:"conversationId"`
	ModelID        string `json:"modelId"`
	Text           string `json:"text"`
	PlanID         string `json:"planId"`
	Version        int    `json:"version"`
}
type Receipt struct {
	Tool    string `json:"tool"`
	State   string `json:"state"`
	Message string `json:"message"`
}
type Plan struct {
	Choices        []PlanStep `json:"choices,omitempty"`
	ID             string     `json:"id"`
	Channel        string     `json:"channel"`
	Subject        string     `json:"subject"`
	Instance       string     `json:"instance"`
	ConversationID string     `json:"conversationId"`
	Version        int        `json:"version"`
	RequestID      string     `json:"requestId"`
	Text           string     `json:"text"`
	ModelID        string     `json:"modelId"`
	State          string     `json:"state"`
	Steps          []PlanStep `json:"steps"`
	Receipts       []Receipt  `json:"receipts"`
	Reply          string     `json:"reply"`
	CreatedAt      time.Time  `json:"createdAt"`
	ExpiresAt      time.Time  `json:"expiresAt"`
}
