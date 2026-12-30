package agent

import "testing"

func TestStrictModelIntent(t *testing.T) {
	for _, raw := range []string{
		`{"steps":[]}`, `{"steps":[{"tool":"unknown","args":{}}]}`,
		`{"steps":[{"tool":"task.list","tool":"task.create","args":{"title":"x"}}]}`,
		`{"steps":[{"tool":"task.create","args":{"title":"x","id":0}}]}`,
		`{"steps":[{"tool":"task.list","args":{"title":null}}]}`,
		`{"steps":[{"tool":"task.complete","args":{"id":-1}}]}`,
		`{"steps":[{"tool":"calendar.query","args":{"date":"2025-02-29"}}]}`,
		`{"steps":[{"tool":"health.drink","args":{"ml":1,"unit":"L"}}]}`,
		`{"steps":[{"tool":"habit.check","args":{}}]}`,
		`{"steps":[{"tool":"finance.preview","args":{"title":"x","amount":"1.234","kind":"income"}}]}`,
		`{"steps":[{"tool":"finance.preview","args":{"title":"x","amount":"1","kind":"transfer"}}]}`,
		`{"steps":[{"tool":"finance.confirm","args":{"title":"x","amount":"1","kind":"income"}}]}`,
		`{"steps":[{"tool":"note.create","args":{"title":"x"},"binding":"abc"}]}`,
		`{"steps":[{"tool":"task.list","args":{}}],"confirm":true}`,
		`{"steps":[{"tool":"task.list","args":{}}]}{}`,
	} {
		if _, err := decodeIntent(raw); err == nil {
			t.Fatalf("接受非法候选 %s", raw)
		}
	}
}
