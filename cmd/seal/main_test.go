package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	none := func(string) string { return "" }
	var key bytes.Buffer
	if err := run([]string{"keygen"}, nil, &key, none); err != nil {
		t.Fatal(err)
	}
	idFile := filepath.Join(t.TempDir(), "id")
	if err := os.WriteFile(idFile, key.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	var pub bytes.Buffer
	if err := run([]string{"recipient", "-i", idFile}, nil, &pub, none); err != nil {
		t.Fatal(err)
	}
	recipient := strings.TrimSpace(pub.String())
	if !strings.Contains(key.String(), "# public key: "+recipient) {
		t.Fatal("recipient does not match keygen output")
	}
	// 公钥来自 -r 或环境变量。
	env := func(k string) string {
		if k == "DTROS_BACKUP_RECIPIENTS" {
			return recipient
		}
		return ""
	}
	for _, c := range []struct {
		args []string
		env  func(string) string
	}{{[]string{"encrypt", "-r", recipient}, none}, {[]string{"encrypt"}, env}} {
		var sealed, plain bytes.Buffer
		if err := run(c.args, strings.NewReader("backup bytes"), &sealed, c.env); err != nil {
			t.Fatal(err)
		}
		if err := run([]string{"decrypt", "-i", idFile}, &sealed, &plain, none); err != nil || plain.String() != "backup bytes" {
			t.Fatal("round trip", plain.String(), err)
		}
	}
	for _, bad := range [][]string{{}, {"nope"}, {"encrypt"}, {"decrypt"}, {"recipient", "-i", filepath.Join(t.TempDir(), "missing")}, {"keygen", "-x"}} {
		if err := run(bad, strings.NewReader(""), &bytes.Buffer{}, none); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}
