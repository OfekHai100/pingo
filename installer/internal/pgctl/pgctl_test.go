package pgctl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pinger/installer/internal/pgtune"
)

func TestWritePostgresConfAppendsManagedBlock(t *testing.T) {
	dataDir := t.TempDir()
	confPath := filepath.Join(dataDir, "postgresql.conf")
	if err := os.WriteFile(confPath, []byte("# initdb defaults\nmax_connections = 100\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	limits := pgtune.Compute(32 * 1024 * 1024 * 1024) // 32GiB -> 1536MB limit
	if err := WritePostgresConf(dataDir, 5432, limits); err != nil {
		t.Fatal(err)
	}

	content, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatal(err)
	}
	s := string(content)

	if !strings.Contains(s, "# initdb defaults") {
		t.Error("WritePostgresConf must append, not overwrite, initdb's own defaults")
	}
	for _, want := range []string{
		"listen_addresses = '127.0.0.1'",
		"port = 5432",
		"shared_buffers = 384MB",
		"effective_cache_size = 768MB",
		"max_connections = 50",
		"temp_file_limit = 2048MB",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("rendered postgresql.conf missing %q\n--- full content ---\n%s", want, s)
		}
	}
}
