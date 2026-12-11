package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/config"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

// runCreateAdmin implements `pinger create-admin`. A fresh install has no way
// to produce a working admin through the API: register always creates an
// unapproved 'user' and approval itself requires an existing admin. This
// subcommand is that bootstrap path (used by the offline installer, and by
// hand per DEPLOYMENT.md).
//
// Idempotent: if the user already exists it is promoted to admin and approved;
// its password is only overwritten when --reset-password is given.
func runCreateAdmin(args []string) {
	fs := flag.NewFlagSet("create-admin", flag.ExitOnError)
	username := fs.String("username", "admin", "username for the admin account")
	passwordFile := fs.String("password-file", "", "read the password from this file (surrounding whitespace trimmed); \"-\" or omitted reads stdin")
	resetPassword := fs.Bool("reset-password", false, "overwrite the password if the user already exists")
	fs.Parse(args)

	password, err := readAdminPassword(*passwordFile)
	if err != nil {
		log.Fatalf("create-admin: %v", err)
	}
	if len(password) < 5 {
		log.Fatalf("create-admin: password must be at least 5 characters")
	}

	cfgPath := "config.yaml"
	if p := os.Getenv("CONFIG_PATH"); p != "" {
		cfgPath = p
	}
	cfg := config.MustLoad(cfgPath)

	store := db.MustOpen(cfg.DB)
	defer store.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	// The installer runs this before the backend's first boot, so the schema
	// may not exist yet. Migrations are embedded, idempotent, and guarded by
	// an advisory lock — safe to run here unconditionally.
	store.RunMigrations(ctx)

	hash, err := auth.HashPassword(password)
	if err != nil {
		log.Fatalf("create-admin: hashing password: %v", err)
	}

	existing, err := store.GetUserByUsername(ctx, *username)
	switch {
	case err == nil:
		if existing.Role != "admin" {
			if err := store.UpdateUserRole(ctx, existing.ID, "admin"); err != nil {
				log.Fatalf("create-admin: promoting %q to admin: %v", *username, err)
			}
		}
		if err := store.ApproveUser(ctx, existing.ID); err != nil && !errors.Is(err, domain.ErrAlreadyResolved) {
			log.Fatalf("create-admin: approving %q: %v", *username, err)
		}
		if *resetPassword {
			if err := store.UpdateUserPassword(ctx, existing.ID, hash); err != nil {
				log.Fatalf("create-admin: resetting password for %q: %v", *username, err)
			}
			fmt.Printf("create-admin: user %q already existed — now admin, approved, password reset\n", *username)
		} else {
			fmt.Printf("create-admin: user %q already existed — now admin and approved (password unchanged; use --reset-password to overwrite)\n", *username)
		}
	case errors.Is(err, pgx.ErrNoRows):
		now := time.Now()
		if _, err := store.CreateUser(ctx, *username, hash, "admin", &now, ""); err != nil {
			log.Fatalf("create-admin: creating %q: %v", *username, err)
		}
		fmt.Printf("create-admin: admin user %q created\n", *username)
	default:
		log.Fatalf("create-admin: looking up %q: %v", *username, err)
	}
}

// readAdminPassword reads the password from the given file, or from stdin when
// path is "" or "-". Surrounding whitespace (trailing newlines in particular)
// is trimmed so `echo password | pinger create-admin` behaves as expected.
func readAdminPassword(path string) (string, error) {
	var raw []byte
	var err error
	if path == "" || path == "-" {
		if path == "" {
			fmt.Fprintln(os.Stderr, "reading password from stdin (terminate with EOF / Ctrl+Z / Ctrl+D)...")
		}
		raw, err = io.ReadAll(os.Stdin)
	} else {
		raw, err = os.ReadFile(path)
	}
	if err != nil {
		return "", fmt.Errorf("reading password: %w", err)
	}
	password := strings.TrimSpace(string(raw))
	if password == "" {
		return "", fmt.Errorf("password is empty")
	}
	return password, nil
}
