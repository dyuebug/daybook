package backend

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/finance"
	"daybook/backend/internal/knowledge"
	"daybook/backend/internal/webapi"
	"daybook/internal/apierror"
)

// 每次只读一个来源。原件定位使用相同适配器、可见性条件及实例校验。
type discoverInput struct {
	local                         bool
	Source, Instance, Q, From, To string
	SourceID, OccurrenceID, Date  string
	KnowledgeInstance, UserID     string
	HiddenCalendarIDs             []string
	FinanceEnabled                bool
	Offset, Limit                 int
}

type discoverItem struct {
	Source       string `json:"source"`
	SourceID     string `json:"sourceId"`
	Instance     string `json:"instance"`
	Title        string `json:"title"`
	Summary      string `json:"summary"`
	Date         string `json:"date"`
	Route        string `json:"route"`
	Capabilities struct {
		Open bool `json:"open"`
	} `json:"capabilities"`
	KnowledgeInstance string `json:"knowledgeInstance,omitempty"`
	UserID            string `json:"userId,omitempty"`
	BookID            string `json:"bookId,omitempty"`
	CalendarID        string `json:"calendarId,omitempty"`
	OccurrenceID      string `json:"occurrenceId,omitempty"`
	Detail            any    `json:"detail,omitempty"`
}

type discoverPage struct {
	Items []discoverItem `json:"items"`
	More  bool           `json:"more"`
}

type discoverAdapter func(context.Context, *sql.Tx, discoverInput) ([]discoverItem, error)

var discoverSources = map[string]discoverAdapter{
	"event": discoverEvents,
	"task":  discoverRecords, "note": discoverRecords, "countdown": discoverRecords,
	"document": discoverKnowledge, "annotation": discoverKnowledge,
	"finance": discoverFinance,
}

func validDiscoveryDay(day string) bool {
	d, err := time.Parse(time.DateOnly, day)
	return err == nil && d.Year() >= 1900 && d.Year() <= 9998
}

func (p *discoverInput) valid() bool {
	p.Q = strings.TrimSpace(p.Q)
	if p.Limit == 0 {
		p.Limit = 10
	}
	if p.Instance == "" || discoverSources[p.Source] == nil || p.Limit < 1 || p.Limit > 50 || p.Offset < 0 ||
		p.From != "" && !validDiscoveryDay(p.From) || p.To != "" && !validDiscoveryDay(p.To) ||
		p.To != "" && p.From > p.To || len(p.HiddenCalendarIDs) > 256 {
		return false
	}
	for _, id := range p.HiddenCalendarIDs {
		if !calendar.ValidID(id) {
			return false
		}
	}
	if p.SourceID != "" {
		return len(p.SourceID) <= 128 && p.Q == "" && p.Offset == 0 && p.From == "" && p.To == "" &&
			(p.Source != "event" || validDiscoveryDay(p.Date) && (p.OccurrenceID == "single" || validDiscoveryDay(p.OccurrenceID)))
	}
	return p.Q != "" && utf8.RuneCountInString(p.Q) <= 200 && !strings.ContainsRune(p.Q, 0)
}

func (a *App) discover(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		apierror.Reply(w, 405, apierror.Invalid, "请使用搜索面板发起查询")
		return
	}
	var p discoverInput
	if r.URL.RawQuery != "" || webapi.Decode(w, r, &p) != nil || !p.valid() {
		apierror.Reply(w, 400, apierror.Invalid, "请检查来源、日期、页码及关键词（1 至 200 字）")
		return
	}
	if p.Source == "finance" && (!a.local || !p.FinanceEnabled) {
		apierror.Reply(w, 403, apierror.Forbidden, "请在本机主动选择财务来源")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	run := func() {
		result, err := a.discoverPage(ctx, p)
		switch {
		case ctx.Err() != nil:
			apierror.Reply(w, 504, apierror.Timeout, "读取超时，请缩小范围后重试")
		case errors.Is(err, calendar.ErrInstance):
			apierror.Reply(w, 409, apierror.InstanceConflict, "数据实例已变化，请重新加载")
		case errors.Is(err, calendar.ErrForbidden):
			apierror.Reply(w, 403, apierror.Forbidden, "财务隐私保护已开启，无法搜索")
		case errors.Is(err, finance.ErrMigration):
			apierror.Reply(w, 503, apierror.Unavailable, "账本尚未就绪，请先在本机检查迁移状态")
		case errors.Is(err, calendar.ErrInvalid), errors.Is(err, calendar.ErrLimit):
			apierror.Reply(w, 400, apierror.Invalid, "日程范围过大，请缩小日期范围（最多 366 天）")
		case err != nil:
			apierror.Reply(w, 503, apierror.Unavailable, "此来源暂时不可用，请稍后重试")
		case p.SourceID != "" && len(result.Items) == 0:
			apierror.Reply(w, 404, apierror.NotFound, "原件已删除、已移动或不再可见，请重新搜索")
		default:
			webapi.Reply(w, result)
		}
	}
	if p.Source == "document" || p.Source == "annotation" {
		if p.KnowledgeInstance == "" || p.UserID == "" {
			apierror.Reply(w, 403, apierror.Forbidden, "请先确认知识库范围")
			return
		}
		knowledge.WithInstance(a.db, w, r.WithContext(ctx), p.KnowledgeInstance, run)
		return
	}
	run()
}

func (a *App) discoverPage(ctx context.Context, p discoverInput) (discoverPage, error) {
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return discoverPage{}, err
	}
	defer tx.Rollback()
	if _, err = calendar.Instance(tx, p.Instance); err != nil {
		return discoverPage{}, err
	}
	p.local = a.local
	rows, err := discoverSources[p.Source](ctx, tx, p)
	if err != nil {
		return discoverPage{}, err
	}
	more := len(rows) > p.Limit
	if more {
		rows = rows[:p.Limit]
	}
	for i := range rows {
		rows[i].Source = p.Source
		rows[i].Instance = p.Instance
		rows[i].Capabilities.Open = true
	}
	if rows == nil {
		rows = []discoverItem{}
	}
	return discoverPage{Items: rows, More: more}, nil
}
