package api

import (
	"strings"
	"testing"
)

// TestParseStatusHistoryLimit covers mem-reduction-plan.md Step 9 Phase 1:
// missing → default (no warning); malformed/zero/negative → default with a
// warning naming the value; any positive value honored unchanged, with a
// warning only once it exceeds the soft cap.
func TestParseStatusHistoryLimit(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		raw         string
		wantLimit   int
		wantWarn    bool
		wantWarnSub string
	}{
		{"missing", "", statusHistoryDefaultLimit, false, ""},
		{"malformed", "abc", statusHistoryDefaultLimit, true, `"abc"`},
		{"zero", "0", statusHistoryDefaultLimit, true, `"0"`},
		{"negative", "-5", statusHistoryDefaultLimit, true, `"-5"`},
		{"overflow", "99999999999999999999", statusHistoryDefaultLimit, true, `"99999999999999999999"`},
		{"valid under cap", "100", 100, false, ""},
		{"valid at cap", "1000", 1000, false, ""},
		{"valid over cap honored unchanged", "5000", 5000, true, "5000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			limit, warning := parseStatusHistoryLimit(tc.raw)
			if limit != tc.wantLimit {
				t.Errorf("limit = %d, want %d", limit, tc.wantLimit)
			}
			gotWarn := warning != ""
			if gotWarn != tc.wantWarn {
				t.Errorf("warning = %q (present=%v), want present=%v", warning, gotWarn, tc.wantWarn)
			}
			if tc.wantWarnSub != "" && !strings.Contains(warning, tc.wantWarnSub) {
				t.Errorf("warning = %q, want it to contain %q", warning, tc.wantWarnSub)
			}
		})
	}
}
