package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func writeZip(t *testing.T, path string, files map[string]string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestExtractZipBasic(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "test.zip")
	writeZip(t, zipPath, map[string]string{
		"bin/pinger.exe":      "fake-binary-content",
		"frontend/index.html": "<html></html>",
	})

	destDir := filepath.Join(dir, "extracted")
	if err := ExtractZip(zipPath, destDir); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(destDir, "bin", "pinger.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "fake-binary-content" {
		t.Errorf("content mismatch: %q", got)
	}
}

func TestExtractZipRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "evil.zip")

	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../../../escaped.txt")
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("pwned"))
	zw.Close()
	f.Close()

	destDir := filepath.Join(dir, "extracted")
	err = ExtractZip(zipPath, destDir)
	if err == nil {
		t.Fatal("expected an error for a path-traversal zip entry, got nil")
	}
}

func writeTarGz(t *testing.T, path string, entries []tarEntry) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{
			Name:     e.name,
			Typeflag: e.typeflag,
			Mode:     e.mode,
			Size:     int64(len(e.content)),
			Linkname: e.linkname,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if hdr.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
}

type tarEntry struct {
	name     string
	typeflag byte
	mode     int64
	content  string
	linkname string
}

func TestExtractTarGzPreservesSymlinksAndModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs elevated privilege on Windows; this path only runs in practice on Linux (see archive.go doc comment)")
	}
	dir := t.TempDir()
	tarPath := filepath.Join(dir, "pg.tar.gz")
	writeTarGz(t, tarPath, []tarEntry{
		{name: "bin/postgres", typeflag: tar.TypeReg, mode: 0o755, content: "fake-postgres-binary"},
		{name: "lib/libpq.so.5.16", typeflag: tar.TypeReg, mode: 0o755, content: "fake-lib"},
		{name: "lib/libpq.so.5", typeflag: tar.TypeSymlink, linkname: "libpq.so.5.16"},
	})

	destDir := filepath.Join(dir, "extracted")
	if err := ExtractTarGz(tarPath, destDir); err != nil {
		t.Fatal(err)
	}

	info, err := os.Lstat(filepath.Join(destDir, "lib", "libpq.so.5"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatal("libpq.so.5 was not recreated as a symlink")
	}
	target, err := os.Readlink(filepath.Join(destDir, "lib", "libpq.so.5"))
	if err != nil {
		t.Fatal(err)
	}
	if target != "libpq.so.5.16" {
		t.Errorf("symlink target = %q, want libpq.so.5.16", target)
	}

	binInfo, err := os.Stat(filepath.Join(destDir, "bin", "postgres"))
	if err != nil {
		t.Fatal(err)
	}
	if binInfo.Mode().Perm()&0o111 == 0 {
		t.Error("bin/postgres lost its executable bit")
	}
}

func TestCopyDirPreservesExecutableBit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("exec bit is not meaningful on NTFS; this matters on the Linux payload path")
	}
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(src, "bin", "pinger")
	if err := os.WriteFile(binPath, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "readme.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "copied")
	if err := CopyDir(src, dst); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(filepath.Join(dst, "bin", "pinger"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Error("copied pinger binary lost its executable bit")
	}
}

func TestExtractZipFlattenAgainstRealPrometheusArchive(t *testing.T) {
	cache := filepath.Join("..", "..", "..", "third_party", "cache", "prometheus-2.55.1.windows-amd64.zip")
	if _, err := os.Stat(cache); err != nil {
		t.Skipf("cached prometheus archive not present: %v", err)
	}
	destDir := filepath.Join(t.TempDir(), "prometheus")
	if err := ExtractZipFlatten(cache, destDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(destDir, "prometheus.exe")); err != nil {
		t.Fatalf("expected %s/prometheus.exe after flattening, got: %v", destDir, err)
	}
}

func TestExtractTarGzRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	tarPath := filepath.Join(dir, "evil.tar.gz")
	writeTarGz(t, tarPath, []tarEntry{
		{name: "../../escaped.txt", typeflag: tar.TypeReg, mode: 0o644, content: "pwned"},
	})

	destDir := filepath.Join(dir, "extracted")
	if err := ExtractTarGz(tarPath, destDir); err == nil {
		t.Fatal("expected an error for a path-traversal tar entry, got nil")
	}
}
