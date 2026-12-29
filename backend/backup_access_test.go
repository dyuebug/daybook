package backend

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"daybook/backend/internal/storage"
	"daybook/backend/internal/testutil"
)

// 单程序与分离后端共用的真实路由。每种权限独占临时库、附件目录和备份目录。
func TestKnowledgeBackupAccess(t *testing.T) {
	for _, access := range []string{"local", "paired"} {
		t.Run(access, func(t *testing.T) {
			local := access == "local"
			a := newApp(testutil.Open(t), local)
			dir := t.TempDir()
			a.assets = filepath.Join(dir, "assets")
			if err := os.Mkdir(a.assets, 0700); err != nil {
				t.Fatal(err)
			}
			api := a.routes()
			const base = "/api/knowledge/backups"
			var auth []string
			if !local {
				for _, action := range []string{"", "/download", "/policy", "/create", "/preview", "/restore", "/delete", "/project"} {
					body := "{}"
					if action == "" || action == "/download" {
						body = ""
					}
					testutil.Request(t, api, base+action, body, 401)
				}
				auth = []string{"Authorization", "Bearer " + storage.Pref(a.db, "pair")}
			}
			list := testutil.Request(t, api, base, "", 200, auth...)
			instance := list.Header().Get("X-KB-Instance")
			var initial struct{ Local *bool }
			if json.Unmarshal(list.Body.Bytes(), &initial) != nil || initial.Local == nil || *initial.Local != local || instance == "" {
				t.Fatal("初始访问范围错误")
			}
			call := func(path string, body kbPayload, status int, out any) {
				t.Helper()
				w := testutil.Request(t, api, path, kbJSON(t, body), status, append(auth, "X-KB-Instance", instance)...)
				if out != nil && json.Unmarshal(w.Body.Bytes(), out) != nil {
					t.Fatalf("%s 响应格式错误", path)
				}
			}
			var saved, extra kbResult
			call(kbPrefix+"books/save", kbPayload{"name": "备份前"}, 200, &saved)
			call(base+"/policy", kbPayload{"enabled": true, "hours": 12, "keep": 3}, 200, nil)
			var made struct{ ID string }
			call(base+"/create", kbPayload{"note": "合成备份"}, 200, &made)
			type item struct{ ID string }
			var catalog struct {
				Items  []item
				Policy struct {
					Enabled     bool
					Hours, Keep int
				}
			}
			call(base, nil, 200, &catalog)
			if !catalog.Policy.Enabled || catalog.Policy.Hours != 12 || catalog.Policy.Keep != 3 || len(catalog.Items) != 1 || made.ID == "" || catalog.Items[0].ID != made.ID {
				t.Fatal("逻辑备份或策略未保存")
			}
			zip := testutil.Request(t, api, base+"/download?id="+url.QueryEscape(made.ID), "", 200, auth...)
			if zip.Header().Get("Content-Type") != "application/zip" || zip.Body.Len() == 0 {
				t.Fatal("未返回逻辑备份文件")
			}
			project := kbPayload{"confirm": "项目快照"}
			if local {
				var result struct{ Directory string }
				call(base+"/project", project, 200, &result)
				for _, name := range []string{"project.json", "daybook.db"} {
					stat, err := os.Stat(filepath.Join(dir, result.Directory, name))
					if err != nil || stat.Size() == 0 {
						t.Fatal("项目快照文件未生成")
					}
				}
			} else {
				call(base+"/project", project, 403, nil)
				if _, err := os.Stat(filepath.Join(dir, "knowledge-backups", "project")); !os.IsNotExist(err) {
					t.Fatal("配对端生成了项目快照目录")
				}
			}
			call(kbPrefix+"books/save", kbPayload{"name": "备份后"}, 200, &extra)
			var preview struct{ Token string }
			call(base+"/preview", kbPayload{"id": made.ID}, 200, &preview)
			if preview.Token == "" {
				t.Fatal("缺少预览凭据")
			}
			call(base+"/restore", kbPayload{"id": made.ID, "token": preview.Token}, 400, nil)
			var restored struct {
				Restored bool
				Safety   item
			}
			call(base+"/restore", kbPayload{"id": made.ID, "token": preview.Token, "confirm": "恢复知识库"}, 200, &restored)
			if !restored.Restored || restored.Safety.ID == "" {
				t.Fatal("未确认恢复或缺少安全备份")
			}
			var before, after int
			if err := a.db.QueryRow(`SELECT (SELECT count(*) FROM kb_books WHERE id=?),(SELECT count(*) FROM kb_books WHERE id=?)`, saved.ID, extra.ID).Scan(&before, &after); err != nil || before != 1 || after != 0 || extra.ID == "" {
				t.Fatal("知识库恢复后的数据错误")
			}
			call(base+"/delete", kbPayload{"id": made.ID, "confirm": "删除备份"}, 409, nil)
			fresh := testutil.Request(t, api, base, "", 200, auth...).Header().Get("X-KB-Instance")
			if fresh == "" || fresh == instance {
				t.Fatal("恢复后实例未轮换")
			}
			instance = fresh
			call(base+"/delete", kbPayload{"id": made.ID}, 400, nil)
			call(base+"/delete", kbPayload{"id": made.ID, "confirm": "删除备份"}, 200, nil)
			call(base, nil, 200, &catalog)
			if len(catalog.Items) != 1 || catalog.Items[0].ID != restored.Safety.ID {
				t.Fatal("删除逻辑备份后安全备份应保留")
			}
		})
	}
}
