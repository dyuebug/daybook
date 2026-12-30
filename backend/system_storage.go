package backend

import (
	"context"
	"net/http"
	"time"

	"daybook/backend/internal/webapi"
	"daybook/internal/apierror"
)

// 按各模块真实迁移链读取，不把任务版本视为整库版本。旧账待迁移时没有财务表。
type storageSummary struct {
	LinksVersion        int    `json:"linksVersion"`
	NotificationVersion int    `json:"notificationVersion"`
	AgentVersion        int    `json:"agentVersion"`
	SQLite              string `json:"sqlite"`
	DatabaseBytes       int64  `json:"databaseBytes"`
	TaskVersion         int    `json:"taskVersion"`
	CalendarVersion     int    `json:"calendarVersion"`
	KnowledgeVersion    int    `json:"knowledgeVersion"`
	FinanceVersion      int    `json:"financeVersion"`
	AttachmentCount     int64  `json:"attachmentCount"`
	AttachmentBytes     int64  `json:"attachmentBytes"`
	ReceiptCount        int64  `json:"receiptCount"`
	ReceiptBytes        int64  `json:"receiptBytes"`
}

func (a *App) storageInfo(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var v storageSummary
	var finance bool
	// 统计登记的文件字节，不扫描磁盘或在单连接内读取附件正文。
	err := a.db.QueryRowContext(ctx, `SELECT sqlite_version(),(SELECT value FROM prefs WHERE key='agent.schema'),
		(SELECT value FROM prefs WHERE key='notifications.schema'), (SELECT value FROM prefs WHERE key='links.schema'),
		(SELECT page_count FROM pragma_page_count)*(SELECT page_size FROM pragma_page_size),
		(SELECT max(version) FROM task_migrations),
		(SELECT max(version) FROM calendar_migrations),
		(SELECT max(version) FROM kb_migrations),
		EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='finance_migrations'),
		count(*),coalesce(sum(size),0) FROM kb_attachments`).Scan(
		&v.SQLite, &v.AgentVersion, &v.NotificationVersion, &v.LinksVersion, &v.DatabaseBytes, &v.TaskVersion, &v.CalendarVersion, &v.KnowledgeVersion,
		&finance, &v.AttachmentCount, &v.AttachmentBytes)
	if err == nil && finance {
		err = a.db.QueryRowContext(ctx, `SELECT (SELECT max(version) FROM finance_migrations),
			count(*),coalesce(sum(octet_length(image)),0) FROM finance_attachments`).Scan(
			&v.FinanceVersion, &v.ReceiptCount, &v.ReceiptBytes)
	}
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			apierror.Reply(w, 504, apierror.Timeout, "数据库繁忙，请稍后重试")
			return
		}
		apierror.Reply(w, 503, apierror.Unavailable, "暂时无法统计数据库，请稍后重试")
		return
	}
	webapi.Reply(w, v)
}
