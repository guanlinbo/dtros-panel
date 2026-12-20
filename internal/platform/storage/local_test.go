package storage

import (
	"io"
	"os"
	"testing"
)

func TestLocal(t *testing.T) {
	if _, err := NewLocal(""); err == nil {
		t.Fatal("empty dir accepted")
	}
	if _, err := NewLocal(t.TempDir() + "/missing"); err == nil {
		t.Fatal("missing dir accepted")
	}
	s, err := NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	key, err := s.Put([]byte("hello"))
	if err != nil || !valid(key) {
		t.Fatal(key, err)
	}
	r, err := s.Open(key)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(r)
	_ = r.Close()
	if string(data) != "hello" {
		t.Fatal(string(data))
	}
	for _, bad := range []string{"../etc/passwd", "", "abc", key + "x", "AAAAAAAAAAAAAAAAAAAAAAAAA/"} {
		if _, err := s.Open(bad); !os.IsNotExist(err) {
			t.Fatalf("%q opened", bad)
		}
	}
	if err = s.Delete(key); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Open(key); !os.IsNotExist(err) {
		t.Fatal("deleted object readable")
	}
	entries, _ := os.ReadDir(s.dir)
	if len(entries) != 0 {
		t.Fatal("temporary files left")
	}
}
