package weixin

import (
	"encoding/json"
	"testing"
)

func TestMessageIdentity(t *testing.T) {
	for _, test := range []struct{ raw, client, want string }{
		{"18446744073709551615", "fallback", "18446744073709551615"},
		{`"18446744073709551615"`, "", "18446744073709551615"},
		{`"0"`, "123", "client:123"},
		{"null", "123", "client:123"},
		{"0", "", ""},
		{"", " ", ""},
		{"false", "other", ""},
		{"1.5", "", ""},
		{`"client:123"`, "", ""},
	} {
		in := incoming{ID: json.RawMessage(test.raw), ClientID: test.client}
		if got := in.id(); got != test.want {
			t.Fatalf("消息号 %q 客户端 %q，得到 %q", test.raw, test.client, got)
		}
	}
}
