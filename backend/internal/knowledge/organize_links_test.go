package knowledge

import (
	"database/sql"
	"strings"
	"testing"

	"daybook/backend/internal/testutil"
)

func TestOrganizeLink(t *testing.T) {
	db := testutil.Open(t)
	b := mustRun(t, db, saveBook, bookInput{Name: "整理"})
	create := func(title, body string) Document {
		return mustRun(t, db, createDocument, createDocumentInput{createInput: createInput{BookID: b.ID, Title: title}, Body: body})
	}
	target := create("正确目标", "## 章节")
	raw := "[[旧#章节|保留]]"
	prefix := "文档📘 " + raw + "\r\n"
	d := create("原文", prefix+raw)
	at := len(prefix)
	p := organizeLinkInput{change: change{d.ID, d.Revision}, scope: d.scope, TargetID: target.ID, Offset: &at}
	fail := func(p organizeLinkInput, want error) {
		t.Helper()
		_, err := execute(t.Context(), db, func(tx *sql.Tx) (any, error) { return organizeLink(tx, p) })
		if err != want {
			t.Fatalf("expected %v got %v", want, err)
		}
	}
	wrong := p
	wrong.InstanceID = "old"
	fail(wrong, errScope)
	updated := mustRun(t, db, organizeLink, p)
	fail(p, errConflict)
	p.Revision = updated.Revision
	fail(p, errConflict)
	p.Offset = nil
	fail(p, errLinkPosition)
	if got := mustRun(t, db, document, d.ID).Body; got != prefix+"[[id:"+target.ID+"#章节|保留]]" {
		t.Fatal(got)
	}
	broken := create("未闭合", "```go\n示例")
	p.change = change{broken.ID, broken.Revision}
	fail(p, errLinkPosition)
	if got := mustRun(t, db, document, broken.ID); got.Body != broken.Body || got.Revision != broken.Revision {
		t.Fatal("解析失败未回滚")
	}
	fresh := create("新增", "第一行\r\n第二行")
	p.change = change{fresh.ID, fresh.Revision}
	mustRun(t, db, organizeLink, p)
	if got := mustRun(t, db, document, fresh.ID); !strings.HasSuffix(got.Body, "\r\n\r\n[[id:"+target.ID+"|正确目标]]") {
		t.Fatal(got.Body)
	}
}
