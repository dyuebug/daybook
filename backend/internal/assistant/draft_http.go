package assistant

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"daybook/backend/internal/finance"
	"daybook/backend/internal/webapi"
)

// 只读解析不向模型附带聊天上下文。配对设备不借用本机模型授权。
func (a *Service) parseLedger(ctx context.Context, text string, local bool) (draftResult, error) {
	turn, err := a.newLedgerTurn(&state{}, time.Now())
	if err != nil {
		return draftResult{}, err
	}
	model := ""
	if local && turn.Settings.AllowModel {
		if settings, err := a.readState(); err == nil {
			model = settings.Model
		}
	}
	return turn.parseDrafts(ctx, strings.TrimSpace(text), model, true)
}

type draftConfirmation struct {
	Confirm   bool                  `json:"confirm"`
	RequestID string                `json:"requestId"`
	Items     []finance.Transaction `json:"items"`
}

func (a *Service) confirmLedger(in draftConfirmation) (int, error) {
	if !in.Confirm || strings.TrimSpace(in.RequestID) == "" || len(in.RequestID) > 128 || len(in.Items) == 0 || len(in.Items) > maxDrafts {
		return 0, errors.New("请核对并明确确认 1 至 8 笔收支")
	}
	rows := make([]finance.Transaction, len(in.Items))
	for i, v := range in.Items {
		if v.ID != 0 || v.Type != "expense" && v.Type != "income" || v.Time == "" || strings.TrimSpace(v.Title) == "" || v.RuleKeyword != "" || v.Deleted {
			return 0, fmt.Errorf("第 %d 笔须为完整的新收支", i+1)
		}
		// 仅复制可编辑字段，来源、请求编号和统计选项由业务入口统一设置。
		rows[i] = finance.Transaction{Type: v.Type, Amount: v.Amount, AccountID: v.AccountID, CategoryID: v.CategoryID,
			Date: v.Date, Time: v.Time, Title: v.Title, Merchant: v.Merchant, Note: v.Note, Tags: v.Tags,
			IncludeInStats: true, IncludeInBudget: v.Type == "expense", RequestID: fmt.Sprintf("%s-%d", in.RequestID, i)}
	}
	saved, err := finance.SaveMany(a.DB, rows, "ledger-draft")
	return len(saved), err
}

func (a *Service) ServeLedgerDraft(w http.ResponseWriter, r *http.Request, local bool) {
	if r.URL.Path == "/api/finance/parse" {
		var in struct {
			Text string `json:"text"`
		}
		if err := webapi.Decode(w, r, &in); err != nil {
			webapi.Fail(w, 400, err.Error())
			return
		}
		result, err := a.parseLedger(r.Context(), in.Text, local)
		webapi.Result(w, result, err)
		return
	}
	var in draftConfirmation
	if err := webapi.Decode(w, r, &in); err != nil {
		webapi.Fail(w, 400, err.Error())
		return
	}
	count, err := a.confirmLedger(in)
	webapi.Result(w, map[string]int{"count": count}, err)
}
