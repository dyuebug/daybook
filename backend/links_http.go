package backend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"daybook/backend/internal/calendar"
	"daybook/backend/internal/finance"
	"daybook/backend/internal/knowledge"
	"daybook/backend/internal/webapi"
)

func (a *App) linksHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		webapi.Fail(w, 400, "查询参数有误")
		return
	}
	var c linkChange
	switch r.Method {
	case http.MethodPost:
		if r.URL.RawQuery != "" || webapi.Decode(w, r, &c) != nil {
			webapi.Fail(w, 400, "提交格式或内容长度有误")
			return
		}
	case http.MethodGet:
		for k, values := range q {
			if len(values) != 1 || !linkOne(k, "kind id ref candidates day from to offset limit q archived finance knowledge") {
				webapi.Fail(w, 400, "查询参数有误")
				return
			}
		}
		c.Finance = q.Get("finance") == "1"
		c.Knowledge = q.Get("knowledge") == "1"
	default:
		webapi.Fail(w, 405, "只支持读取和提交")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	scope := linkScope{Local: a.local, Finance: c.Finance, Instance: r.Header.Get("X-Daybook-Instance")}
	run := func() {
		out, err := a.linksRequest(ctx, scope, q, c, r.Method == http.MethodPost)
		switch {
		case err == nil:
			webapi.Reply(w, out)
		case errors.Is(err, errTagTaken), errors.Is(err, finance.ErrMigration):
			webapi.Fail(w, 409, err.Error())
		case errors.Is(err, calendar.ErrInstance):
			webapi.Fail(w, 409, "数据实例已变化，请重新加载")
		case errors.Is(err, calendar.ErrRequest):
			webapi.Fail(w, 409, "请求标识已用于其他内容，请重新核对")
		case errors.Is(err, calendar.ErrVersion):
			webapi.Fail(w, 409, "内容已被修改，请保留草稿并重新核对版本")
		case errors.Is(err, calendar.ErrInvalid), errors.Is(err, calendar.ErrLimit):
			webapi.Fail(w, 400, "请检查对象类型、关联范围、日期和字段值")
		case errors.Is(err, calendar.ErrForbidden):
			webapi.Fail(w, 403, "当前无权查看，请核对本机权限与财务隐私")
		case missingLink(err):
			webapi.Fail(w, 404, "原件不存在或已移出可见范围")
		default:
			webapi.Fail(w, 500, "数据操作中断，请使用原请求重试")
		}
	}
	if c.Knowledge {
		scope.KnowledgeInstance = r.Header.Get("X-KB-Instance")
		knowledge.WithInstance(a.db, w, r.WithContext(ctx), "", run)
		return
	}
	run()
}
func (a *App) linksRequest(ctx context.Context, scope linkScope, q url.Values, c linkChange, write bool) (any, error) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	s, err := newLinkSession(ctx, tx, scope)
	if err != nil {
		return nil, err
	}
	if scope.Finance {
		if err = s.allowFinance(ctx, tx); err != nil {
			return nil, err
		}
	}
	out := map[string]any{"instance": s.Instance}
	if write {
		out["ref"], err = s.write(c, false)
	} else {
		err = s.read(q, out)
	}
	if err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

func (s linkSession) read(q url.Values, out map[string]any) error {
	kind, id := q.Get("kind"), q.Get("id")
	if candidate := q.Get("candidates"); candidate != "" {
		items, err := s.Candidates(s.ctx, s.tx, candidate, q.Get("q"), q.Get("day"))
		out["items"] = items
		return err
	}
	if q.Has("ref") {
		var r EntityRef
		if json.Unmarshal([]byte(q.Get("ref")), &r) != nil {
			return calendar.ErrInvalid
		}
		v, err := s.view(r)
		if err != nil {
			return err
		}
		out["view"] = v
		out["links"], err = s.related(v.Ref)
		return err
	}
	if id == "" {
		return s.catalog(q, out)
	}
	item, err := s.item(EntityRef{Instance: s.Instance, Kind: kind, ID: id})
	if err != nil {
		return err
	}
	out["item"] = item
	links, err := s.related(item.Ref)
	if err != nil {
		return err
	}
	out["links"] = links
	out["progress"], err = s.calculate(item, links)
	if err != nil {
		return err
	}
	rows, err := s.tx.Query("SELECT version,action,at,current,total,memo FROM link_history WHERE item=? ORDER BY version DESC", id)
	if err != nil {
		return err
	}
	defer rows.Close()
	history := []map[string]any{}
	for rows.Next() {
		var version, at, current, total int64
		var action, memo string
		if err = rows.Scan(&version, &action, &at, &current, &total, &memo); err != nil {
			return err
		}
		history = append(history, map[string]any{"version": version, "action": action, "at": at, "current": current, "total": total, "memo": memo})
	}
	out["history"] = history
	return rows.Err()
}
func (s linkSession) catalog(q url.Values, out map[string]any) error {
	kind, from, to, search := q.Get("kind"), q.Get("from"), q.Get("to"), strings.TrimSpace(q.Get("q"))
	if kind != "" && !linkKind(kind) || !linkDay(from) || !linkDay(to) || to != "" && from > to || utf8.RuneCountInString(search) > 500 || strings.ContainsRune(search, 0) {
		return calendar.ErrInvalid
	}
	limit, offset := 50, 0
	var err error
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			return calendar.ErrInvalid
		}
	}
	if q.Has("offset") {
		offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil || offset < 0 {
			return calendar.ErrInvalid
		}
	}
	where := " FROM link_items WHERE instance=?"
	args := []any{s.Instance}
	if !s.Finance {
		where += " AND category!='money'"
	}
	if !s.Local {
		where += " AND category!='wechat'"
	}
	if q.Get("archived") != "1" {
		where += " AND status!='archived'"
	}
	if kind != "" {
		where += " AND kind=?"
		args = append(args, kind)
	}
	if search != "" {
		where += " AND (instr(lower(title),lower(?))>0 OR instr(lower(description),lower(?))>0)"
		args = append(args, search, search)
	}
	// 没有起止日期时，使用当前个人时区的创建日。边界按当地零点计算，兼容夏令时。
	if from != "" {
		d, _ := time.ParseInLocation(time.DateOnly, from, s.zone)
		where += " AND (coalesce(nullif(end,''),nullif(start,''))>=? OR (start='' AND end='' AND created>=?))"
		args = append(args, from, d.Unix())
	}
	if to != "" {
		d, _ := time.ParseInLocation(time.DateOnly, to, s.zone)
		where += " AND (coalesce(nullif(start,''),nullif(end,''))<=? OR (start='' AND end='' AND created<?))"
		args = append(args, to, d.AddDate(0, 0, 1).Unix())
	}
	var total int
	if err = s.tx.QueryRow("SELECT count(*)"+where, args...).Scan(&total); err != nil {
		return err
	}
	rows, err := s.tx.Query("SELECT "+linkColumns+where+" ORDER BY updated DESC,id LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []linkItem{}
	for rows.Next() {
		i, err := s.scan(rows)
		if err != nil {
			return err
		}
		items = append(items, i)
	}
	out["items"], out["total"], out["more"] = items, total, total-offset > len(items)
	return rows.Err()
}
