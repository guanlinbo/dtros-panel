//go:build integration

package tests

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"dtros.panel/backend/internal/nodes"
)

// TestNodeEnrollment 覆盖一键安装：安装命令、脚本与程序下载、自助换发与确认、凭证重用、管理员轮换竞争、上限和并发。
func TestNodeEnrollment(t *testing.T) {
	c := setup(t)
	admin, next := c.owner(t)
	node := func(token, method, path string, status int) []byte {
		t.Helper()
		return c.callWith(t, nodeHeader(token), method, "node/"+path, "", nil, status)
	}
	created := decode[struct {
		ID             string
		Token          string
		InstallCommand string `json:"install_command"`
	}](t, c.call(t, "POST", "admin/nodes", admin, body{"name": "sg-1", "region": "SG", "endpoint": "trojan://sg-1.example.test:443", "multiplier_bps": 10000, "otp": next()}, 200))
	want := "curl -fsSL 'https://panel.example.test/api/v1/node/install.sh' | sudo DTROS_NODE_TOKEN='" + created.Token + "' bash -s -- --panel 'https://panel.example.test' --id '" + created.ID + "'"
	if created.InstallCommand != want {
		t.Fatalf("install command %q", created.InstallCommand)
	}

	script := c.request("GET", "node/install.sh", "", nil)
	if script.Code != 200 || !strings.HasPrefix(script.Body.String(), "#!/usr/bin/env bash") || script.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("install script %d", script.Code)
	}
	if bin := c.request("GET", "node/dist/amd64", "", nil); bin.Code != 200 || bin.Body.String() != "node-binary" {
		t.Fatalf("dist amd64 %d", bin.Code)
	}
	for _, arch := range []string{"arm64", "386", "..%2Fsecret"} {
		if w := c.request("GET", "node/dist/"+arch, "", nil); w.Code != 404 {
			t.Errorf("dist %s status %d", arch, w.Code)
		}
	}

	// 换发后新旧并存，确认后安装命令中的旧令牌失效，新令牌可用，重复确认幂等。
	first := decode[nodes.Renewed](t, node(created.Token, "POST", "credential", 200)).Token
	node(first, "POST", "credential/confirm", 200)
	node(created.Token, "GET", "snapshot", 401)
	node(created.Token, "POST", "credential", 401)
	node(first, "GET", "snapshot", 200)
	node(first, "POST", "credential/confirm", 200)

	// 管理员轮换与节点确认竞争：已被轮换撤销的令牌不能再换发或撤销新令牌。
	pending := decode[nodes.Renewed](t, node(first, "POST", "credential", 200)).Token
	rotated := decode[struct{ Token string }](t, c.call(t, "POST", "admin/nodes/"+created.ID+"/credential", admin, body{"otp": next()}, 200)).Token
	node(pending, "POST", "credential/confirm", 401)
	node(first, "POST", "credential", 401)
	node(rotated, "GET", "snapshot", 200)

	// 并发换发受节点行锁串行化，有效凭证不超过上限，超出返回 409。
	var wg sync.WaitGroup
	statuses := make(chan int, 8)
	for range 8 {
		wg.Go(func() {
			w := c.requestWith(http.Header{"Authorization": {"Node " + rotated}}, "POST", "node/credential", "", nil)
			statuses <- w.Code
		})
	}
	wg.Wait()
	close(statuses)
	ok, conflict := 0, 0
	for s := range statuses {
		switch s {
		case 200:
			ok++
		case 409:
			conflict++
		default:
			t.Errorf("unexpected status %d", s)
		}
	}
	if ok != 3 || conflict != 5 {
		t.Fatalf("concurrent renew ok=%d conflict=%d", ok, conflict)
	}
	var active int
	requireOK(t, c.pool.QueryRow(t.Context(), "SELECT count(*) FROM node_credentials WHERE node_id=$1 AND revoked_at IS NULL", created.ID).Scan(&active))
	if active != 4 {
		t.Fatalf("active credentials %d", active)
	}
	node(rotated, "POST", "credential/confirm", 200)
	requireOK(t, c.pool.QueryRow(t.Context(), "SELECT count(*) FROM node_credentials WHERE node_id=$1 AND revoked_at IS NULL", created.ID).Scan(&active))
	if active != 1 {
		t.Fatalf("active credentials after confirm %d", active)
	}
	c.callWith(t, http.Header{"Authorization": {"Bearer " + admin}}, "POST", "node/credential", "", nil, 401)
}
