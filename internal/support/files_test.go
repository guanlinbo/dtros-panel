package support

import (
	"bytes"
	"testing"
)

func TestSniff(t *testing.T) {
	for want, data := range map[string][]byte{
		"image/png":       append([]byte("\x89PNG\r\n\x1a\n"), 0),
		"image/jpeg":      {0xFF, 0xD8, 0xFF, 0xE0, 0, 0},
		"image/gif":       []byte("GIF89a......"),
		"image/webp":      []byte("RIFF\x00\x00\x00\x00WEBPVP8 "),
		"application/pdf": []byte("%PDF-1.7\n"),
		"text/plain":      []byte("你好，附件"),
	} {
		if got, ok := sniff(data); !ok || got != want {
			t.Fatalf("%s sniffed as %q %v", want, got, ok)
		}
	}
	for _, data := range [][]byte{[]byte("<html></html>"), []byte("MZ\x90\x00"), []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), bytes.Repeat([]byte{0xff, 0xfe}, 8)} {
		if got, ok := sniff(data); ok {
			t.Fatalf("%q accepted as %s", data, got)
		}
	}
}

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{"report.pdf": "report.pdf", "../../etc/passwd": "_.._etc_passwd", "a\"b\r\n.png": "a_b__.png", "": "file", "...": "file", "中文.txt": "__.txt"} {
		if got := cleanName(in); got != want {
			t.Fatalf("%q => %q want %q", in, got, want)
		}
	}
	if len(cleanName(string(bytes.Repeat([]byte("a"), 300)))) > 100 {
		t.Fatal("long name not truncated")
	}
}

func TestText(t *testing.T) {
	if !text("多行\n内容\t制表", 10) || text("  ", 10) || text("a\x00b", 10) || text("abcdef", 5) || text(string([]byte{0xff}), 10) {
		t.Fatal("text validation")
	}
}
