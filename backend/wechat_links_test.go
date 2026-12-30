package backend

import (
	"daybook/backend/internal/agent"
	"strings"
	"testing"
)

func TestWechat11CollectConfirmationAndReplay(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	const text = "收集：待整理\n喝水300毫升，午餐25元！"
	wxSend(t, a, in, "denied", text, "failed")
	agentCount(t, a, 0, "SELECT count(*) FROM link_items")
	in.Grants["inbox"] = true
	wxSend(t, a, in, "preview", text, "waiting_confirmation")
	in.Grants["inbox"] = false
	wxSend(t, a, in, "revoked", "确认", "failed")
	in.Grants["inbox"] = true
	for i, mode := range []string{"cautious", "balanced", "convenient"} {
		in.Mode = mode
		for range 3 {
			wxSend(t, a, in, "preview-"+mode, text, "waiting_confirmation")
		}
		agentCount(t, a, i, "SELECT count(*) FROM link_items")
		for range 3 {
			wxSend(t, a, in, "confirm-"+mode, "确认", "succeeded")
		}
		agentCount(t, a, i+1, "SELECT count(*) FROM link_items WHERE kind='inbox' AND category='wechat' AND title='待整理' AND description='喝水300毫升，午餐25元！'")
	}
	agentCount(t, a, 0, "SELECT count(*) FROM records")
	agentCount(t, a, 0, "SELECT count(*) FROM finance_transactions")
}

func TestWechat11CollectLongAndIdempotent(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	in.Grants["inbox"] = true
	body := strings.Repeat("一段长文字", 60) + "！"
	wxSend(t, a, in, "long", "/inbox "+body, "waiting_confirmation")
	wxSend(t, a, in, "ok", "确认", "succeeded")
	var got string
	if err := a.db.QueryRow("SELECT description FROM link_items").Scan(&got); err != nil || got != body {
		t.Fatalf("未保存完整长文: %v", err)
	}
	wxSend(t, a, in, "empty", "收集", "waiting_input")
	wxSend(t, a, in, "more", "待整理", "waiting_confirmation")
	wxSend(t, a, in, "cancel", "取消", "cancelled")
	agentCount(t, a, 1, "SELECT count(*) FROM link_items")
	step := wechatPrepared(t, a, "inbox.create", agent.Args{Title: "重复请求"})
	for range 2 {
		if _, err := a.executeWechat(t.Context(), step, "same-id"); err != nil {
			t.Fatal(err)
		}
	}
	other := wechatPrepared(t, a, "inbox.create", agent.Args{Title: "变更内容"})
	if _, err := a.executeWechat(t.Context(), other, "same-id"); err == nil {
		t.Fatal("同号不同内容必须冲突")
	}
	agentCount(t, a, 2, "SELECT count(*) FROM link_items")
	agentCount(t, a, 1, "SELECT count(*) FROM link_items WHERE title='重复请求'")
}

func TestWechat11CountsRespectScope(t *testing.T) {
	a := testApp(t)
	in := wxTestInput(a)
	for key, name := range map[string]string{"project": "项目", "goal": "目标", "tag": "全局标签", "inbox": "收集箱"} {
		text := "查询" + name
		wxSend(t, a, in, "deny-"+key, text, "failed")
		in.Grants[key] = true
		_, err := a.db.Exec(`INSERT INTO link_items(id,instance,kind,title,description,category,status,start,end,version,created,updated,options)
        VALUES(?,?,?,'敏感标题','','','active','','',1,0,0,'{}'),
              (?,?,?,'已归档','','','archived','','',1,0,0,'{}'),
              (?,'another',?,'另一个工作区','','','active','','',1,0,0,'{}')`, key, in.Instance, key, key+"-archive", in.Instance, key, key+"-other", key)
		if err != nil {
			t.Fatal(err)
		}
		if key == "goal" {
			if _, err = a.db.Exec("INSERT INTO link_items VALUES('money',?,'goal','金额目标','','money','active','','',1,0,0,'{}')", in.Instance); err != nil {
				t.Fatal(err)
			}
		}
		r := wxSend(t, a, in, "read-"+key, text, "succeeded")
		if !strings.Contains(r, name+" · 未归档 1 项") || strings.Contains(r, "敏感标题") {
			t.Fatal(r)
		}
		in.Grants[key] = false
		if r = wxSend(t, a, in, "replay-"+key, "上一条结果", "succeeded"); strings.Contains(r, "未归档") {
			t.Fatal(r)
		}
	}
}
