package nodeagent

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnrollReplacesToken(t *testing.T) {
	p := &panel{token: "node_" + strings.Repeat("a", 40)}
	server := httptest.NewServer(p)
	defer server.Close()
	file := filepath.Join(t.TempDir(), "etc", "token")
	if err := Enroll(context.Background(), server.URL+"/", p.token, file); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(file)
	if err != nil || strings.TrimSpace(string(raw)) != p.renewed {
		t.Fatalf("token file %q %v", raw, err)
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != 0600 {
		t.Errorf("token file mode %v", info.Mode())
	}
	if p.confirm != "Node "+p.renewed {
		t.Errorf("confirm sent with %q", p.confirm)
	}
	if Enroll(context.Background(), server.URL, "node_"+strings.Repeat("x", 40), file) == nil {
		t.Error("unknown token enrolled")
	}
	for _, bad := range []string{"http://panel.example.test", "https://panel.example.test/path", "ftp://x"} {
		if Enroll(context.Background(), bad, p.token, file) == nil {
			t.Errorf("panel %s accepted", bad)
		}
	}
	if Enroll(context.Background(), server.URL, "short", file) == nil {
		t.Error("malformed token accepted")
	}
}

func TestInstallCommandQuotes(t *testing.T) {
	cmd := InstallCommand("https://panel.example.test/", "0194c5c8-0000-7000-8000-000000000001", "node_ABC'$(id)")
	want := `curl -fsSL 'https://panel.example.test/api/v1/node/install.sh' | sudo DTROS_NODE_TOKEN='node_ABC'\''$(id)' bash -s -- --panel 'https://panel.example.test' --id '0194c5c8-0000-7000-8000-000000000001'`
	if cmd != want {
		t.Fatalf("got  %s\nwant %s", cmd, want)
	}
}

func TestInstallScriptSyntax(t *testing.T) {
	if !strings.HasPrefix(string(InstallScript), "#!/usr/bin/env bash\n") {
		t.Fatal("missing shebang")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	cmd := exec.Command(bash, "-n")
	cmd.Stdin = strings.NewReader(string(InstallScript))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("bash -n: %v %s", err, out)
	}
}
