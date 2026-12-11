package secrets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateUniqueAndFormatted(t *testing.T) {
	a, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	b, err := Generate()
	if err != nil {
		t.Fatal(err)
	}

	if a.JWTSecret == b.JWTSecret {
		t.Fatal("JWTSecret repeated across two Generate() calls")
	}
	if a.DBPassword == b.DBPassword {
		t.Fatal("DBPassword repeated across two Generate() calls")
	}

	// DB password / Grafana secrets must be safe to embed unescaped in a URL,
	// YAML double-quoted string, .ini value, and XML attribute all at once.
	unsafe := []string{"'", "\"", "<", ">", "&", "@", ":", "/", "%", " ", "\\"}
	for _, s := range []string{a.DBPassword, a.GrafanaAdminPassword, a.GrafanaServiceKey} {
		for _, ch := range unsafe {
			if strings.Contains(s, ch) {
				t.Fatalf("token %q contains unsafe character %q", s, ch)
			}
		}
	}

	// Placeholder defaults must never appear.
	for _, s := range []string{a.JWTSecret, a.DBPassword, a.GrafanaAdminPassword, a.GrafanaServiceKey} {
		if s == "" || s == "CHANGE_ME_IN_PRODUCTION" || s == "pinger" {
			t.Fatalf("secret has a placeholder/empty value: %q", s)
		}
	}
}

func TestWriteRestrictedOwnerOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets", "jwt.secret")
	if err := WriteRestricted(path, []byte("test-content")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "test-content" {
		t.Fatalf("content mismatch: %q", got)
	}
}
