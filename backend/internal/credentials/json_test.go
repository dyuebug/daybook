package credentials

import (
	"testing"
)

func TestDecodeLegacyAndProtected(t *testing.T) {
	type config struct{ Target string }
	want := config{"example"}
	encoded, err := Encode(want)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{encoded, `{"Target":"example"}`} {
		var got config
		if err := Decode(raw, &got); err != nil || got != want {
			t.Fatalf("decode: %+v %v", got, err)
		}
	}
	if Decode("invalid", &config{}) == nil {
		t.Fatal("accepted malformed configuration")
	}
}
