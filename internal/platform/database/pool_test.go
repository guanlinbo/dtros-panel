package database

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"dtros.panel/backend/internal/platform/config"
	"dtros.panel/backend/internal/platform/dbtls"
)

func TestVerifiesServer(t *testing.T) {
	dir := t.TempDir()
	o := dbtls.Options{CADir: dir, ServerDir: dir, TrustDir: dir, Hosts: []string{"postgres"}, UID: -1, GID: -1}
	if _, err := dbtls.Ensure(o); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "ca.crt")
	cases := map[string]bool{
		"sslmode=verify-full&sslrootcert=" + root: true,
		"sslmode=verify-ca&sslrootcert=" + root:   false,
		"sslmode=require":                         false,
		"sslmode=prefer":                          false,
		"sslmode=allow":                           false,
		"sslmode=disable":                         false,
	}
	for query, want := range cases {
		c, err := pgconn.ParseConfig("postgres://u:p@postgres/dtros?" + query)
		if err != nil {
			t.Fatal(query, err)
		}
		if got := VerifiesServer(*c); got != want {
			t.Errorf("%s: got %v", query, got)
		}
	}
	// 多主机时每个回退目标都须校验。
	c, err := pgconn.ParseConfig("postgres://u:p@postgres,localhost/dtros?sslmode=verify-full&sslrootcert=" + root)
	if err != nil || len(c.Fallbacks) == 0 || !VerifiesServer(*c) {
		t.Fatal("multi-host verify-full rejected", err)
	}
	c.Fallbacks[0].TLSConfig = nil
	if VerifiesServer(*c) {
		t.Fatal("plaintext fallback accepted")
	}
}

func TestOpenRequiresTLS(t *testing.T) {
	c := config.Config{DatabaseURL: "postgres://u:p@127.0.0.1:1/dtros?sslmode=disable", PoolSize: 2, DatabaseRequireTLS: true}
	if _, err := Open(t.Context(), c); err == nil || !strings.Contains(err.Error(), "verify-full") {
		t.Fatalf("plaintext accepted: %v", err)
	}
	c.DatabaseURL = "::bad::"
	if _, err := Open(t.Context(), c); err == nil {
		t.Fatal("invalid URL accepted")
	}
}
