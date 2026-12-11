// Package secrets generates the per-install credentials the offline
// installer needs (docs/offline-installer-plan.md Part E step 6 / Part J):
// JWT signing secret, DB password, Grafana admin password, Grafana service
// key. Nothing here is ever a fixed default — every value is freshly random
// per install, and callers must persist them with RestrictToOwner so no
// CHANGE_ME_IN_PRODUCTION-style secret ever lands on disk world-readable.
package secrets

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
)

// JWT returns 48 random bytes, base64-encoded — the exact format documented
// in deploy/templates/README.md's template-data contract for {{ .JWTSecret }}.
func JWT() (string, error) {
	b := make([]byte, 48)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// Token returns a random hex string of nBytes worth of entropy. Hex is used
// (rather than base64) because these values are embedded unescaped into a
// Postgres DSN URL, an .ini file, and XML/YAML — anywhere a base64 '+', '/'
// or '=' could require encoding this doesn't need it, so callers don't have
// to reason about escaping at every render site.
func Token(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// All generates every secret an install needs in one call.
type All struct {
	JWTSecret            string
	DBPassword           string
	GrafanaAdminPassword string
	GrafanaServiceKey    string
}

func Generate() (All, error) {
	var a All
	var err error
	if a.JWTSecret, err = JWT(); err != nil {
		return All{}, err
	}
	if a.DBPassword, err = Token(24); err != nil {
		return All{}, err
	}
	if a.GrafanaAdminPassword, err = Token(24); err != nil {
		return All{}, err
	}
	if a.GrafanaServiceKey, err = Token(32); err != nil {
		return All{}, err
	}
	return a, nil
}

// WriteRestricted writes content to path, owner-only, creating parent
// directories as needed. See restrict_windows.go / restrict_linux.go for
// what "owner-only" means on each platform — a plain os.Chmod(0600) is not
// sufficient on Windows (it only toggles the read-only attribute, it does
// not touch the ACL that actually gates other users' read access).
func WriteRestricted(path string, content []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := restrictDir(dir); err != nil {
		return err
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		return err
	}
	return restrictFile(path)
}
