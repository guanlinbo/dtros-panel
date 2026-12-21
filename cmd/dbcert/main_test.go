package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRun(t *testing.T) {
	root := t.TempDir()
	args := []string{"-owner", ""}
	for _, d := range []string{"ca", "tls", "trust"} {
		p := filepath.Join(root, d)
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
		args = append(args, "-"+d, p)
	}
	if err := run(append(args, "-host", " postgres , ,db.internal")); err != nil {
		t.Fatal(err)
	}
	if err := run(append(args, "-rotate")); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{"-owner", "70"}, {"-owner", "x:70"}, {"-owner", "-1:70"}, {"-unknown"}, {"-host", ","}} {
		if err := run(append(append([]string{}, args...), bad...)); err == nil {
			t.Fatalf("%v accepted", bad)
		}
	}
}
