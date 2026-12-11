package reports

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
)

// Storage manages artifact files on the local filesystem.
// Files live at <BaseDir>/<jobID>/<filename>.
// The write path uses a .tmp suffix and an atomic rename so a reader never
// sees a partially-written file.
type Storage struct {
	BaseDir string
}

// NewStorage returns a Storage rooted at baseDir.
func NewStorage(baseDir string) *Storage {
	return &Storage{BaseDir: baseDir}
}

// WriteArtifact writes content to <BaseDir>/<jobID>/<filename>.tmp,
// computes its SHA-256 checksum, closes the file, atomically renames it to
// <BaseDir>/<jobID>/<filename>, and returns the hex checksum and byte count.
// On any failure the temporary file is removed.
func (s *Storage) WriteArtifact(jobID, filename string, content []byte) (checksum string, size int64, err error) {
	dir := filepath.Join(s.BaseDir, jobID)
	if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
		return "", 0, fmt.Errorf("storage: mkdir %s: %w", dir, mkErr)
	}

	final := filepath.Join(dir, filename)
	tmp := final + ".tmp"

	f, openErr := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if openErr != nil {
		return "", 0, fmt.Errorf("storage: create tmp: %w", openErr)
	}

	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()

	n, writeErr := f.Write(content)
	closeErr := f.Close()
	if writeErr != nil {
		err = fmt.Errorf("storage: write tmp: %w", writeErr)
		return
	}
	if closeErr != nil {
		err = fmt.Errorf("storage: close tmp: %w", closeErr)
		return
	}

	h := sha256.Sum256(content)
	checksum = hex.EncodeToString(h[:])
	size = int64(n)

	if err = os.Rename(tmp, final); err != nil {
		err = fmt.Errorf("storage: rename: %w", err)
		return
	}
	return checksum, size, nil
}

// ReadArtifact reads and returns the artifact content at <BaseDir>/<jobID>/<filename>.
func (s *Storage) ReadArtifact(jobID, filename string) ([]byte, error) {
	path := filepath.Join(s.BaseDir, jobID, filename)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("storage: read %s/%s: %w", jobID, filename, err)
	}
	return data, nil
}

// RemoveTmp removes the temporary write file for a given artifact if it exists.
func (s *Storage) RemoveTmp(jobID, filename string) {
	_ = os.Remove(filepath.Join(s.BaseDir, jobID, filename+".tmp"))
}

// RemoveAll deletes the job's entire artifact directory.
func (s *Storage) RemoveAll(jobID string) {
	_ = os.RemoveAll(filepath.Join(s.BaseDir, jobID))
}
