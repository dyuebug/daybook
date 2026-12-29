package buildinfo

import (
	"encoding/json"
	"testing"
)

func TestCurrent(t *testing.T) {
	before := Current()
	oldDirty := dirty
	defer func() { dirty = oldDirty }()
	for _, value := range []string{"true", "false", "unknown"} {
		dirty = value
		info := Current()
		if info.Version == "" || info.BuildID == "" || info.Commit == "" || info.ResourceVersion == "" || info.BuiltAt == "" {
			t.Fatalf("构建字段缺失 %+v", before)
		}
		raw, err := json.Marshal(info.Dirty)
		if err != nil || (value == "unknown" && string(raw) != "null") || (value != "unknown" && string(raw) != value) {
			t.Fatalf("dirty %s: %s %v", value, raw, err)
		}
	}
}

func TestCompare(t *testing.T) {
	info := Info{Version: "3", BuildID: "build", Commit: "commit", BuiltAt: "now", ResourceVersion: "assets"}
	if Compare(info, info) != "matched" || Compare(info, Info{}) != "unknown" {
		t.Fatal("未标记版本不得误判为匹配")
	}
	for _, tc := range []struct{ field func(*Info) *string }{
		{func(i *Info) *string { return &i.Version }},
		{func(i *Info) *string { return &i.BuildID }},
		{func(i *Info) *string { return &i.ResourceVersion }},
		{func(i *Info) *string { return &i.Commit }},
		{func(i *Info) *string { return &i.BuiltAt }},
	} {
		copy := info
		*tc.field(&copy) = "unknown"
		if Compare(info, copy) != "unknown" {
			t.Fatalf("未知字段 %+v", copy)
		}
		*tc.field(&copy) = "other"
		if Compare(info, copy) != "mismatch" {
			t.Fatalf("跨批次 %+v", copy)
		}
	}
}

func TestCompareWorktreeState(t *testing.T) {
	modified := true
	clean := false
	front := Info{Version: "3", BuildID: "build", Commit: "commit", BuiltAt: "now", ResourceVersion: "assets", Dirty: &modified}
	back := front
	back.Dirty = &clean
	if Compare(front, back) != "mismatch" {
		t.Fatal("已知工作区状态矛盾，不应显示同批匹配")
	}
}
