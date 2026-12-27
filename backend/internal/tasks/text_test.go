package tasks

import (
	"slices"
	"testing"
)

func TestTaskUnicodeSearch(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	list, err := CreateList(db, TaskList{Name: "École"})
	alertCheck(t, err)
	tag, err := CreateTag(db, Tag{Name: "İstanbul"})
	alertCheck(t, err)
	for i, item := range []Task{
		{Title: "École"},
		{Title: "描述", Body: "İstanbul ΟΣ"},
		{Title: "清单", ListID: list.ID},
		{Title: "标签", TagIDs: []int64{tag.ID}},
	} {
		_, err = Create(db, item)
		if err != nil {
			t.Fatalf("创建任务 %d: %v", i, err)
		}
	}
	for term, want := range map[string][]string{
		"école": {"École", "清单"}, "ecole": {}, "istanbul": {"描述", "标签"}, "οσ": {"描述"},
	} {
		items, err := List(db, Filter{Search: term})
		alertCheck(t, err)
		var got []string
		for _, item := range items {
			got = append(got, item.Title)
		}
		if !slices.Equal(got, want) {
			t.Errorf("搜索 %q 得到 %v，期望 %v", term, got, want)
		}
	}
}

func TestTaskTitleNaturalPages(t *testing.T) {
	db := openAlertDB(t, ":memory:")
	titles := []string{"任务10", "任务02", "任务2", "任务9007199254740993", "任务9007199254740992", "𠮷", "Ａ", "École", "école", "İstanbul", "istanbul"}
	for _, title := range titles {
		_, err := Create(db, Task{Title: title})
		alertCheck(t, err)
	}
	want := []string{"İstanbul", "istanbul", "École", "école", "任务02", "任务2", "任务10", "任务9007199254740992", "任务9007199254740993", "Ａ", "𠮷"}
	for _, desc := range []bool{false, true} {
		var got []string
		for offset := 0; offset < len(titles); offset += 3 {
			items, err := List(db, Filter{Sort: "title", Desc: desc, Limit: 3, Offset: offset})
			alertCheck(t, err)
			for _, item := range items {
				got = append(got, item.Title)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("降序 %v 得到 %v，期望 %v", desc, got, want)
		}
		slices.Reverse(want)
	}
}
