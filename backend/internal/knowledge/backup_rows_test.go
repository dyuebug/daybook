package knowledge

import (
	"bytes"
	"strings"
	"testing"
)

func BenchmarkBackupRows(b *testing.B) {
	input := bytes.Repeat([]byte("[\"doc42\",\"中文标题\",null,9223372036854775807,0.75,1,2,3,4]\n"), 1000)
	b.ReportAllocs()
	b.SetBytes(int64(len(input)))
	for b.Loop() {
		if err := readSnapshotRows(bytes.NewReader(input), func([]any) error { return nil }); err != nil {
			b.Fatal(err)
		}
	}
}

func TestBackupRows(t *testing.T) {
	count := 0
	body := "  [9223372036854775807,0.125,null,\"中文\"]\t\r\n[-9223372036854775808,1.25e-1,null,\"中文\"]"
	err := readSnapshotRows(strings.NewReader(body), func(row []any) error {
		want := []int64{1<<63 - 1, -1 << 63}
		if count >= len(want) || len(row) != 4 || row[0] != want[count] || row[1] != 0.125 || row[2] != nil || row[3] != "中文" {
			t.Fatalf("解码精度异常 %v", row)
		}
		count++
		return nil
	})
	if err != nil || count != 2 {
		t.Fatal(err, count)
	}
	for _, bad := range []string{"", "[1] [2]", "[1]\u00a0", "[1]true", "[1]x", "[1,\n2]", "[1e9999]", "[true]", "[{}]", "[[2]]", "[\"\xff\"]", `["\u0000"]`, "[\"" + strings.Repeat("a", 16<<20) + "\"]"} {
		if err = readSnapshotRows(strings.NewReader(bad+"\n"), func([]any) error { return nil }); err == nil {
			t.Fatalf("接受了格式错误的 JSON 行，长度 %d", len(bad))
		}
	}
}
