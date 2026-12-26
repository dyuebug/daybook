package knowledge

import (
	"archive/zip"
	"bytes"
	"image"
	"image/png"
	"os"
	"testing"
)

func TestVerifyAttachmentFile(t *testing.T) {
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 3, 7))); err != nil {
		t.Fatal(err)
	}
	var doc bytes.Buffer
	z := zip.NewWriter(&doc)
	for _, name := range []string{"[Content_Types].xml", "word/document.xml"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte("<test/>")); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, tc := range []struct {
		ext  string
		body []byte
		ok   bool
	}{
		{"png", pngBytes.Bytes(), true},
		{"jpg", pngBytes.Bytes(), false},
		{"gif", []byte("GIF89a"), false},
		{"png", []byte("<svg/>"), false},
		{"svg", []byte("<svg/>"), false},
		{"md", []byte("## 中文标题"), true},
		{"txt", []byte("123\x00"), false},
		{"txt", []byte("\xff"), false},
		{"txt", nil, false},
		{"pdf", []byte("%PDF-1.7\n%%EOF"), true},
		{"pdf", []byte("empty"), false},
		{"zip", doc.Bytes(), true},
		{"docx", doc.Bytes(), true},
		{"xlsx", doc.Bytes(), false},
		{"doc", doc.Bytes(), false},
		{"zip", []byte("PK\x03\x04"), false},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			f, err := os.CreateTemp(dir, "sample-")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if _, err := f.Write(tc.body); err != nil {
				t.Fatal(err)
			}
			w, h, ok := verifyFile(f, int64(len(tc.body)), tc.ext)
			if ok != tc.ok || ok && tc.ext == "png" && (w != 3 || h != 7) {
				t.Fatalf("got %d x %d, valid=%v", w, h, ok)
			}
		})
	}
}
