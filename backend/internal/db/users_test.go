package db

import (
	"context"
	"errors"
	"testing"
)

// TestCreateUserRejectsBlankUsername verifies that the store-level guard
// catches blank and whitespace-only usernames before any SQL is executed.
// This protects against admin scripts, import tools, and other maintenance
// paths that call CreateUser directly without going through the HTTP handler.
func TestCreateUserRejectsBlankUsername(t *testing.T) {
	t.Parallel()

	cases := []struct {
		label    string
		username string
	}{
		{"empty string", ""},
		{"single space", " "},
		{"multiple spaces", "   "},
		{"tab only", "\t"},
		{"newline only", "\n"},
		{"mixed whitespace", " \t\n "},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.label, func(t *testing.T) {
			t.Parallel()
			// A nil pool means any SQL execution would panic, so if the guard
			// fires first the test passes; if the guard is missing it panics.
			_, err := (&Store{}).CreateUser(context.Background(), tc.username, nil, "user", nil, "")
			if err == nil {
				t.Fatalf("CreateUser(%q) succeeded, want ErrBlankUsername", tc.username)
			}
			if !errors.Is(err, ErrBlankUsername) {
				t.Fatalf("CreateUser(%q) error = %v, want ErrBlankUsername", tc.username, err)
			}
		})
	}
}

// TestCreateUserMigrationConstraintSQLIsPresent verifies that the migration
// file for the blank-username constraint exists and contains the expected DDL.
// This catches accidental deletion or corruption of the migration without
// requiring a live database.
func TestCreateUserMigrationConstraintSQLIsPresent(t *testing.T) {
	t.Parallel()

	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		t.Fatalf("read migrations dir: %v", err)
	}

	const constraintMigration = "016_users_username_not_blank.sql"
	found := false
	for _, e := range entries {
		if e.Name() == constraintMigration {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("migration %s not found in embedded migrations", constraintMigration)
	}

	raw, err := migrationsFS.ReadFile("migrations/" + constraintMigration)
	if err != nil {
		t.Fatalf("read %s: %v", constraintMigration, err)
	}
	content := string(raw)

	checks := []struct {
		desc    string
		snippet string
	}{
		{"deletes existing blank rows", "DELETE FROM users WHERE btrim(username) = ''"},
		{"adds NOT BLANK constraint", "btrim(username) <> ''"},
	}
	for _, chk := range checks {
		if !containsIgnoreCase(content, chk.snippet) {
			t.Errorf("migration missing %s; expected to find %q in:\n%s", chk.desc, chk.snippet, content)
		}
	}
}

func containsIgnoreCase(s, substr string) bool {
	return len(s) >= len(substr) &&
		func() bool {
			ls, lsub := []rune(s), []rune(substr)
			for i := 0; i <= len(ls)-len(lsub); i++ {
				match := true
				for j, r := range lsub {
					sr := ls[i+j]
					if sr >= 'A' && sr <= 'Z' {
						sr += 32
					}
					rr := r
					if rr >= 'A' && rr <= 'Z' {
						rr += 32
					}
					if sr != rr {
						match = false
						break
					}
				}
				if match {
					return true
				}
			}
			return false
		}()
}
