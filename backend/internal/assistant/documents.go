package assistant

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/records"
	"daybook/backend/internal/storage"
)

const documentTag = "助手文档"

// 从命中处前 30 字开始取片段，不把整篇文档带入列表和聊天记录。
func (a *Service) searchDocuments(query string, limit, chars int) ([]records.Record, error) {
	const sqlText = `SELECT id,title,date,time,updated,
 substr(body,max(1,instr(lower(body),lower(?1))-30),?4)
 FROM records WHERE kind='note' AND tag=?2
 AND (?1='' OR instr(lower(title),lower(?1)) OR instr(lower(body),lower(?1)))
 ORDER BY updated DESC,id DESC LIMIT ?3`
	return storage.Query(a.DB, sqlText, func(rows *sql.Rows, r *records.Record) error {
		r.Kind, r.Tag = "note", documentTag
		return rows.Scan(&r.ID, &r.Title, &r.Date, &r.Time, &r.Updated, &r.Body)
	}, query, documentTag, limit, chars)
}

func (a *Service) document(id int64) (records.Record, error) {
	r := records.Record{ID: id, Kind: "note", Tag: documentTag}
	err := a.DB.QueryRow(`SELECT title,date,time,updated,body FROM records
 WHERE id=? AND kind='note' AND tag=?`, id, documentTag).
		Scan(&r.Title, &r.Date, &r.Time, &r.Updated, &r.Body)
	if err != nil {
		return records.Record{}, errors.New("找不到这篇助手文档")
	}
	return r, nil
}

func (a *Service) importDocument(name, body string) (records.Record, error) {
	if !utf8.ValidString(name) || !utf8.ValidString(body) || strings.ContainsRune(body, 0) {
		return records.Record{}, errors.New("请导入 UTF-8 文本")
	}
	if strings.TrimSpace(body) == "" || len(body) > 60000 {
		return records.Record{}, errors.New("文档正文不能为空，最多 60000 字节")
	}
	now := time.Now()
	r := records.Record{Kind: "note", Title: name, Body: body, Tag: documentTag,
		Date: now.Format(time.DateOnly), Time: now.Format("15:04")}
	err := records.Save(a.DB, &r)
	return r, err
}

func (a *Service) documentSummary(args string) (string, error) {
	docs, err := a.searchDocuments(args, 5, 200)
	if err != nil {
		return "", err
	}
	if len(docs) == 0 {
		return "未找到匹配的助手文档。可用 /note 加标题和换行后的正文导入。", nil
	}
	var reply strings.Builder
	for _, doc := range docs {
		fmt.Fprintf(&reply, "「%.60s」\n%.115s\n", doc.Title, strings.Join(strings.Fields(doc.Body), " "))
	}
	return strings.TrimSpace(reply.String()), nil
}

// 来自微信的附件只能写入文档，正文和图片转写结果均不进入指令解析。
func (a *Service) importAttachment(ctx context.Context, model string, in input) (string, error) {
	var err error
	switch {
	case in.Action == "photo":
		err = a.importImage(ctx, model, in.Name, in.Data)
	case in.Data == "":
		return "附件读取失败，请发送 UTF-8 的 TXT、MD 文件或 PNG、JPEG 图片。", nil
	default:
		_, err = a.importDocument(in.Name, in.Data)
	}
	return "已将「" + in.Name + "」导入助手文档。", err
}
