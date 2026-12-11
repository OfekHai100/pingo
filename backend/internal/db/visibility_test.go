package db

import (
	"strings"
	"testing"
)

// TestDeviceVisibilityCondAdmin verifies that admin users get the literal "TRUE"
// predicate so all rows are visible without any JOIN/EXISTS overhead.
func TestDeviceVisibilityCondAdmin(t *testing.T) {
	t.Parallel()
	b := &shqb{}
	got := deviceVisibilityCond(b, true, 99)
	if got != "TRUE" {
		t.Fatalf("admin condition = %q, want %q", got, "TRUE")
	}
	if len(b.args) != 0 {
		t.Fatalf("admin condition added %d args, want 0", len(b.args))
	}
}

// TestDeviceVisibilityCondNonAdmin verifies that a non-admin condition
// references the user ID exactly three times (owner check + 2 EXISTS checks).
func TestDeviceVisibilityCondNonAdmin(t *testing.T) {
	t.Parallel()
	b := &shqb{}
	got := deviceVisibilityCond(b, false, 42)

	if got == "TRUE" {
		t.Fatal("non-admin should not get unconditional TRUE")
	}
	if len(b.args) != 1 {
		t.Fatalf("expected 1 arg (the userID), got %d", len(b.args))
	}
	if b.args[0] != int64(42) {
		t.Fatalf("arg = %v, want 42", b.args[0])
	}
	// The placeholder $1 must appear in all three positions.
	count := strings.Count(got, "$1")
	if count != 3 {
		t.Fatalf("$1 appears %d times in condition, want 3 (owner + 2 EXISTS)", count)
	}
	// Must check both entity types.
	if !strings.Contains(got, "'dashboard'") {
		t.Error("condition missing dashboard entity_type check")
	}
	if !strings.Contains(got, "'panel'") {
		t.Error("condition missing panel entity_type check")
	}
}

// TestDeviceVisibilityCondParamNumbering verifies that when other params have
// already been added to the builder, the condition uses the next available
// placeholder ($N) rather than always starting at $1.
func TestDeviceVisibilityCondParamNumbering(t *testing.T) {
	t.Parallel()
	b := &shqb{}
	_ = b.p("existing") // $1
	got := deviceVisibilityCond(b, false, 7)

	if !strings.Contains(got, "$2") {
		t.Fatalf("condition should reference $2 when $1 is already taken; got:\n%s", got)
	}
	if strings.Contains(got, "$1") {
		t.Fatalf("condition should not reference $1 (already taken); got:\n%s", got)
	}
	if len(b.args) != 2 {
		t.Fatalf("expected 2 total args, got %d", len(b.args))
	}
}
