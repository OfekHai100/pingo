package reports

import (
	"bytes"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"pinger/backend/internal/db"
)

// ---------------------------------------------------------------------------
// Test helpers
// ---------------------------------------------------------------------------

// testAnalysis builds a representative ReportAnalysis for renderer tests.
func testAnalysis(opts ...func(*ReportAnalysis)) *ReportAnalysis {
	now := time.Date(2026, 6, 9, 0, 0, 0, 0, time.UTC)
	periodStart := time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC)
	periodEnd := time.Date(2026, 6, 9, 0, 0, 0, 0, time.UTC)

	avail1 := 0.9876
	cov1 := 0.9200
	p50 := 22
	p95 := 47
	maxL := 102
	avgLat := 24.5
	avgLoss := 0.8
	maxLoss := 3.2
	avgJitter := 1.4
	maxJitter := 5.1
	breachCnt := 3
	breachSec := 18.0
	mttr := 305.0
	bAvail := 98.5
	cAvail := 98.76
	bDelta := 0.26
	prevAvail := 0.9812
	aDelta := 0.64

	ra := &ReportAnalysis{
		ReportType:         TypeWeeklyNetworkHealth,
		AggregationVersion: ReportsAggregationVersion,
		PeriodStart:        periodStart,
		PeriodEnd:          periodEnd,
		Timezone:           "Asia/Jerusalem",
		IsPartial:          false,
		GeneratedAt:        now,
		TotalTargets:       2,
		CriticalTargets:    1,
		MutedTargets:       0,
		PeriodClass:        BucketClassComplete,
		SnapshotDays:       []time.Time{periodStart, periodStart.Add(24 * time.Hour)},
		NetworkAggregate: &NetworkAggregate{
			AvgAvailability:   0.9838,
			MinAvailability:   0.9800,
			MaxAvailability:   0.9876,
			TotalTargets:      2,
			TargetsUp:         2,
			TargetsDown:       0,
			TargetsFlickering: 0,
			CriticalDown:      0,
			TotalIncidents:    3,
			TotalDownSeconds:  19120,
			AvgInstability:    0.12,
		},
		CoverageSummary: CoverageSummary{
			AggregationVersion:  ReportsAggregationVersion,
			TargetsWithData:     2,
			TargetsInsufficient: 0,
			AvgCoverageRatio:    0.92,
			MinCoverageRatio:    0.90,
		},
		Targets: []TargetAnalysis{
			{
				TargetID:            101,
				Address:             "10.0.0.101",
				AggregationVersion:  ReportsAggregationVersion,
				IsCritical:          true,
				IsMuted:             false,
				CoverageRatio:       cov1,
				Availability:        avail1,
				UpSeconds:           580000,
				DownSeconds:         7560,
				FlickerSeconds:      0,
				UnknownSeconds:      0,
				ObservedSeconds:     587560,
				NoDataSeconds:       17240,
				GoodSeconds:         500000,
				DegradedSeconds:     80000,
				BadSeconds:          7560,
				SampleCount:         19585,
				AvgLatencyMs:        &avgLat,
				P50LatencyMs:        &p50,
				P95LatencyMs:        &p95,
				MaxLatencyMs:        &maxL,
				AvgLossPct:          &avgLoss,
				MaxLossPct:          &maxLoss,
				AvgJitterMs:         &avgJitter,
				MaxJitterMs:         &maxJitter,
				BreachCount:         &breachCnt,
				BreachSeconds:       &breachSec,
				IncidentCount:       2,
				ClosedIncidentCount: 2,
				LongestIncidentSecs: 4320,
				TotalIncidentSecs:   7560,
				MTTR:                &mttr,
				HasOpenIncident:     false,
				InstabilityTotal:    0.12,
				MorningStatuses:     []string{"UP", "DOWN"},
				PrevPeriodFrom:      &periodStart,
				PrevPeriodTo:        &periodEnd,
				PrevAvailability:    &prevAvail,
				AvailDeltaPct:       &aDelta,
				BaselineStatus:      "NORMAL",
				BaselineAvailPct:    &bAvail,
				CurrentAvailPct:     &cAvail,
				BaselineDeltaPct:    &bDelta,
				Days: []DayResult{
					{
						Day:           periodStart,
						Class:         BucketClassComplete,
						CoverageRatio: 0.98,
						Availability:  0.99,
						UpSeconds:     86000,
						DownSeconds:   400,
					},
					{
						Day:           periodStart.Add(24 * time.Hour),
						Class:         BucketClassComplete,
						CoverageRatio: 0.96,
						Availability:  0.97,
						UpSeconds:     83000,
						DownSeconds:   2600,
					},
				},
				Incidents: []IncidentRecord{
					{
						StartedAt:       periodStart.Add(2 * time.Hour),
						EndedAt:         ptrTime(periodStart.Add(3 * time.Hour)),
						Status:          "DOWN",
						DurationSeconds: 3600,
						SampleCount:     120,
						IsOpen:          false,
					},
				},
			},
			{
				TargetID:           102,
				Address:            "10.0.0.102",
				AggregationVersion: ReportsAggregationVersion,
				IsCritical:         false,
				IsMuted:            false,
				CoverageRatio:      0.90,
				Availability:       0.9800,
				UpSeconds:          570000,
				DownSeconds:        11560,
				SampleCount:        19000,
				IncidentCount:      1,
				InstabilityTotal:   0.12,
				MorningStatuses:    []string{"UP", ""},
				BaselineStatus:     "INSUFFICIENT_BASELINE",
				Days: []DayResult{
					{
						Day:          periodStart,
						Class:        BucketClassComplete,
						Availability: 0.98,
						UpSeconds:    84000,
					},
				},
			},
		},
	}

	for _, opt := range opts {
		opt(ra)
	}
	return ra
}

