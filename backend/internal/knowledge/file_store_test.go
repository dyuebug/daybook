package knowledge

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"testing/iotest"
)

func TestWriteAttachmentFile(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	const content = "原始附件内容"
	name, ext, err := fileName(`..\..\临时/原稿.TXT`)
	if err != nil || name != "原稿.TXT" || ext != "txt" {
		t.Fatalf("%s %s %v", name, ext, err)
	}
	info := storedFile{Name: name, Ext: ext}
	if err := writeFile(root, "first", strings.NewReader(content), int64(len(content)), &info); err != nil {
		t.Fatal(err)
	}
	if info.SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte(content))) || info.Size != int64(len(content)) {
		t.Fatal("摘要或字节数不符")
	}
	if err := writeFile(root, "first", strings.NewReader("覆盖"), 20, &info); err == nil {
		t.Fatal("不得覆盖已有文件")
	}
	for _, tc := range []struct {
		src  io.Reader
		want error
	}{
		{strings.NewReader(content), errRequestSize},
		{strings.NewReader("\x00"), errFileType},
		{iotest.ErrReader(io.ErrUnexpectedEOF), io.ErrUnexpectedEOF},
	} {
		if err := writeFile(root, "failed", tc.src, 5, &info); err != tc.want {
			t.Fatalf("错误处理 %v，期望 %v", err, tc.want)
		}
		if _, err := root.Stat("failed"); !os.IsNotExist(err) {
			t.Fatal("失败后残留文件")
		}
	}
}
