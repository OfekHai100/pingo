package domain

import (
	"testing"
)

func TestIsValidTransition_AllowedPaths(t *testing.T) {
	cases := []struct {
		from ReportStatus
		to   ReportStatus
	}{
		{ReportStatusQueued, ReportStatusRunning},
		{ReportStatusQueued, ReportStatusCancelled},
		{ReportStatusRunning, ReportStatusComplete},
		{ReportStatusRunning, ReportStatusPartial},
		{ReportStatusRunning, ReportStatusFailed},
		{ReportStatusRunning, ReportStatusCancelled},
	}
	for _, tc := range cases {
		if !IsValidTransition(tc.from, tc.to) {
			t.Errorf("IsValidTransition(%s, %s) = false; want true", tc.from, tc.to)
		}
	}
}

func TestIsValidTransition_ForbiddenPaths(t *testing.T) {
	cases := []struct {
		from ReportStatus
		to   ReportStatus
	}{
		// Skipping running entirely
		{ReportStatusQueued, ReportStatusComplete},
		{ReportStatusQueued, ReportStatusPartial},
		{ReportStatusQueued, ReportStatusFailed},
		// Reverse transitions
		{ReportStatusRunning, ReportStatusQueued},
		{ReportStatusComplete, ReportStatusQueued},
		{ReportStatusComplete, ReportStatusRunning},
		// Terminal → anything
		{ReportStatusComplete, ReportStatusFailed},
		{ReportStatusFailed, ReportStatusQueued},
		{ReportStatusFailed, ReportStatusRunning},
		{ReportStatusCancelled, ReportStatusQueued},
		{ReportStatusPartial, ReportStatusComplete},
	}
	for _, tc := range cases {
		if IsValidTransition(tc.from, tc.to) {
			t.Errorf("IsValidTransition(%s, %s) = true; want false", tc.from, tc.to)
		}
	}
}

func TestIsIdempotentStatus(t *testing.T) {
	if !IsIdempotentStatus(ReportStatusQueued) {
		t.Error("queued must be idempotent")
	}
	for _, s := range []ReportStatus{
		ReportStatusRunning,
		ReportStatusComplete,
		ReportStatusPartial,
		ReportStatusFailed,
		ReportStatusCancelled,
	} {
		if IsIdempotentStatus(s) {
			t.Errorf("IsIdempotentStatus(%s) = true; want false", s)
		}
	}
}

func TestIdempotentProgressStages_ContainsExpectedStages(t *testing.T) {
	required := []string{"", "initializing", "fetching_data", "analyzing"}
	for _, stage := range required {
		if !IdempotentProgressStages[stage] {
			t.Errorf("IdempotentProgressStages[%q] = false; want true", stage)
		}
	}
}

func TestIdempotentProgressStages_ExcludesWritingArtifact(t *testing.T) {
	nonIdempotent := []string{"writing_artifact", "finalizing", "unknown_stage"}
	for _, stage := range nonIdempotent {
		if IdempotentProgressStages[stage] {
			t.Errorf("IdempotentProgressStages[%q] = true; want false (non-idempotent)", stage)
		}
	}
}
