// Package archive extracts the payload components shipped in the offline
// bundle (docs/offline-installer-plan.md Part B): .zip for Windows
// components, .tar.gz for Linux components (including the pgsql-linux-amd64
// bundle produced by buildtools/pgbundle, which — unlike the others —
// contains real symlinks that must be recreated faithfully).
package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ExtractZip extracts every entry in zipPath into destDir, preserving each
// entry's file mode.
func ExtractZip(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer r.Close()

	for _, f := range r.File {
		destPath, err := safeJoin(destDir, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(destPath, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return err
		}
		if err := extractZipFile(f, destPath); err != nil {
			return fmt.Errorf("extract %s: %w", f.Name, err)
		}
	}
	return nil
}

func extractZipFile(f *zip.File, destPath string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	out, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, rc)
	return err
}

// ExtractTarGz extracts every entry in tarGzPath into destDir. Symlink
// entries are recreated as real symlinks — safe here because this code only
// ever actually runs on Linux (the Linux payload is the only thing shipped
// as .tar.gz; see build-bundle.ps1's per-OS payload assembly), where
// symlinks need no elevated privilege. It still compiles on Windows (Go's
// os.Symlink exists on both), but the Windows build never calls this on
// anything containing a symlink in practice.
func ExtractTarGz(tarGzPath, destDir string) error {
	f, err := os.Open(tarGzPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}

		destPath, err := safeJoin(destDir, hdr.Name)
		if err != nil {
			return err
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(destPath, os.FileMode(hdr.Mode)); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
				return err
			}
			_ = os.Remove(destPath)
			if err := os.Symlink(hdr.Linkname, destPath); err != nil {
				return fmt.Errorf("symlink %s -> %s: %w", destPath, hdr.Linkname, err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, os.FileMode(hdr.Mode))
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return fmt.Errorf("write %s: %w", destPath, copyErr)
			}
			if closeErr != nil {
				return closeErr
			}
		default:
			// Ignore anything else (hardlinks, device nodes, etc.) — none of
			// the pinned artifacts contain them.
		}
	}
}

// CopyFile copies a single file, preserving its mode (executable bits
// matter for binaries like pinger-setup itself).
func CopyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode())
	if err != nil {
		return err
	}
	defer out.Close()

	_, err = io.Copy(out, in)
	return err
}

// CopyDir recursively copies src into dst, preserving each file's mode
// (executable bits matter — the payload's app/bin/pinger(.exe) must stay
// executable). Used for payload components that ship already-extracted
// (app/bin, app/frontend-dist) rather than as an archive.
func CopyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		destPath := filepath.Join(dst, rel)

		if d.IsDir() {
			return os.MkdirAll(destPath, 0o755)
		}

		info, err := d.Info()
		if err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()

		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return err
		}
		out, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode())
		if err != nil {
			return err
		}
		defer out.Close()

		_, err = io.Copy(out, in)
		return err
	})
}

// ExtractZipFlatten extracts zipPath (whose entries all share one
// version-suffixed top-level directory, e.g. "prometheus-2.55.1.windows-amd64/"
// or "grafana-v11.4.0/" — both official upstream release archives) and
// renames that single directory to destDir, so templates can reference a
// stable "{{ .CurrentDir }}/prometheus" path across versions instead of
// baking the exact release directory name into every template.
func ExtractZipFlatten(zipPath, destDir string) error {
	return extractFlatten(destDir, func(tmp string) error { return ExtractZip(zipPath, tmp) })
}

// ExtractTarGzFlatten is ExtractZipFlatten for the Linux .tar.gz releases.
func ExtractTarGzFlatten(tarGzPath, destDir string) error {
	return extractFlatten(destDir, func(tmp string) error { return ExtractTarGz(tarGzPath, tmp) })
}

func extractFlatten(destDir string, extract func(tmpDir string) error) error {
	parent := filepath.Dir(destDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".extract-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	if err := extract(tmp); err != nil {
		return err
	}

	entries, err := os.ReadDir(tmp)
	if err != nil {
		return err
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		return fmt.Errorf("expected exactly one top-level directory in archive, got %d entries", len(entries))
	}

	_ = os.RemoveAll(destDir)
	return os.Rename(filepath.Join(tmp, entries[0].Name()), destDir)
}

// safeJoin joins base with an archive-supplied relative name, rejecting any
// path that would escape base (a zip/tar-slip guard).
func safeJoin(base, name string) (string, error) {
	name = strings.TrimPrefix(filepath.ToSlash(name), "/")
	joined := filepath.Join(base, filepath.FromSlash(name))
	baseClean := filepath.Clean(base) + string(os.PathSeparator)
	if !strings.HasPrefix(joined+string(os.PathSeparator), baseClean) && joined != filepath.Clean(base) {
		return "", fmt.Errorf("archive entry %q escapes destination directory", name)
	}
	return joined, nil
}
