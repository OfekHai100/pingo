package api

import (
	"testing"

	"pinger/backend/internal/domain"
	"pinger/backend/internal/reports"
)

// Regression coverage for the type/recur-period validation bug: schedule
// creation used to only accept the five legacy content-type strings the UI
// never produces (weekly_network_health, availability_sla, shift_handover,
// incident_summary, device_evidence), so any schedule built with the same
// granularity vocabulary as one-off report jobs (daily/weekly/monthly/custom)
// was silently rejected with "unknown report type". validateScheduleRequest
// now shares reports.ValidReportTypes with one-off job validation so the two
// can't drift apart again.

func validScheduleRequest() domain.CreateScheduleRequest {
	return domain.CreateScheduleRequest{
		Title:       "בדיקה",
		Type:        reports.TypeWeekly,
		RecurPeriod: domain.RecurPeriodWeeklySunday,
	}
}

func TestValidateScheduleRequest_AcceptsModernGranularityTypes(t *testing.T) {
	for _, typ := range []string{reports.TypeDaily, reports.TypeWeekly, reports.TypeMonthly, reports.TypeCustom} {
		req := validScheduleRequest()
		req.Type = typ
		if err := validateScheduleRequest(req); err != nil {
			t.Errorf("type %q: unexpected error: %v", typ, err)
		}
	}
}

func TestValidateScheduleRequest_AcceptsLegacyTypes(t *testing.T) {
	for _, typ := range []string{
		reports.TypeWeeklyNetworkHealth, reports.TypeAvailabilitySLA,
		reports.TypeShiftHandover, reports.TypeIncidentSummary, reports.TypeDeviceEvidence,
	} {
		req := validScheduleRequest()
		req.Type = typ
		if err := validateScheduleRequest(req); err != nil {
			t.Errorf("legacy type %q: unexpected error: %v", typ, err)
		}
	}
}

func TestValidateScheduleRequest_RejectsUnknownType(t *testing.T) {
	req := validScheduleRequest()
	req.Type = "not_a_real_type"
	if err := validateScheduleRequest(req); err == nil {
		t.Fatal("expected error for unknown type")
	}
}

func TestValidateScheduleRequest_RequiresTitle(t *testing.T) {
	req := validScheduleRequest()
	req.Title = ""
	if err := validateScheduleRequest(req); err == nil {
		t.Fatal("expected error for missing title")
	}
}

func TestValidateScheduleRequest_RejectsUnknownRecurPeriod(t *testing.T) {
	req := validScheduleRequest()
	req.RecurPeriod = "bogus"
	if err := validateScheduleRequest(req); err == nil {
		t.Fatal("expected error for unknown recur_period")
	}
}

func TestValidateScheduleRequest_RejectsInvalidTimezone(t *testing.T) {
	req := validScheduleRequest()
	req.Timezone = "Not/A_Timezone"
	if err := validateScheduleRequest(req); err == nil {
		t.Fatal("expected error for invalid timezone")
	}
}

// Simulates the handler's auto-fill step: a request with no explicit Type
// (exactly what the frontend now sends) must still pass validation once the
// handler derives Type from RecurPeriod.
func TestValidateScheduleRequest_AutoFilledTypeIsValid(t *testing.T) {
	for _, recur := range []domain.RecurPeriod{
		domain.RecurPeriodShift12h,
		domain.RecurPeriodDaily,
		domain.RecurPeriodWeeklySunday,
		domain.RecurPeriodMonthly,
	} {
		req := domain.CreateScheduleRequest{
			Title:       "בדיקה",
			RecurPeriod: recur,
		}
		req.Type = reports.DefaultTypeForRecur(req.RecurPeriod)
		if err := validateScheduleRequest(req); err != nil {
			t.Errorf("recur=%q auto-filled type=%q: unexpected error: %v", recur, req.Type, err)
		}
	}
}
