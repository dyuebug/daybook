package tasks

import (
	"fmt"
	"testing"
)

func TestSegmentConcurrentReplayAndPromotion(t *testing.T) {
	c := newBlockClient(t)
	task, err := Create(c.db, Task{Title: "拆分交付", EstimateMinutes: 120, Schedule: Schedule{DueDate: "2030-01-03"}})
	alertCheck(t, err)
	path := fmt.Sprintf("%d/time-block", task.ID)
	var first, pair Task
	c.check(path, c.set("first", 1, 0), 200, &first)
	added := c.set("second", 2, 1800)
	added["action"] = "add"
	for range 3 {
		c.check(path, added, 200, &pair)
	}
	if len(pair.TimeBlocks) != 2 || pair.TimeBlocks[0].BlockID != first.BlockID || first.BlockID == 0 || pair.TimeBlocks[1].BlockID <= first.BlockID {
		t.Fatal(pair)
	}
	c.check(path, c.set("ambiguous", 3, 3600), 409, nil)
	stale := c.set("foreign", 3, 3600)
	stale["blockId"] = 9999
	c.check(path, stale, 409, nil)
	c.check(path, map[string]any{"instance": c.instance, "version": 3, "requestId": "unsafe", "action": "clear"}, 409, nil)
	results := make(chan int, 2)
	for i, b := range pair.TimeBlocks {
		cmd := c.set(fmt.Sprintf("move%d", i), 3, b.StartAt+60)
		cmd["blockId"] = b.BlockID
		go func() { results <- c.send(path, cmd).Code }()
	}
	x, y := <-results, <-results
	if !(x == 200 && y == 409 || x == 409 && y == 200) {
		t.Fatal(x, y)
	}
	after, err := Get(c.db, task.ID)
	alertCheck(t, err)
	if after.Version != 4 || len(after.TimeBlocks) != 2 || after.TimeBlocks[0].StartAt+after.TimeBlocks[1].StartAt != 1860 {
		t.Fatal(after)
	}
	second := after.TimeBlocks[1]
	var left Task
	c.check(path, map[string]any{"action": "clear", "blockId": first.BlockID, "version": 4, "requestId": "promote", "instance": c.instance}, 200, &left)
	if left.BlockID != second.BlockID || len(left.TimeBlocks) != 1 || *left.TimeBlock != second.TimeBlock || left.Schedule != task.Schedule || left.EstimateMinutes != 120 {
		t.Fatal(left)
	}
	c.count("task_requests", 4)
	c.count("task_segments", 1)
	c.count("task_activity WHERE action='block'", 4)
	c.check(path, c.set("legacy", 5, 5400), 200, nil)
	c.check(fmt.Sprint(task.ID), map[string]any{"status": "doing", "version": 6, "estimateMinutes": 90, "instance": c.instance, "requestId": "status"}, 200, nil)
	var history struct {
		OriginalEstimate int
		Items            []activity
	}
	url := fmt.Sprintf("%d/activity?instance=", task.ID)
	c.check(url+"wrong", nil, 409, nil)
	c.check(url+c.instance, nil, 200, &history)
	if history.OriginalEstimate != 120 || len(history.Items) != 7 || history.Items[0].Status != "doing" || history.Items[0].Estimate != 90 {
		t.Fatal(history)
	}
}