func ptrTime(t time.Time) *time.Time { return &t }

func testDevices() []db.ScopeDevice {
	return []db.ScopeDevice{
		{
			DeviceID:      1,
			DeviceName:    "router-main",
			TargetID:      101,
			PanelID:       10,
			PanelName:     "Core Infra",
			DashboardID:   1,
			DashboardName: "DC-North",
			IsCritical:    true,
			IsMuted:       false,
		},
		{
			DeviceID:      2,
			DeviceName:    "switch-edge",
			TargetID:      102,
			PanelID:       10,
			PanelName:     "Core Infra",
			DashboardID:   1,
			DashboardName: "DC-North",
			IsCritical:    false,
			IsMuted:       false,
		},
	}
}

// openXLSX renders and reopens the workbook for inspection.
func openXLSX(t *testing.T, ra *ReportAnalysis, jobID string, devices []db.ScopeDevice) *excelize.File {
	t.Helper()
	data, err := RenderXLSX(ra, jobID, devices, XLSXOptions{})
	if err != nil {
		t.Fatalf("RenderXLSX: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// ---------------------------------------------------------------------------
// Sheet structure tests
// ---------------------------------------------------------------------------

func TestXLSX_AllSheetsPresent(t *testing.T) {
	ra := testAnalysis()
	f := openXLSX(t, ra, "job-123", testDevices())

	wantSheets := []string{
		sheetExecSummary,
		sheetMorningSnapshot,
		sheetEveningSnapshot,
		sheetDeviceHealth,
		sheetIncidents,
		sheetDashPanel,
		sheetGlossary,
		sheetChangelog, // now unconditional — present even with zero entries
	}
	sheetList := f.GetSheetList()
	sheetSet := make(map[string]bool, len(sheetList))
	for _, s := range sheetList {
		sheetSet[s] = true
	}
	for _, want := range wantSheets {
		if !sheetSet[want] {
			t.Errorf("expected sheet %q not found; got sheets: %v", want, sheetList)
		}
	}
}

// ---------------------------------------------------------------------------
// Executive Summary metadata
// ---------------------------------------------------------------------------

// The report must show network/device data only — no app-internal identifiers
// (job IDs, aggregation/generator versions) and no implementation jargon.
func TestXLSX_ExecSummary_NoAppInternals(t *testing.T) {
	ra := testAnalysis()
	jobID := "test-job-abc"
	f := openXLSX(t, ra, jobID, testDevices())

	rows, err := f.GetRows(sheetExecSummary)
	if err != nil {
		t.Fatalf("GetRows Executive Summary: %v", err)
	}
	var content string
	for _, row := range rows {
		content += strings.Join(row, " ") + " "
	}

	wantType := heReportType(TypeWeeklyNetworkHealth)
	if !strings.Contains(content, wantType) {
		t.Errorf("report type %q not found in Executive Summary", wantType)
	}
	// App-internal content must be absent.
	for _, banned := range []string{jobID, "גרסת אגרגציה", "גרסת מחולל", "מזהה דוח"} {
		if strings.Contains(content, banned) {
			t.Errorf("Executive Summary must not contain app-internal text %q", banned)
		}
	}
}

func TestXLSX_MorningSnapshot(t *testing.T) {
	ra := testAnalysis()
	f := openXLSX(t, ra, "job-snap", testDevices())

	// Devices sort by dashboard, panel, device name: router-main (101) then
	// switch-edge (102). Fixed cols A-D, col E is the "changed" verdict, day
	// columns start at F (2 days).
	// 101 morning statuses = {UP, DOWN}; 102 = {UP, ""}.
	checks := map[string]string{
		"F3": heStatus("UP"),   // router-main, day 1 → פעיל
		"G3": heStatus("DOWN"), // router-main, day 2 → לא פעיל
		"F4": heStatus("UP"),   // switch-edge, day 1 → פעיל
		"G4": heNoData,         // switch-edge, day 2 → אין נתונים
	}
	for cell, want := range checks {
		got, _ := f.GetCellValue(sheetMorningSnapshot, cell)
		if got != want {
			t.Errorf("snapshot cell %s = %q, want %q", cell, got, want)
		}
	}

	// Header row (row 2) day columns carry a date label.
	hdr, _ := f.GetCellValue(sheetMorningSnapshot, "F2")
	if !strings.Contains(hdr, "/") {
		t.Errorf("snapshot day header F2 = %q, expected a date like 'שלישי 02/06'", hdr)
	}
	// Column E is the "changed" verdict — non-daily report type (testAnalysis
	// defaults to TypeWeeklyNetworkHealth) gets the multi-day wording.
	changedHdr, _ := f.GetCellValue(sheetMorningSnapshot, "E2")
	if changedHdr != "סטטוס שונה באחד הימים או יותר?" {
		t.Errorf("snapshot changed-column header E2 = %q", changedHdr)
	}
	// Device + dashboard names appear.
	var content string
	rows, _ := f.GetRows(sheetMorningSnapshot)
	for _, row := range rows {
		content += strings.Join(row, " ") + " "
	}
	for _, want := range []string{"DC-North", "router-main", "switch-edge"} {
		if !strings.Contains(content, want) {
			t.Errorf("snapshot missing %q", want)
		}
	}
}

func TestXLSX_ExecSummary_PartialFlag(t *testing.T) {
	ra := testAnalysis(func(ra *ReportAnalysis) {
		ra.IsPartial = true
	})
	f := openXLSX(t, ra, "job-partial", testDevices())

	rows, _ := f.GetRows(sheetExecSummary)
	found := false
	for _, row := range rows {
		for _, cell := range row {
			if cell == heBool(true) {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("Partial=true should show %q in Executive Summary", heBool(true))
	}
}

// ---------------------------------------------------------------------------
// Device Health sheet
// ---------------------------------------------------------------------------

func TestXLSX_DeviceHealth_RowCount(t *testing.T) {
	ra := testAnalysis()
	f := openXLSX(t, ra, "job-dh", testDevices())

	rows, err := f.GetRows(sheetDeviceHealth)
	if err != nil {
		t.Fatalf("GetRows Device Health: %v", err)
	}
	// 1 header + 2 targets = 3 rows
	if len(rows) != 3 {
		t.Errorf("expected 3 rows (1 header + 2 targets), got %d", len(rows))
	}
}

func TestXLSX_DeviceHealth_HeadersMatchStable(t *testing.T) {
	ra := testAnalysis()
	f := openXLSX(t, ra, "job-hdr", testDevices())

	rows, _ := f.GetRows(sheetDeviceHealth)
	if len(rows) == 0 {
		t.Fatal("Device Health has no rows")
	}
	header := rows[0]
	if len(header) < len(deviceHealthHeadersHe) {
		t.Fatalf("header too short: got %d columns, want %d", len(header), len(deviceHealthHeadersHe))
	}
	for i, want := range deviceHealthHeadersHe {
		if i >= len(header) {
			t.Errorf("col %d: missing header %q", i, want)
			continue
		}
		if header[i] != want {
			t.Errorf("col %d: got header %q, want %q", i, header[i], want)
		}
	}
}

func TestXLSX_DeviceHealth_AvailabilityIsNumericCell(t *testing.T) {
	ra := testAnalysis()
	f := openXLSX(t, ra, "job-type", testDevices())

	// Availability column is col C (index 3, 1-indexed).
	// First data row is row 2.
	cellAddr := "C2" // availability for target 101

	// Excel numeric cells have no explicit "t" attribute (numeric is the default),
	// so GetCellType returns CellTypeUnset. Verify the cell is numeric by checking
	// that the raw value parses as float64.
	raw, err := f.GetCellValue(sheetDeviceHealth, cellAddr, excelize.Options{RawCellValue: true})
	if err != nil {
		t.Fatalf("GetCellValue D2: %v", err)
	}
	v, parseErr := strconv.ParseFloat(raw, 64)
	if parseErr != nil {
		t.Fatalf("availability_pct cell %q is not a number: %v", raw, parseErr)
	}
	want := ra.Targets[0].Availability
	if math.Abs(v-want) > 1e-6 {
		t.Errorf("availability cell = %v, want %v (raw fraction)", v, want)
	}
}

func TestXLSX_DeviceHealth_NoDataAvailability(t *testing.T) {
	ra := testAnalysis(func(ra *ReportAnalysis) {
		ra.Targets[0].Availability = -1 // NO_DATA
	})
	f := openXLSX(t, ra, "job-nodata", testDevices())

	val, _ := f.GetCellValue(sheetDeviceHealth, "C2")
	if val != heNoData {
		t.Errorf("availability=-1 should render as %q in cell, got %q", heNoData, val)
	}

	ct, _ := f.GetCellType(sheetDeviceHealth, "C2")
	if ct != excelize.CellTypeSharedString && ct != excelize.CellTypeInlineString {
		t.Errorf("NO_DATA cell should be string type, got %v", ct)
	}
}

func TestXLSX_DeviceHealth_AddressCell(t *testing.T) {
	ra := testAnalysis()
	f := openXLSX(t, ra, "job-tid", testDevices())

	// Column A now shows the human-readable address, not the numeric target ID.
	val, _ := f.GetCellValue(sheetDeviceHealth, "A2")
	if val != "10.0.0.101" {
		t.Errorf("first address cell = %q, want 10.0.0.101", val)
	}
}

func TestXLSX_DeviceHealth_ConditionalFormatPresent(t *testing.T) {
	ra := testAnalysis()
	f := openXLSX(t, ra, "job-cf", testDevices())

	cfMap, err := f.GetConditionalFormats(sheetDeviceHealth)
	if err != nil {
		t.Fatalf("GetConditionalFormats: %v", err)
	}
	if len(cfMap) == 0 {
		t.Error("expected conditional formats on Device Health sheet, got none")
	}
}

// TestXLSX_DeviceHealth_ConditionalFormat_ValidDxf guards against a bug where
// SetConditionalFormat's Format field was given a regular NewStyle ID
// (cellXfs) instead of a NewConditionalStyle ID (dxfs) — a different ID
// space. Excel silently "repairs" the resulting invalid/mismatched dxf
// reference on open, showing "Repaired Records: Conditional formatting from
// /xl/worksheets/sheetN.xml part" and dropping the rule. Every Format ID the
// rules reference must resolve to a real dxf entry with the color we expect.
func TestXLSX_DeviceHealth_ConditionalFormat_ValidDxf(t *testing.T) {
	ra := testAnalysis()
	f := openXLSX(t, ra, "job-cf-valid", testDevices())

	cfMap, err := f.GetConditionalFormats(sheetDeviceHealth)
	if err != nil {
		t.Fatalf("GetConditionalFormats: %v", err)
	}
	rules := cfMap["C2:C3"]
	if len(rules) != 3 {
		t.Fatalf("expected 3 conditional format rules on C2:C3, got %d: %+v", len(rules), rules)
	}

	wantFills := map[string]bool{"FFEB9C": true, "C6EFCE": true, "FFC7CE": true} // amber, green, red
	seenFills := map[string]bool{}
	for _, rule := range rules {
		if rule.Format == nil {
			t.Fatalf("rule %+v has nil Format", rule)
		}
		style, err := f.GetConditionalStyle(*rule.Format)
		if err != nil {
			t.Fatalf("Format id %d does not resolve to a valid dxf entry (this is exactly the bug that causes Excel's 'Repaired Records' warning): %v", *rule.Format, err)
		}
		if len(style.Fill.Color) == 0 {
			t.Fatalf("Format id %d resolved but has no fill color: %+v", *rule.Format, style)
		}
		got := style.Fill.Color[0]
		if !wantFills[got] {
			t.Errorf("rule %+v resolved to unexpected fill color %q", rule, got)
		}
		seenFills[got] = true
	}
	if len(seenFills) != 3 {
		t.Errorf("expected 3 distinct badge colors across the rules, got %v", seenFills)
	}
}

func TestXLSX_DeviceHealth_TableExists(t *testing.T) {
	ra := testAnalysis()
	f := openXLSX(t, ra, "job-tbl", testDevices())

	tables, err := f.GetTables(sheetDeviceHealth)
	if err != nil {
		t.Fatalf("GetTables: %v", err)
	}
	if len(tables) == 0 {
		t.Error("expected at least one table on Device Health sheet")
	}
}

// TestXLSX_DeviceHealth_BaselineColumn covers the 30-day-baseline trend
// column: it must read "-" when the report didn't request the option at all
// (even though BaselineStatus is always populated with a default), and the
// Hebrew status label (plus delta, when computed) when the option was on.
func TestXLSX_DeviceHealth_BaselineColumn(t *testing.T) {
	ra := testAnalysis() // target 101: NORMAL + delta 0.26; target 102: INSUFFICIENT_BASELINE, no delta.

	t.Run("option off shows a plain dash regardless of computed status", func(t *testing.T) {
		data, err := RenderXLSX(ra, "job-base-off", testDevices(), XLSXOptions{IncludeBaseline: false})
		if err != nil {
			t.Fatalf("RenderXLSX: %v", err)
		}
		f, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("OpenReader: %v", err)
		}
		defer f.Close()
		lastCol, _ := excelize.ColumnNumberToName(len(deviceHealthHeadersHe))
		for _, row := range []string{"2", "3"} {
			got, _ := f.GetCellValue(sheetDeviceHealth, lastCol+row)
			if got != "-" {
				t.Errorf("row %s baseline column = %q, want \"-\" (option was off)", row, got)
			}
		}
	})

	t.Run("option on shows status label and delta", func(t *testing.T) {
		data, err := RenderXLSX(ra, "job-base-on", testDevices(), XLSXOptions{IncludeBaseline: true})
		if err != nil {
			t.Fatalf("RenderXLSX: %v", err)
		}
		f, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("OpenReader: %v", err)
		}
		defer f.Close()
		lastCol, _ := excelize.ColumnNumberToName(len(deviceHealthHeadersHe))
		if got, want := mustCell(t, f, sheetDeviceHealth, lastCol+"2"), "תקין (+0.3%)"; got != want {
			t.Errorf("target 101 baseline column = %q, want %q", got, want)
		}
		if got, want := mustCell(t, f, sheetDeviceHealth, lastCol+"3"), "בסיס לא מספק"; got != want {
			t.Errorf("target 102 baseline column = %q, want %q", got, want)
		}
	})
}

func mustCell(t *testing.T, f *excelize.File, sheet, cell string) string {
	t.Helper()
	v, err := f.GetCellValue(sheet, cell)
	if err != nil {
		t.Fatalf("GetCellValue %s!%s: %v", sheet, cell, err)
	}
	return v
}

// ---------------------------------------------------------------------------
// Conditional cell-styling helpers (color badges on Device Health)
// ---------------------------------------------------------------------------

func TestXLSX_ConditionalCellStyleHelpers(t *testing.T) {
	st, err := newXLSXStyles(excelize.NewFile())
	if err != nil {
		t.Fatalf("newXLSXStyles: %v", err)
	}

	t.Run("criticalCellStyle", func(t *testing.T) {
		if got := criticalCellStyle(true, st); got != st.warnFill {
			t.Errorf("critical=true style = %d, want warnFill (%d)", got, st.warnFill)
		}
		if got := criticalCellStyle(false, st); got != 0 {
			t.Errorf("critical=false style = %d, want default (0)", got)
		}
	})

	t.Run("meetsTargetCellStyle", func(t *testing.T) {
		yes, no := true, false
		if got := meetsTargetCellStyle(&yes, st); got != st.greenFill {
			t.Errorf("meets=true style = %d, want greenFill (%d)", got, st.greenFill)
		}
		if got := meetsTargetCellStyle(&no, st); got != st.redFill {
			t.Errorf("meets=false style = %d, want redFill (%d)", got, st.redFill)
		}
		if got := meetsTargetCellStyle(nil, st); got != 0 {
			t.Errorf("meets=nil style = %d, want default (0)", got)
		}
	})

	t.Run("deltaCellStyle", func(t *testing.T) {
		pos, neg, zero := 3.5, -1.2, 0.0
		if got := deltaCellStyle(&pos, st); got != st.greenFill {
			t.Errorf("positive delta style = %d, want greenFill (%d)", got, st.greenFill)
		}
		if got := deltaCellStyle(&neg, st); got != st.redFill {
			t.Errorf("negative delta style = %d, want redFill (%d)", got, st.redFill)
		}
		if got := deltaCellStyle(&zero, st); got != st.center {
			t.Errorf("zero delta style = %d, want center (%d)", got, st.center)
		}
		if got := deltaCellStyle(nil, st); got != 0 {
			t.Errorf("nil delta style = %d, want default (0)", got)
		}
	})

	t.Run("baselineCellStyle", func(t *testing.T) {
		improved := TargetAnalysis{BaselineStatus: "IMPROVED"}
		degraded := TargetAnalysis{BaselineStatus: "DEGRADED"}
		normal := TargetAnalysis{BaselineStatus: "NORMAL"}
		insufficient := TargetAnalysis{BaselineStatus: "INSUFFICIENT_BASELINE"}

		if got := baselineCellStyle(improved, true, st); got != st.greenFill {
			t.Errorf("IMPROVED style = %d, want greenFill (%d)", got, st.greenFill)
		}
		if got := baselineCellStyle(degraded, true, st); got != st.redFill {
			t.Errorf("DEGRADED style = %d, want redFill (%d)", got, st.redFill)
		}
		if got := baselineCellStyle(normal, true, st); got != st.center {
			t.Errorf("NORMAL style = %d, want center (%d)", got, st.center)
		}
		if got := baselineCellStyle(insufficient, true, st); got != st.greyFill {
			t.Errorf("INSUFFICIENT_BASELINE style = %d, want greyFill (%d)", got, st.greyFill)
		}
		// Option off must win regardless of BaselineStatus — the "-" placeholder
		// must render plain, not colored as if it were a genuine verdict.
		if got := baselineCellStyle(improved, false, st); got != 0 {
			t.Errorf("includeBaseline=false style = %d, want default (0)", got)
		}
	})
}

// ---------------------------------------------------------------------------
// Incidents sheet
// ---------------------------------------------------------------------------

func TestXLSX_Incidents_RowCount(t *testing.T) {
	ra := testAnalysis()
	f := openXLSX(t, ra, "job-inc", testDevices())

	// Target 101 has 1 incident, target 102 has 0 → 1 data row + 1 header.
	rows, _ := f.GetRows(sheetIncidents)
	if len(rows) != 2 {
		t.Errorf("expected 2 rows (1 header + 1 incident), got %d", len(rows))
	}
}

func TestXLSX_Incidents_DateCellIsNumeric(t *testing.T) {
	ra := testAnalysis()
	f := openXLSX(t, ra, "job-incd", testDevices())

	// Excel date cells are stored as numbers with a date format style.
	// Verify that the raw cell value is a float (Excel date serial number).
	raw, err := f.GetCellValue(sheetIncidents, "B2", excelize.Options{RawCellValue: true})
	if err != nil {
		t.Fatalf("GetCellValue incidents B2: %v", err)
	}
	if _, parseErr := strconv.ParseFloat(raw, 64); parseErr != nil {
		t.Errorf("started_at cell %q should be a numeric date serial, not parseable: %v", raw, parseErr)
	}
}

// ---------------------------------------------------------------------------
// Dashboard Panel Summary sheet
// ---------------------------------------------------------------------------

func TestXLSX_DashPanel_RowsFromDevices(t *testing.T) {
	ra := testAnalysis()
	devices := testDevices()
	f := openXLSX(t, ra, "job-dp", devices)

	rows, _ := f.GetRows(sheetDashPanel)
	// 1 header + 2 devices
	if len(rows) != 3 {
		t.Errorf("expected 3 rows, got %d", len(rows))
	}
}

func TestXLSX_DashPanel_DashboardName(t *testing.T) {
	ra := testAnalysis()
	devices := testDevices()
	f := openXLSX(t, ra, "job-dpn", devices)

	val, _ := f.GetCellValue(sheetDashPanel, "A2")
	if val != "DC-North" {
		t.Errorf("dashboard name = %q, want DC-North", val)
	}
}

// cellFillColor returns the given cell's resolved background fill color (a
// hex string like "C6EFCE"), or "" if it has no fill. Compares style
// *content* rather than raw style IDs, which aren't stable across a
// save/reopen round trip (excelize may dedupe/reorder cellXfs on write).
func cellFillColor(t *testing.T, f *excelize.File, sheet, cell string) string {
	t.Helper()
	styleID, err := f.GetCellStyle(sheet, cell)
	if err != nil {
		t.Fatalf("GetCellStyle %s!%s: %v", sheet, cell, err)
	}
	style, err := f.GetStyle(styleID)
	if err != nil {
		t.Fatalf("GetStyle(%d) for %s!%s: %v", styleID, sheet, cell, err)
	}
	if len(style.Fill.Color) == 0 {
		return ""
	}
	return style.Fill.Color[0]
}

// TestXLSX_DashPanel_AvailabilityColored guards the tutorial's claim that
// every availability-percentage display is automatically colored
// green/amber/red — this sheet's own "זמינות %" column used to be plain
// pctFmt with no color at all.
func TestXLSX_DashPanel_AvailabilityColored(t *testing.T) {
	ra := testAnalysis(func(ra *ReportAnalysis) {
		ra.Targets[0].Availability = 0.995 // router-main (101) → green (≥99%)
		ra.Targets[1].Availability = 0.90  // switch-edge (102) → red (<95%)
	})
	devices := testDevices()
	f := openXLSX(t, ra, "job-dpn-color", devices)

	if got, want := cellFillColor(t, f, sheetDashPanel, "G2"), "C6EFCE"; got != want {
		t.Errorf("G2 (router-main, 99.5%%) fill = %q, want green (%q)", got, want)
	}
	if got, want := cellFillColor(t, f, sheetDashPanel, "G3"), "FFC7CE"; got != want {
		t.Errorf("G3 (switch-edge, 90%%) fill = %q, want red (%q)", got, want)
	}
}

// TestXLSX_ExecSummary_AvgAvailabilityColored guards the same tutorial claim
// for the exec summary's single "זמינות ממוצעת %" value — it used to render
// with plain pctFmt (no color) even though the tip promises automatic
// coloring wherever an availability percentage is shown.
func TestXLSX_ExecSummary_AvgAvailabilityColored(t *testing.T) {
	ra := testAnalysis() // NetworkAggregate.AvgAvailability = 0.9838 → amber (≥95%, <99%).
	f := openXLSX(t, ra, "job-avg-color", testDevices())

	hits, err := f.SearchSheet(sheetExecSummary, "זמינות ממוצעת %")
	if err != nil || len(hits) == 0 {
		t.Fatalf("could not find 'זמינות ממוצעת %%' label cell: err=%v hits=%v", err, hits)
	}
	col, row, err := excelize.CellNameToCoordinates(hits[0])
	if err != nil {
		t.Fatalf("CellNameToCoordinates(%q): %v", hits[0], err)
	}
	valueCell := cn(col+1, row)
	if got, want := cellFillColor(t, f, sheetExecSummary, valueCell), "FFEB9C"; got != want {
		t.Errorf("%s (avg availability 98.38%%) fill = %q, want amber (%q)", valueCell, got, want)
	}
}

// ---------------------------------------------------------------------------
// Glossary sheet (plain language; no app internals)
// ---------------------------------------------------------------------------

func TestXLSX_Glossary_PlainAndNoAppInternals(t *testing.T) {
	ra := testAnalysis()
	f := openXLSX(t, ra, "job-gloss", testDevices())

	rows, _ := f.GetRows(sheetGlossary)
	var content string
	for _, r := range rows {
		content += strings.Join(r, " ") + " "
	}

	for _, term := range []string{"זמינות", "תקרית", "השהיה", "תמונת בוקר 08:00", "תמונת ערב 20:00"} {
		if !strings.Contains(content, term) {
			t.Errorf("glossary missing term %q", term)
		}
	}
	// No app/implementation references.
	for _, banned := range []string{"Grafana", "pingo_report_", "ping_history", "SLA", "aggregation"} {
		if strings.Contains(content, banned) {
			t.Errorf("glossary must not contain app-internal term %q", banned)
		}
	}
}

// ---------------------------------------------------------------------------
// Partial report handling
// ---------------------------------------------------------------------------

func TestXLSX_PartialReport_DoesNotPanic(t *testing.T) {
	ra := testAnalysis(func(ra *ReportAnalysis) {
		ra.IsPartial = true
		ra.PeriodClass = BucketClassInProgress
		ra.Targets[0].Days[0].Class = BucketClassInProgress
		ra.Targets[0].Days[0].Availability = 0.95
	})
	f := openXLSX(t, ra, "job-part", testDevices())

	// Should not panic; verify exec summary shows the partial flag (כן).
	rows, _ := f.GetRows(sheetExecSummary)
	content := ""
	for _, row := range rows {
		content += strings.Join(row, " ")
	}
	if !strings.Contains(content, heBool(true)) {
		t.Errorf("partial report should show partial flag %q in Executive Summary", heBool(true))
	}
}

// ---------------------------------------------------------------------------
// Empty scope (zero targets)
// ---------------------------------------------------------------------------

func TestXLSX_EmptyScope_DoesNotPanic(t *testing.T) {
	ra := &ReportAnalysis{
		ReportType:         TypeWeeklyNetworkHealth,
		AggregationVersion: ReportsAggregationVersion,
		PeriodStart:        time.Now().Add(-7 * 24 * time.Hour),
		PeriodEnd:          time.Now(),
		Timezone:           "UTC",
		PeriodClass:        BucketClassComplete,
		CoverageSummary:    CoverageSummary{AggregationVersion: ReportsAggregationVersion},
	}
	data, err := RenderXLSX(ra, "job-empty", nil, XLSXOptions{})
	if err != nil {
		t.Fatalf("RenderXLSX with empty scope: %v", err)
	}
	if len(data) == 0 {
		t.Error("expected non-empty XLSX bytes for empty scope")
	}
}
