package reports

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

const (
	xlsxFilename = "report.xlsx"

	sheetExecSummary     = "תקציר"
	sheetMorningSnapshot = "תמונת בוקר" // Excel tab names may not contain ':'
	sheetEveningSnapshot = "תמונת ערב"
	sheetDeviceHealth    = "תקינות כתובות"
	sheetIncidents       = "תקריות"
	sheetDashPanel       = "מצב לפי לוח ופאנל"
	sheetGlossary        = "הסבר מונחים"
	sheetChangelog       = "שינויי תצורה"
	sheetHostNetwork     = "שער ברירת מחדל ודומיין"

	tableDeviceHealth = "DeviceHealth"
	tableIncidents    = "Incidents"
	tableDashPanel    = "DashboardPanel"

	xlsxAvailabilityThresholdGood = 0.99 // ≥ 99% → green
	xlsxAvailabilityThresholdWarn = 0.95 // ≥ 95% → yellow
	// below 95% → red
)

// heWeekdays maps time.Weekday (Sunday=0) to its Hebrew name.
var heWeekdays = []string{"ראשון", "שני", "שלישי", "רביעי", "חמישי", "שישי", "שבת"}

// xlsxStyles holds pre-created style IDs for the workbook.
type xlsxStyles struct {
	header        int // bold, blue fill, white text, boxed
	bold          int
	label         int // bold, right-aligned
	labelAlt      int // label + light zebra fill (exec summary banding)
	value         int // plain value cell (exec summary banding)
	valueAlt      int // value + light zebra fill (exec summary banding)
	sectionHeader int // bold white-on-blue full-width section bar
	alertRed      int // bold red text, no fill — numeric emphasis (e.g. "כתובות מנותקות" > 0)
	alertAmber    int // bold amber text, no fill — numeric emphasis (e.g. "סך תקריות" > 0)
	numFmt        int // #,##0.00
	pctFmt        int // 0.00%
	pctGreen      int // 0.00% + green badge, for a single already-known availability value
	pctWarn       int // 0.00% + amber badge
	pctRed        int // 0.00% + red badge
	dateFmt       int // yyyy-mm-dd
	dtFmt         int // yyyy-mm-dd hh:mm
	intFmt        int // 0
	wrapText      int
	center        int // centered, thin bordered — neutral badge
	redFill       int // boxed red badge
	greenFill     int // boxed green badge
	warnFill      int // boxed amber badge
	greyFill      int // boxed neutral-grey badge ("no data")
	gridCell      int // thin bordered, unstyled — plain grid cell
	gridCellAlt   int // gridCell + light zebra fill

	// condGreen/condWarn/condRed are dxfIds created via NewConditionalStyle,
	// for use ONLY as a SetConditionalFormat Format value. They are a
	// separate ID space from every style above (which live in cellXfs, built
	// via NewStyle) — passing a NewStyle ID as a dxfId silently references
	// the wrong (or a nonexistent) <dxfs> entry, which is exactly what
	// produces Excel's "Repaired Records: Conditional formatting" warning on
	// open. Never reuse greenFill/warnFill/redFill here.
	condGreen int
	condWarn  int
	condRed   int
}

func newXLSXStyles(f *excelize.File) (xlsxStyles, error) {
	var s xlsxStyles
	var err error

	headerFill := excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"4472C4"}}
	white := &excelize.Font{Bold: true, Size: 11, Color: "FFFFFF"}
	blue := &excelize.Font{Bold: true, Size: 11, Color: "1F3864"}

	s.header, err = f.NewStyle(&excelize.Style{
		Font:      white,
		Fill:      headerFill,
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
		Border: []excelize.Border{
			{Type: "top", Color: "8EA9DB", Style: 1},
			{Type: "left", Color: "8EA9DB", Style: 1},
			{Type: "right", Color: "8EA9DB", Style: 1},
			{Type: "bottom", Color: "1F3864", Style: 2},
		},
	})
	if err != nil {
		return s, err
	}

	s.bold, err = f.NewStyle(&excelize.Style{Font: blue})
	if err != nil {
		return s, err
	}

	s.label, err = f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Alignment: &excelize.Alignment{Horizontal: "right"},
	})
	if err != nil {
		return s, err
	}

	zebraFill := excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"F2F5FB"}}

	s.labelAlt, err = f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Alignment: &excelize.Alignment{Horizontal: "right"},
		Fill:      zebraFill,
	})
	if err != nil {
		return s, err
	}

	s.value, err = f.NewStyle(&excelize.Style{})
	if err != nil {
		return s, err
	}

	s.valueAlt, err = f.NewStyle(&excelize.Style{Fill: zebraFill})
	if err != nil {
		return s, err
	}

	s.sectionHeader, err = f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 12, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"2E75B6"}},
		Alignment: &excelize.Alignment{Horizontal: "right", Vertical: "center"},
	})
	if err != nil {
		return s, err
	}

	s.alertRed, err = f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "C00000"}})
	if err != nil {
		return s, err
	}

	s.alertAmber, err = f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "B8720A"}})
	if err != nil {
		return s, err
	}

	numFmtStr := "#,##0.00"
	s.numFmt, err = f.NewStyle(&excelize.Style{CustomNumFmt: &numFmtStr})
	if err != nil {
		return s, err
	}

	pctFmtStr := "0.00%"
	s.pctFmt, err = f.NewStyle(&excelize.Style{CustomNumFmt: &pctFmtStr})
	if err != nil {
		return s, err
	}

	// pctGreen/pctWarn/pctRed combine the percent number format with a badge
	// color in a single style, for the rare case where an availability value
	// is already known at write time (not a live SetConditionalFormat range)
	// — e.g. the exec summary's single "זמינות ממוצעת %" cell. A cell can
	// only carry one style, so pctFmt alone would lose its color and a plain
	// badge style (greenFill etc.) would lose its % formatting.
	s.pctGreen, err = f.NewStyle(&excelize.Style{
		CustomNumFmt: &pctFmtStr,
		Fill:         excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"C6EFCE"}},
		Font:         &excelize.Font{Color: "276221"},
		Alignment:    &excelize.Alignment{Horizontal: "center"},
		Border: []excelize.Border{
			{Type: "top", Color: "A9D8B4", Style: 1}, {Type: "bottom", Color: "A9D8B4", Style: 1},
			{Type: "left", Color: "A9D8B4", Style: 1}, {Type: "right", Color: "A9D8B4", Style: 1},
		},
	})
	if err != nil {
		return s, err
	}

	s.pctWarn, err = f.NewStyle(&excelize.Style{
		CustomNumFmt: &pctFmtStr,
		Fill:         excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFEB9C"}},
		Font:         &excelize.Font{Color: "9C6500"},
		Alignment:    &excelize.Alignment{Horizontal: "center"},
		Border: []excelize.Border{
			{Type: "top", Color: "E8D488", Style: 1}, {Type: "bottom", Color: "E8D488", Style: 1},
			{Type: "left", Color: "E8D488", Style: 1}, {Type: "right", Color: "E8D488", Style: 1},
		},
	})
	if err != nil {
		return s, err
	}

	s.pctRed, err = f.NewStyle(&excelize.Style{
		CustomNumFmt: &pctFmtStr,
		Fill:         excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFC7CE"}},
		Font:         &excelize.Font{Color: "9C0006"},
		Alignment:    &excelize.Alignment{Horizontal: "center"},
		Border: []excelize.Border{
			{Type: "top", Color: "E6989F", Style: 1}, {Type: "bottom", Color: "E6989F", Style: 1},
			{Type: "left", Color: "E6989F", Style: 1}, {Type: "right", Color: "E6989F", Style: 1},
		},
	})
	if err != nil {
		return s, err
	}

	dateFmtStr := "yyyy-mm-dd"
	s.dateFmt, err = f.NewStyle(&excelize.Style{CustomNumFmt: &dateFmtStr})
	if err != nil {
		return s, err
	}

	dtFmtStr := "yyyy-mm-dd hh:mm"
	s.dtFmt, err = f.NewStyle(&excelize.Style{CustomNumFmt: &dtFmtStr})
	if err != nil {
		return s, err
	}

	intFmtStr := "0"
	s.intFmt, err = f.NewStyle(&excelize.Style{CustomNumFmt: &intFmtStr})
	if err != nil {
		return s, err
	}

	s.wrapText, err = f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{WrapText: true, Vertical: "top"},
	})
	if err != nil {
		return s, err
	}

	gridBorder := func(color string) []excelize.Border {
		return []excelize.Border{
			{Type: "top", Color: color, Style: 1},
			{Type: "bottom", Color: color, Style: 1},
			{Type: "left", Color: color, Style: 1},
			{Type: "right", Color: color, Style: 1},
		}
	}

	s.center, err = f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{Horizontal: "center"},
		Border:    gridBorder("D9D9D9"),
	})
	if err != nil {
		return s, err
	}

	s.redFill, err = f.NewStyle(&excelize.Style{
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFC7CE"}},
		Font:      &excelize.Font{Color: "9C0006"},
		Alignment: &excelize.Alignment{Horizontal: "center"},
		Border:    gridBorder("E6989F"),
	})
	if err != nil {
		return s, err
	}

	s.greenFill, err = f.NewStyle(&excelize.Style{
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"C6EFCE"}},
		Font:      &excelize.Font{Color: "276221"},
		Alignment: &excelize.Alignment{Horizontal: "center"},
		Border:    gridBorder("A9D8B4"),
	})
	if err != nil {
		return s, err
	}

	s.warnFill, err = f.NewStyle(&excelize.Style{
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFEB9C"}},
		Font:      &excelize.Font{Color: "9C6500"},
		Alignment: &excelize.Alignment{Horizontal: "center"},
		Border:    gridBorder("E8D488"),
	})
	if err != nil {
		return s, err
	}

	s.greyFill, err = f.NewStyle(&excelize.Style{
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"E7E6E6"}},
		Font:      &excelize.Font{Color: "808080"},
		Alignment: &excelize.Alignment{Horizontal: "center"},
		Border:    gridBorder("CFCFCF"),
	})
	if err != nil {
		return s, err
	}

	s.gridCell, err = f.NewStyle(&excelize.Style{
		Border: gridBorder("D9D9D9"),
	})
	if err != nil {
		return s, err
	}

	s.gridCellAlt, err = f.NewStyle(&excelize.Style{
		Fill:   zebraFill,
		Border: gridBorder("D9D9D9"),
	})
	if err != nil {
		return s, err
	}

	// Conditional-format styles live in a separate dxfs ID space — see the
	// condGreen/condWarn/condRed doc comment on xlsxStyles. Built via
	// NewConditionalStyle, never NewStyle.
	s.condGreen, err = f.NewConditionalStyle(&excelize.Style{
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"C6EFCE"}},
		Font: &excelize.Font{Color: "276221"},
	})
	if err != nil {
		return s, err
	}

	s.condWarn, err = f.NewConditionalStyle(&excelize.Style{
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFEB9C"}},
		Font: &excelize.Font{Color: "9C6500"},
	})
	if err != nil {
		return s, err
	}

	s.condRed, err = f.NewConditionalStyle(&excelize.Style{
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFC7CE"}},
		Font: &excelize.Font{Color: "9C0006"},
	})
	if err != nil {
		return s, err
	}

	return s, nil
}

// cn returns the cell name for 1-indexed col, row.
func cn(col, row int) string {
	name, _ := excelize.CoordinatesToCellName(col, row)
	return name
}

// setRTL switches a sheet to right-to-left layout so Hebrew reads naturally
// (column A on the right, text flowing right-to-left).
func setRTL(f *excelize.File, sheet string) {
	_ = f.SetSheetView(sheet, 0, &excelize.ViewOptions{RightToLeft: boolPtr(true)})
}

func boolStr(b bool) string {
	return heBool(b)
}

func fmtAvail(v float64) interface{} {
	if v < 0 {
		return heNoData
	}
	return v // stored as fraction; pctFmt displays as %
}

func fmtOptFloat(v *float64) interface{} {
	if v == nil {
		return ""
	}
	return *v
}

func fmtOptInt(v *int) interface{} {
	if v == nil {
		return ""
	}
	return *v
}

// secondsToHumanHe renders a duration (in seconds) as friendly Hebrew, e.g.
// "2 ימים 3 שע׳", "4 שע׳ 12 דק׳", "5 דק׳", "30 שנ׳". Designed for nontechnical
// readers instead of raw second counts.
func secondsToHumanHe(sec float64) string {
	total := int64(sec + 0.5)
	if total <= 0 {
		return "0"
	}
	days := total / 86400
	hours := (total % 86400) / 3600
	mins := (total % 3600) / 60
	secs := total % 60
	var parts []string
	if days > 0 {
		parts = append(parts, fmt.Sprintf("%d ימים", days))
	}
	if hours > 0 {
		parts = append(parts, fmt.Sprintf("%d שע׳", hours))
	}
	if mins > 0 && days == 0 { // omit minutes once we're showing days, for brevity
		parts = append(parts, fmt.Sprintf("%d דק׳", mins))
	}
	if len(parts) == 0 {
		parts = append(parts, fmt.Sprintf("%d שנ׳", secs))
	}
	return strings.Join(parts, " ")
}

// availDeltaHe renders the change-vs-previous-period in percentage points with a
// sign, or "—" when not available.
func availDeltaHe(v *float64) string {
	if v == nil {
		return "-"
	}
	sign := ""
	if *v > 0 {
		sign = "+"
	}
	return sign + strconv.FormatFloat(*v, 'f', 1, 64) + "%"
}

// snapshotStatusHe maps a stored status token to the Hebrew label shown in the
// 08:00 snapshot ("" → "אין נתונים").
func snapshotStatusHe(token string) string {
	if token == "" {
		return heNoData
	}
	return heStatus(token)
}

// snapshotFillFor returns the cell style for a snapshot status token.
func snapshotFillFor(token string, st xlsxStyles) int {
	switch token {
	case "UP":
		return st.greenFill
	case "DOWN":
		return st.redFill
	case "FLICKERING":
		return st.warnFill
	default: // "" (no data) and UNKNOWN
		return st.greyFill
	}
}

// changedCellStyle highlights the snapshot "status changed?" verdict so a
// "כן" (yes) jumps out at a glance: warnFill (orange) when true, plain
// centered otherwise ("לא" or "-" for insufficient data).
func changedCellStyle(v *bool, st xlsxStyles) int {
	if v != nil && *v {
		return st.warnFill
	}
	return st.center
}

// snapshotDayHeaderHe formats a snapshot day as "<weekday> dd/MM" in the report tz.
func snapshotDayHeaderHe(day time.Time, loc *time.Location) string {
	d := day.In(loc)
	return fmt.Sprintf("%s %02d/%02d", heWeekdays[int(d.Weekday())], d.Day(), int(d.Month()))
}

// reportPeriodLabelHe builds a human-friendly Hebrew period label, e.g.
// "שבוע 26 · 22/06/2026–28/06/2026 (ראשון–שבת)" for a weekly report.
// All dates are rendered in the report's own timezone.
func reportPeriodLabelHe(ra *ReportAnalysis) string {
	loc, _ := time.LoadLocation(ra.Timezone)
	if loc == nil {
		loc = time.UTC
	}
	s := ra.PeriodStart.In(loc)
	e := ra.PeriodEnd.In(loc)
	const dmy = "02/01/2006"
	switch ra.ReportType {
	case TypeWeekly, TypeWeeklyNetworkHealth:
		wn := ReportingWeekNumber(s)
		if ra.WeekNumber != nil {
			wn = *ra.WeekNumber
		}
		return fmt.Sprintf("שבוע %d · %s–%s (ראשון–שבת)", wn, s.Format(dmy), e.Format(dmy))
	case TypeDaily:
		return s.Format(dmy)
	case TypeMonthly:
		return s.Format("01/2006")
	default:
		return s.Format(dmy+" 15:04") + " – " + e.Format(dmy+" 15:04")
	}
}

// XLSXOptions carries job-level settings that are shown in the report header
// but do not belong in the canonical ReportAnalysis (which holds only results).
type XLSXOptions struct {
	ScopeKind         string // "all" | "dashboard" | "panel" | "device"
	CriticalOnly      bool
	ExcludeMuted      bool
	IncludeComparison bool
	IncludeBaseline   bool
	ChangeLog         []domain.LogEntry // device/panel/dashboard CRUD events during period
	// HostNetworkEvents are gateway/domain-controller status transitions (the
	// monitoring host's own connectivity, not a device) during the period —
	// see db.ListHostNetworkHistoryBetween.
	HostNetworkEvents []db.HostNetworkHistoryRow
}

// RenderXLSX renders the canonical ReportAnalysis into a multi-sheet XLSX workbook
// aimed at nontechnical readers. jobID is accepted for call compatibility but is
// intentionally not shown (reports carry only network/device data).
// devices carries device aliases (panel/dashboard placement).
func RenderXLSX(ra *ReportAnalysis, jobID string, devices []db.ScopeDevice, opts XLSXOptions) ([]byte, error) {
	_ = jobID // not rendered — kept for caller compatibility
	f := excelize.NewFile()
	defer f.Close()

	st, err := newXLSXStyles(f)
	if err != nil {
		return nil, fmt.Errorf("xlsx: create styles: %w", err)
	}

	f.SetSheetName("Sheet1", sheetExecSummary)

	if err := writeExecSummary(f, ra, opts, st); err != nil {
		return nil, fmt.Errorf("xlsx exec summary: %w", err)
	}
	if err := writeMorningSnapshotSheet(f, ra, devices, st); err != nil {
		return nil, fmt.Errorf("xlsx morning snapshot: %w", err)
	}
	if err := writeEveningSnapshotSheet(f, ra, devices, st); err != nil {
		return nil, fmt.Errorf("xlsx evening snapshot: %w", err)
	}
	if err := writeDeviceHealthSheet(f, ra, opts, st); err != nil {
		return nil, fmt.Errorf("xlsx device health: %w", err)
	}
	if err := writeIncidentsSheet(f, ra, st); err != nil {
		return nil, fmt.Errorf("xlsx incidents: %w", err)
	}
	if err := writeDashPanelSheet(f, ra, devices, st); err != nil {
		return nil, fmt.Errorf("xlsx dashboard panel: %w", err)
	}
	if err := writeChangelogSheet(f, opts.ChangeLog, ra.Timezone, st); err != nil {
		return nil, fmt.Errorf("xlsx changelog: %w", err)
	}
	if len(opts.HostNetworkEvents) > 0 {
		if err := writeHostNetworkEventsSheet(f, opts.HostNetworkEvents, ra.Timezone, st); err != nil {
			return nil, fmt.Errorf("xlsx host network events: %w", err)
		}
	}
	// Glossary is written last so it's always the final tab, regardless of
	// which conditional sheets above it ended up present.
	if err := writeGlossarySheet(f, ra, st); err != nil {
		return nil, fmt.Errorf("xlsx glossary: %w", err)
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, fmt.Errorf("xlsx write buffer: %w", err)
	}
	return buf.Bytes(), nil
}

// ---------------------------------------------------------------------------
// Executive Summary sheet
// ---------------------------------------------------------------------------

// rowStyles picks the zebra-banded label/value style pair for the i-th row
// (0-indexed) of a key/value block, so alternating rows are easy to track
// across the sheet's width.
func rowStyles(i int, st xlsxStyles) (label, value int) {
	if i%2 == 1 {
		return st.labelAlt, st.valueAlt
	}
	return st.label, st.value
}

// writeSectionBar writes a full-width colored section-header bar (merged
// A:B) and returns the row index immediately below it.
func writeSectionBar(f *excelize.File, sheet string, row int, title string, st xlsxStyles) int {
	f.SetCellValue(sheet, cn(1, row), title)
	f.SetCellStyle(sheet, cn(1, row), cn(2, row), st.sectionHeader)
	f.MergeCell(sheet, cn(1, row), cn(2, row))
	f.SetRowHeight(sheet, row, 20)
	return row + 1
}

func writeExecSummary(f *excelize.File, ra *ReportAnalysis, opts XLSXOptions, st xlsxStyles) error {
	sheet := sheetExecSummary
	setRTL(f, sheet)

	f.SetColWidth(sheet, "A", "A", 28)
	f.SetColWidth(sheet, "B", "B", 38)

	row := 1

	// Hero title band: report type + period, on a soft tinted background so
	// the sheet has a clear visual anchor at the top.
	heroFill := excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"E9EEF7"}}
	titleStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 16, Color: "1F3864"},
		Alignment: &excelize.Alignment{Horizontal: "right", Vertical: "center"},
		Fill:      heroFill,
	})
	periodStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11},
		Alignment: &excelize.Alignment{Horizontal: "right", Vertical: "center"},
		Fill:      heroFill,
	})
	f.SetCellValue(sheet, cn(1, row), heReportType(ra.ReportType))
	f.SetCellStyle(sheet, cn(1, row), cn(2, row), titleStyle)
	f.MergeCell(sheet, cn(1, row), cn(2, row))
	f.SetRowHeight(sheet, row, 28)
	row++
	f.SetCellValue(sheet, cn(1, row), reportPeriodLabelHe(ra))
	f.SetCellStyle(sheet, cn(1, row), cn(2, row), periodStyle)
	f.MergeCell(sheet, cn(1, row), cn(2, row))
	f.SetRowHeight(sheet, row, 20)
	row++
	row++

	// Report metadata (no app internals).
	row = writeSectionBar(f, sheet, row, "פרטי הדוח", st)
	meta := [][]interface{}{
		{"נוצר בתאריך", ra.GeneratedAt},
		{"דוח חלקי", boolStr(ra.IsPartial)},
	}
	for i, kv := range meta {
		labelStyle, valueStyle := rowStyles(i, st)
		f.SetCellValue(sheet, cn(1, row), kv[0])
		f.SetCellStyle(sheet, cn(1, row), cn(1, row), labelStyle)
		switch v := kv[1].(type) {
		case string:
			f.SetCellValue(sheet, cn(2, row), v)
			f.SetCellStyle(sheet, cn(2, row), cn(2, row), valueStyle)
		default:
			f.SetCellValue(sheet, cn(2, row), v)
			f.SetCellStyle(sheet, cn(2, row), cn(2, row), st.dtFmt)
		}
		row++
	}
	row++

	// Scope counts.
	row = writeSectionBar(f, sheet, row, "היקף הדוח", st)
	scope := [][]interface{}{
		{"סך כתובות", ra.TotalTargets},
		{"כתובות קריטיות", ra.CriticalTargets},
		{"כתובות מושתקות", ra.MutedTargets},
	}
	for i, kv := range scope {
		labelStyle, valueStyle := rowStyles(i, st)
		f.SetCellValue(sheet, cn(1, row), kv[0])
		f.SetCellStyle(sheet, cn(1, row), cn(1, row), labelStyle)
		f.SetCellValue(sheet, cn(2, row), kv[1])
		f.SetCellStyle(sheet, cn(2, row), cn(2, row), valueStyle)
		row++
	}
	row++

	// Report settings.
	row = writeSectionBar(f, sheet, row, "הגדרות ניתוח", st)
	settings := [][]interface{}{
		{"היקף", heScopeKind(opts.ScopeKind)},
		{"כתובות קריטיות בלבד", heBool(opts.CriticalOnly)},
		{"ללא כתובות מושתקות", heBool(opts.ExcludeMuted)},
		{"השוואה לתקופה קודמת", heBool(opts.IncludeComparison)},
		{"ניתוח בסיס היסטורי", heBool(opts.IncludeBaseline)},
	}
	for i, kv := range settings {
		labelStyle, valueStyle := rowStyles(i, st)
		f.SetCellValue(sheet, cn(1, row), kv[0])
		f.SetCellStyle(sheet, cn(1, row), cn(1, row), labelStyle)
		f.SetCellValue(sheet, cn(2, row), kv[1])
		f.SetCellStyle(sheet, cn(2, row), cn(2, row), valueStyle)
		row++
	}
	row++

	// Network summary section. Rows carrying a genuinely bad signal (any
	// disconnected/critical-down/incident count > 0) get their value cell
	// emphasized in red/amber so the reader's eye lands on them first.
	if na := ra.NetworkAggregate; na != nil {
		row = writeSectionBar(f, sheet, row, "סיכום רשת", st)

		type netRow struct {
			label string
			val   interface{}
			alert int // count that drives alert styling when > 0; -1 = never alert
			amber bool
		}
		netRows := []netRow{
			{"זמינות ממוצעת %", fmtAvail(na.AvgAvailability), -1, false},
			{"כתובות עומדות ביעד", na.TargetsMeetingTarget, -1, false},
			{"כתובות זמינות מתחת ליעד", na.TargetsAvailableBelowTarget, na.TargetsAvailableBelowTarget, true},
			{"כתובות פעילות", na.TargetsUp, -1, false},
			{"כתובות לא יציבות", na.TargetsFlickering, na.TargetsFlickering, true},
			{"כתובות מנותקות", na.TargetsDown, na.TargetsDown, false},
			{"קריטיות מנותקות", na.CriticalDown, na.CriticalDown, false},
			{"סך תקריות", na.TotalIncidents, na.TotalIncidents, true},
		}
		for i, nr := range netRows {
			labelStyle, valueStyle := rowStyles(i, st)
			f.SetCellValue(sheet, cn(1, row), nr.label)
			f.SetCellStyle(sheet, cn(1, row), cn(1, row), labelStyle)
			valCell := cn(2, row)
			switch v := nr.val.(type) {
			case float64:
				f.SetCellValue(sheet, valCell, v)
				f.SetCellStyle(sheet, valCell, valCell, availabilityPctStyle(v, st))
			default:
				f.SetCellValue(sheet, valCell, v)
				cellStyle := valueStyle
				if nr.alert > 0 {
					cellStyle = st.alertRed
					if nr.amber {
						cellStyle = st.alertAmber
					}
				}
				f.SetCellStyle(sheet, valCell, valCell, cellStyle)
			}
			row++
		}
		row++
	}

	return nil
}

// ---------------------------------------------------------------------------
// Morning 08:00 / evening 20:00 snapshot sheets (matrix: dashboard → panel →
// device × day)
// ---------------------------------------------------------------------------

func writeMorningSnapshotSheet(f *excelize.File, ra *ReportAnalysis, devices []db.ScopeDevice, st xlsxStyles) error {
	return writeSnapshotSheet(f, sheetMorningSnapshot, "סטטוס כתובות בשעה 08:00 - לכל יום בתקופה",
		snapshotChangedHeaderHe(ra.ReportType, false),
		ra, ra.SnapshotDays,
		func(ta TargetAnalysis) []string { return ta.MorningStatuses },
		func(ta TargetAnalysis) *bool { return ta.MorningStatusChanged },
		devices, st)
}

func writeEveningSnapshotSheet(f *excelize.File, ra *ReportAnalysis, devices []db.ScopeDevice, st xlsxStyles) error {
	return writeSnapshotSheet(f, sheetEveningSnapshot, "סטטוס כתובות בשעה 20:00 - לכל יום בתקופה",
		snapshotChangedHeaderHe(ra.ReportType, true),
		ra, ra.EveningSnapshotDays,
		func(ta TargetAnalysis) []string { return ta.EveningStatuses },
		func(ta TargetAnalysis) *bool { return ta.EveningStatusChanged },
		devices, st)
}

// snapshotChangedHeaderHe picks the "changed" column's header text: daily
// reports compare a single day to yesterday (worded per snapshot hour);
// every other report type (weekly/monthly/custom/etc.) has multiple in-period
// days and asks whether any of them differed.
func snapshotChangedHeaderHe(reportType string, evening bool) string {
	if reportType == TypeDaily {
		if evening {
			return "סטטוס שונה מאתמול בערב?"
		}
		return "סטטוס שונה מאתמול בבוקר?"
	}
	return "סטטוס שונה באחד הימים או יותר?"
}

func writeSnapshotSheet(
	f *excelize.File,
	sheet string,
	title string,
	changedHeader string,
	ra *ReportAnalysis,
	days []time.Time,
	statusesFor func(TargetAnalysis) []string,
	changedFor func(TargetAnalysis) *bool,
	devices []db.ScopeDevice,
	st xlsxStyles,
) error {
	f.NewSheet(sheet)
	setRTL(f, sheet)

	loc, _ := time.LoadLocation(ra.Timezone)
	if loc == nil {
		loc = time.UTC
	}
	// Fixed columns are לוח/פאנל/התקן/כתובת plus the "changed" verdict column.
	nFixed := len(snapshotFixedHeadersHe) + 1
	changedCol := len(snapshotFixedHeadersHe) + 1
	nCols := nFixed + len(days)
	if nCols < 1 {
		nCols = 1
	}

	f.SetColWidth(sheet, "A", "C", 22)
	f.SetColWidth(sheet, "D", "D", 16)
	changedColName, _ := excelize.ColumnNumberToName(changedCol)
	f.SetColWidth(sheet, changedColName, changedColName, 20)
	if len(days) > 0 {
		firstDayCol, _ := excelize.ColumnNumberToName(nFixed + 1)
		lastDayCol, _ := excelize.ColumnNumberToName(nFixed + len(days))
		f.SetColWidth(sheet, firstDayCol, lastDayCol, 12)
	}

	// Title.
	titleStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 13, Color: "1F3864"},
		Alignment: &excelize.Alignment{Horizontal: "right"},
	})
	f.SetCellValue(sheet, cn(1, 1), title)
	f.SetCellStyle(sheet, cn(1, 1), cn(nCols, 1), titleStyle)
	f.MergeCell(sheet, cn(1, 1), cn(nCols, 1))

	// Header row.
	headerRow := 2
	for i, h := range snapshotFixedHeadersHe {
		c := cn(i+1, headerRow)
		f.SetCellValue(sheet, c, h)
		f.SetCellStyle(sheet, c, c, st.header)
	}
	f.SetCellValue(sheet, cn(changedCol, headerRow), changedHeader)
	f.SetCellStyle(sheet, cn(changedCol, headerRow), cn(changedCol, headerRow), st.header)
	for j, day := range days {
		c := cn(nFixed+j+1, headerRow)
		f.SetCellValue(sheet, c, snapshotDayHeaderHe(day, loc))
		f.SetCellStyle(sheet, c, c, st.header)
	}

	// Freeze the header row and the fixed (label) columns.
	f.SetPanes(sheet, &excelize.Panes{
		Freeze: true, XSplit: nFixed, YSplit: headerRow,
		TopLeftCell: cn(nFixed+1, headerRow+1), ActivePane: "bottomRight",
	})

	// Lookups by target.
	msByTarget := make(map[int64][]string, len(ra.Targets))
	changedByTarget := make(map[int64]*bool, len(ra.Targets))
	addrByTarget := make(map[int64]string, len(ra.Targets))
	for _, ta := range ra.Targets {
		msByTarget[ta.TargetID] = statusesFor(ta)
		changedByTarget[ta.TargetID] = changedFor(ta)
		addrByTarget[ta.TargetID] = addrOf(ta)
	}

	// Stable grouping order: dashboard → panel → device.
	rows := make([]db.ScopeDevice, len(devices))
	copy(rows, devices)
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].DashboardName != rows[j].DashboardName {
			return rows[i].DashboardName < rows[j].DashboardName
		}
		if rows[i].PanelName != rows[j].PanelName {
			return rows[i].PanelName < rows[j].PanelName
		}
		return rows[i].DeviceName < rows[j].DeviceName
	})

	r := headerRow + 1
	prevDash, prevPanel := "\x00", "\x00"
	for rowIdx, d := range rows {
		fixedStyle := st.gridCell
		if rowIdx%2 == 1 {
			fixedStyle = st.gridCellAlt
		}

		// Repeat-blank dashboard/panel cells for visual grouping.
		if d.DashboardName != prevDash {
			f.SetCellValue(sheet, cn(1, r), d.DashboardName)
		}
		if d.DashboardName != prevDash || d.PanelName != prevPanel {
			f.SetCellValue(sheet, cn(2, r), d.PanelName)
		}
		f.SetCellValue(sheet, cn(3, r), d.DeviceName)
		addr := addrByTarget[d.TargetID]
		if addr == "" {
			addr = strconv.FormatInt(d.TargetID, 10)
		}
		f.SetCellValue(sheet, cn(4, r), addr)
		f.SetCellStyle(sheet, cn(1, r), cn(4, r), fixedStyle)

		changed := changedByTarget[d.TargetID]
		changedCell := cn(changedCol, r)
		f.SetCellValue(sheet, changedCell, heOptBool(changed))
		f.SetCellStyle(sheet, changedCell, changedCell, changedCellStyle(changed, st))

		ms := msByTarget[d.TargetID]
		for j := range days {
			cell := cn(nFixed+j+1, r)
			token := ""
			if j < len(ms) {
				token = ms[j]
			}
			f.SetCellValue(sheet, cell, snapshotStatusHe(token))
			f.SetCellStyle(sheet, cell, cell, snapshotFillFor(token, st))
		}

		prevDash, prevPanel = d.DashboardName, d.PanelName
		r++
	}

	// Filter buttons on every column, covering the full data range.
	_ = f.AutoFilter(sheet, cn(1, headerRow)+":"+cn(nCols, r-1), nil)

	return nil
}

// ---------------------------------------------------------------------------
// Device Health sheet (trimmed to key metrics)
// ---------------------------------------------------------------------------

// addrOf returns the human-readable address for a target, falling back to the
// numeric target ID when no address was resolved.
func addrOf(ta TargetAnalysis) string {
	if ta.Address != "" {
		return ta.Address
	}
	return strconv.FormatInt(ta.TargetID, 10)
}

// baselineColumnHe renders the 30-day-baseline trend column: the Hebrew
// status label, plus the delta in percentage points when it was actually
// computed (e.g. "השתפר (+6.3%)"). BaselineStatus defaults to
// INSUFFICIENT_BASELINE both when the option wasn't requested for this
// report AND when it was requested but there wasn't enough historical data —
// those two cases must read differently, so includeBaseline (the report's
// own opts flag) is the only reliable signal of "not requested" and takes
// priority: a plain "-" when the option was off at all.
func baselineColumnHe(ta TargetAnalysis, includeBaseline bool) string {
	if !includeBaseline {
		return "-"
	}
	label := heBaselineStatus(ta.BaselineStatus)
	if ta.BaselineDeltaPct == nil {
		return label
	}
	sign := ""
	if *ta.BaselineDeltaPct > 0 {
		sign = "+"
	}
	return label + " (" + sign + strconv.FormatFloat(*ta.BaselineDeltaPct, 'f', 1, 64) + "%)"
}

// baselineCellStyle colors the "מגמה מול 30 הימים האחרונים" badge to match
// its verdict: green when the address improved, red when it degraded, a
// neutral bordered box when normal, grey when there wasn't enough history —
// and the plain default (no color) when the option wasn't requested at all.
func baselineCellStyle(ta TargetAnalysis, includeBaseline bool, st xlsxStyles) int {
	if !includeBaseline {
		return 0
	}
	switch ta.BaselineStatus {
	case "IMPROVED":
		return st.greenFill
	case "DEGRADED":
		return st.redFill
	case "NORMAL":
		return st.center
	default: // INSUFFICIENT_BASELINE
		return st.greyFill
	}
}

// deltaCellStyle colors the "שינוי זמינות מהתקופה הקודמת" badge green for an
// improvement, red for a regression, and leaves the default style when the
// comparison wasn't computed (nil — option off or no previous-period data).
func deltaCellStyle(v *float64, st xlsxStyles) int {
	if v == nil {
		return 0
	}
	if *v < 0 {
		return st.redFill
	}
	if *v > 0 {
		return st.greenFill
	}
	return st.center
}

// meetsTargetCellStyle colors the "זמינות מעל 99%?" badge green/red for a
// definite כן/לא, or leaves the default when there wasn't enough data to
// judge (nil).
func meetsTargetCellStyle(v *bool, st xlsxStyles) int {
	if v == nil {
		return 0
	}
	if *v {
		return st.greenFill
	}
	return st.redFill
}

// criticalCellStyle highlights a critical address so it's impossible to miss
// while scanning the sheet.
func criticalCellStyle(isCritical bool, st xlsxStyles) int {
	if isCritical {
		return st.warnFill
	}
	return 0
}

// availabilityPctStyle picks the percent+color badge for an already-known
// availability fraction, using the same ≥99%/≥95%/<95% thresholds as the
// Device Health sheet's live SetConditionalFormat rule — so every sheet that
// shows an availability percentage colors it the same way.
func availabilityPctStyle(fraction float64, st xlsxStyles) int {
	switch {
	case fraction >= xlsxAvailabilityThresholdGood:
		return st.pctGreen
	case fraction >= xlsxAvailabilityThresholdWarn:
		return st.pctWarn
	default:
		return st.pctRed
	}
}

// deviceHealthRow returns the typed row values in deviceHealthHeadersHe order.
func deviceHealthRow(ta TargetAnalysis, includeBaseline bool) []interface{} {
	return []interface{}{
		addrOf(ta),                            // כתובת
		boolStr(ta.IsCritical),                // קריטי
		fmtAvail(ta.Availability),             // זמינות % (fraction → pct)
		secondsToHumanHe(ta.DownSeconds),      // זמן מנותק
		ta.IncidentCount,                      // מספר תקריות
		fmtOptFloat(ta.AvgLatencyMs),          // השהיה ממוצעת (ms)
		heOptBool(ta.MeetsTarget),             // זמינות מעל 99%?
		availDeltaHe(ta.AvailDeltaPct),        // שינוי זמינות מהתקופה הקודמת
		baselineColumnHe(ta, includeBaseline), // מגמה מול 30 הימים האחרונים
	}
}

func writeDeviceHealthSheet(f *excelize.File, ra *ReportAnalysis, opts XLSXOptions, st xlsxStyles) error {
	sheet := sheetDeviceHealth
	f.NewSheet(sheet)
	setRTL(f, sheet)
	f.SetColWidth(sheet, "A", "A", 18) // address
	f.SetColWidth(sheet, "B", "B", 8)  // critical
	f.SetColWidth(sheet, "C", "H", 16)
	f.SetColWidth(sheet, "D", "D", 24) // downtime — e.g. "5 ימים 12 שע׳" needs more room than the default 16
	f.SetColWidth(sheet, "I", "I", 26) // baseline trend — status label + delta, e.g. "השתפר (+6.3%)"

	for i, h := range deviceHealthHeadersHe {
		cell := cn(i+1, 1)
		f.SetCellValue(sheet, cell, h)
		f.SetCellStyle(sheet, cell, cell, st.header)
	}
	f.SetPanes(sheet, &excelize.Panes{
		Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft",
	})

	for r, ta := range ra.Targets {
		row := r + 2
		for c, v := range deviceHealthRow(ta, opts.IncludeBaseline) {
			cell := cn(c+1, row)
			f.SetCellValue(sheet, cell, v)
			switch c {
			case 1: // critical flag — highlight כן
				f.SetCellStyle(sheet, cell, cell, criticalCellStyle(ta.IsCritical, st))
			case 2: // availability — fraction → %
				if _, ok := v.(float64); ok {
					f.SetCellStyle(sheet, cell, cell, st.pctFmt)
				}
			case 5: // avg latency — number
				if _, ok := v.(float64); ok {
					f.SetCellStyle(sheet, cell, cell, st.numFmt)
				}
			case 6: // meets availability target?
				f.SetCellStyle(sheet, cell, cell, meetsTargetCellStyle(ta.MeetsTarget, st))
			case 7: // change vs. previous period
				f.SetCellStyle(sheet, cell, cell, deltaCellStyle(ta.AvailDeltaPct, st))
			case 8: // 30-day baseline trend
				f.SetCellStyle(sheet, cell, cell, baselineCellStyle(ta, opts.IncludeBaseline, st))
			}
		}
	}

	lastRow := len(ra.Targets) + 1
	if lastRow < 2 {
		lastRow = 2
	}
	lastColName, _ := excelize.ColumnNumberToName(len(deviceHealthHeadersHe))
	showRowStripes := true
	if err := f.AddTable(sheet, &excelize.Table{
		Range:          "A1:" + lastColName + strconv.Itoa(lastRow),
		Name:           tableDeviceHealth,
		StyleName:      "TableStyleMedium2",
		ShowRowStripes: &showRowStripes,
	}); err != nil {
		return fmt.Errorf("device health table: %w", err)
	}

	// Conditional formatting on the availability column (col C = 3).
	// Rules are evaluated in priority order; Excel stops at the first match.
	// Two things previously caused Excel's "Repaired Records: Conditional
	// formatting" warning on open, both now avoided: the "between" operator
	// (excelize emits invalid XML for it — use two ">="/"<" rules instead),
	// and passing a NewStyle ID as Format (Format must be a dxfId from
	// NewConditionalStyle — see condGreen/condWarn/condRed on xlsxStyles).
	if len(ra.Targets) > 0 {
		availRange := "C2:C" + strconv.Itoa(len(ra.Targets)+1)
		goodThreshold := strconv.FormatFloat(xlsxAvailabilityThresholdGood, 'f', 4, 64)
		warnThreshold := strconv.FormatFloat(xlsxAvailabilityThresholdWarn, 'f', 4, 64)
		_ = f.SetConditionalFormat(sheet, availRange, []excelize.ConditionalFormatOptions{
			{Type: "cell", Criteria: ">=", Format: &st.condGreen, Value: goodThreshold}, // ≥99% green
			{Type: "cell", Criteria: ">=", Format: &st.condWarn, Value: warnThreshold},  // ≥95% yellow (green already caught ≥99)
			{Type: "cell", Criteria: "<", Format: &st.condRed, Value: warnThreshold},    // <95%  red
		})
	}

	return nil
}

// ---------------------------------------------------------------------------
// Incidents sheet
// ---------------------------------------------------------------------------

func writeIncidentsSheet(f *excelize.File, ra *ReportAnalysis, st xlsxStyles) error {
	sheet := sheetIncidents
	f.NewSheet(sheet)
	setRTL(f, sheet)
	f.SetColWidth(sheet, "A", "A", 18)
	f.SetColWidth(sheet, "B", "C", 20)
	f.SetColWidth(sheet, "D", "D", 16)
	f.SetColWidth(sheet, "E", "F", 12)

	for i, h := range incidentHeadersHe {
		cell := cn(i+1, 1)
		f.SetCellValue(sheet, cell, h)
		f.SetCellStyle(sheet, cell, cell, st.header)
	}
	f.SetPanes(sheet, &excelize.Panes{
		Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft",
	})

	row := 2
	for _, ta := range ra.Targets {
		for _, inc := range ta.Incidents {
			f.SetCellValue(sheet, cn(1, row), addrOf(ta))
			f.SetCellValue(sheet, cn(2, row), inc.StartedAt)
			f.SetCellStyle(sheet, cn(2, row), cn(2, row), st.dtFmt)
			if inc.EndedAt != nil {
				f.SetCellValue(sheet, cn(3, row), *inc.EndedAt)
				f.SetCellStyle(sheet, cn(3, row), cn(3, row), st.dtFmt)
			} else {
				f.SetCellValue(sheet, cn(3, row), "")
			}
			f.SetCellValue(sheet, cn(4, row), secondsToHumanHe(inc.DurationSeconds))
			f.SetCellValue(sheet, cn(5, row), heStatus(inc.Status))
			f.SetCellStyle(sheet, cn(5, row), cn(5, row), snapshotFillFor(inc.Status, st))
			f.SetCellValue(sheet, cn(6, row), boolStr(inc.IsOpen))
			openStyle := st.greenFill
			if inc.IsOpen {
				openStyle = st.redFill // still unresolved — needs attention
			}
			f.SetCellStyle(sheet, cn(6, row), cn(6, row), openStyle)
			row++
		}
	}

	lastRow := row - 1
	if lastRow < 2 {
		lastRow = 2
	}
	showRowStripes := true
	_ = f.AddTable(sheet, &excelize.Table{
		Range:          "A1:F" + strconv.Itoa(lastRow),
		Name:           tableIncidents,
		StyleName:      "TableStyleMedium2",
		ShowRowStripes: &showRowStripes,
	})
	return nil
}

// ---------------------------------------------------------------------------
// Dashboard / Panel placement sheet
// ---------------------------------------------------------------------------

func writeDashPanelSheet(f *excelize.File, ra *ReportAnalysis, devices []db.ScopeDevice, st xlsxStyles) error {
	sheet := sheetDashPanel
	f.NewSheet(sheet)
	setRTL(f, sheet)
	f.SetColWidth(sheet, "A", "C", 24)
	f.SetColWidth(sheet, "D", "D", 16)
	f.SetColWidth(sheet, "E", "F", 10)
	f.SetColWidth(sheet, "G", "G", 14)

	for i, h := range dashPanelHeadersHe {
		cell := cn(i+1, 1)
		f.SetCellValue(sheet, cell, h)
		f.SetCellStyle(sheet, cell, cell, st.header)
	}
	f.SetPanes(sheet, &excelize.Panes{
		Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft",
	})

	availMap := make(map[int64]float64, len(ra.Targets))
	addrMap := make(map[int64]string, len(ra.Targets))
	for _, ta := range ra.Targets {
		availMap[ta.TargetID] = ta.Availability
		addrMap[ta.TargetID] = addrOf(ta)
	}

	rows := make([]db.ScopeDevice, len(devices))
	copy(rows, devices)
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].DashboardName != rows[j].DashboardName {
			return rows[i].DashboardName < rows[j].DashboardName
		}
		if rows[i].PanelName != rows[j].PanelName {
			return rows[i].PanelName < rows[j].PanelName
		}
		return rows[i].DeviceName < rows[j].DeviceName
	})

	row := 2
	for _, d := range rows {
		addr := addrMap[d.TargetID]
		if addr == "" {
			addr = strconv.FormatInt(d.TargetID, 10)
		}
		f.SetCellValue(sheet, cn(1, row), d.DashboardName)
		f.SetCellValue(sheet, cn(2, row), d.PanelName)
		f.SetCellValue(sheet, cn(3, row), d.DeviceName)
		f.SetCellValue(sheet, cn(4, row), addr)
		f.SetCellValue(sheet, cn(5, row), boolStr(d.IsCritical))
		f.SetCellStyle(sheet, cn(5, row), cn(5, row), criticalCellStyle(d.IsCritical, st))
		f.SetCellValue(sheet, cn(6, row), boolStr(d.IsMuted))
		if d.IsMuted {
			f.SetCellStyle(sheet, cn(6, row), cn(6, row), st.greyFill)
		}
		if avail, ok := availMap[d.TargetID]; ok {
			v := fmtAvail(avail)
			f.SetCellValue(sheet, cn(7, row), v)
			if _, isFloat := v.(float64); isFloat {
				f.SetCellStyle(sheet, cn(7, row), cn(7, row), availabilityPctStyle(avail, st))
			}
		}
		row++
	}

	lastRow := row - 1
	if lastRow < 2 {
		lastRow = 2
	}
	showRowStripes := true
	_ = f.AddTable(sheet, &excelize.Table{
		Range:          "A1:G" + strconv.Itoa(lastRow),
		Name:           tableDashPanel,
		StyleName:      "TableStyleMedium2",
		ShowRowStripes: &showRowStripes,
	})
	return nil
}

// ---------------------------------------------------------------------------
// Configuration-changes sheet (device/panel/dashboard CRUD during period)
// ---------------------------------------------------------------------------

// auditVal extracts a string field from an audit value (which is map[string]interface{}).
func auditVal(v interface{}, key string) string {
	m, ok := v.(map[string]interface{})
	if !ok {
		return ""
	}
	if val, ok := m[key]; ok && val != nil {
		return fmt.Sprintf("%v", val)
	}
	return ""
}

// changelogDetails builds a short Hebrew diff string for update entries.
func changelogDetails(e domain.LogEntry) string {
	if e.ActionType != "update" {
		return ""
	}
	prev, hasPrev := e.PreviousValue.(map[string]interface{})
	next, hasNext := e.NewValue.(map[string]interface{})
	if !hasPrev || !hasNext {
		return ""
	}
	interestingFields := map[string]string{
		"name":                "שם",
		"ip":                  "IP",
		"is_critical":         "קריטי",
		"notifications_muted": "מושתק",
	}
	var parts []string
	for field, label := range interestingFields {
		pv := fmt.Sprintf("%v", prev[field])
		nv := fmt.Sprintf("%v", next[field])
		if pv != nv && pv != "<nil>" && nv != "<nil>" {
			parts = append(parts, label+": "+pv+" → "+nv)
		}
	}
	return strings.Join(parts, " | ")
}

func writeChangelogSheet(f *excelize.File, entries []domain.LogEntry, timezone string, st xlsxStyles) error {
	sheet := sheetChangelog
	f.NewSheet(sheet)
	setRTL(f, sheet)
	f.SetColWidth(sheet, "A", "A", 20) // timestamp
	f.SetColWidth(sheet, "B", "B", 12) // type
	f.SetColWidth(sheet, "C", "C", 10) // action
	f.SetColWidth(sheet, "D", "D", 22) // name
	f.SetColWidth(sheet, "E", "E", 16) // IP
	f.SetColWidth(sheet, "F", "F", 40) // details
	f.SetColWidth(sheet, "G", "G", 16) // user

	for i, h := range changelogHeadersHe {
		cell := cn(i+1, 1)
		f.SetCellValue(sheet, cell, h)
		f.SetCellStyle(sheet, cell, cell, st.header)
	}
	f.SetPanes(sheet, &excelize.Panes{
		Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft",
	})

	loc, _ := time.LoadLocation(timezone)
	if loc == nil {
		loc = time.UTC
	}

	entityTypeHe := map[string]string{
		"device":    "התקן",
		"panel":     "פאנל",
		"dashboard": "לוח בקרה",
	}
	actionHe := map[string]string{
		"create": "נוסף",
		"update": "עודכן",
		"delete": "הוסר",
	}

	for r, e := range entries {
		row := r + 2
		val := e.NewValue
		if e.ActionType == "delete" {
			val = e.PreviousValue
		}
		name := auditVal(val, "name")
		ip := auditVal(val, "ip")
		details := changelogDetails(e)
		by := ""
		if e.PerformedBy != nil {
			by = *e.PerformedBy
		}

		f.SetCellValue(sheet, cn(1, row), e.Timestamp.In(loc).Format("02/01/2006 15:04"))
		f.SetCellValue(sheet, cn(2, row), entityTypeHe[e.EntityType])
		f.SetCellValue(sheet, cn(3, row), actionHe[e.ActionType])
		f.SetCellValue(sheet, cn(4, row), name)
		f.SetCellValue(sheet, cn(5, row), ip)
		f.SetCellValue(sheet, cn(6, row), details)
		f.SetCellValue(sheet, cn(7, row), by)
	}

	lastRow := len(entries) + 1
	if lastRow < 2 {
		lastRow = 2
	}
	lastColName, _ := excelize.ColumnNumberToName(len(changelogHeadersHe))
	showRowStripes := true
	_ = f.AddTable(sheet, &excelize.Table{
		Range:          "A1:" + lastColName + strconv.Itoa(lastRow),
		Name:           "Changelog",
		StyleName:      "TableStyleMedium2",
		ShowRowStripes: &showRowStripes,
	})
	return nil
}

// ---------------------------------------------------------------------------
// Host network events sheet (gateway/domain-controller status transitions —
// the monitoring host's own connectivity, not a device)
// ---------------------------------------------------------------------------

var hostNetworkHeadersHe = []string{"תאריך ושעה", "מקור", "כתובת", "סטטוס קודם", "סטטוס חדש"}

func writeHostNetworkEventsSheet(f *excelize.File, entries []db.HostNetworkHistoryRow, timezone string, st xlsxStyles) error {
	sheet := sheetHostNetwork
	f.NewSheet(sheet)
	setRTL(f, sheet)
	f.SetColWidth(sheet, "A", "A", 20) // timestamp
	f.SetColWidth(sheet, "B", "B", 20) // kind
	f.SetColWidth(sheet, "C", "C", 16) // IP
	f.SetColWidth(sheet, "D", "D", 14) // prev status
	f.SetColWidth(sheet, "E", "E", 14) // new status

	for i, h := range hostNetworkHeadersHe {
		cell := cn(i+1, 1)
		f.SetCellValue(sheet, cell, h)
		f.SetCellStyle(sheet, cell, cell, st.header)
	}
	f.SetPanes(sheet, &excelize.Panes{
		Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft",
	})

	loc, _ := time.LoadLocation(timezone)
	if loc == nil {
		loc = time.UTC
	}

	for r, e := range entries {
		row := r + 2
		kind := "שער ברירת מחדל"
		if e.Kind == "domain" {
			kind = "בקר דומיין"
			if e.DomainName != nil && *e.DomainName != "" {
				kind += " (" + *e.DomainName + ")"
			}
		}

		f.SetCellValue(sheet, cn(1, row), e.OccurredAt.In(loc).Format("02/01/2006 15:04"))
		f.SetCellValue(sheet, cn(2, row), kind)
		f.SetCellValue(sheet, cn(3, row), e.IP)
		f.SetCellValue(sheet, cn(4, row), heStatus(e.OldStatus))
		f.SetCellStyle(sheet, cn(4, row), cn(4, row), snapshotFillFor(e.OldStatus, st))
		f.SetCellValue(sheet, cn(5, row), heStatus(e.NewStatus))
		f.SetCellStyle(sheet, cn(5, row), cn(5, row), snapshotFillFor(e.NewStatus, st))
	}

	lastRow := len(entries) + 1
	if lastRow < 2 {
		lastRow = 2
	}
	lastColName, _ := excelize.ColumnNumberToName(len(hostNetworkHeadersHe))
	showRowStripes := true
	_ = f.AddTable(sheet, &excelize.Table{
		Range:          "A1:" + lastColName + strconv.Itoa(lastRow),
		Name:           "HostNetworkEvents",
		StyleName:      "TableStyleMedium2",
		ShowRowStripes: &showRowStripes,
	})
	return nil
}

// ---------------------------------------------------------------------------
// Glossary sheet (plain-language definitions, no app internals)
// ---------------------------------------------------------------------------

// glossaryColBWidth is the "הסבר" column width, in Excel character units.
// Kept narrow enough that A ("מונח", wide enough for the longest term) + B
// together still fit a normal window without forcing horizontal scroll on
// open; long definitions wrap across multiple rows instead (see
// glossaryRowHeight).
const glossaryColBWidth = 52

// glossaryRowHeight estimates a wrapped-text row height (in points) from the
// definition length, so long entries get enough vertical room to read
// in full without widening the column (which would reintroduce horizontal
// scrolling).
func glossaryRowHeight(text string) float64 {
	const charsPerLine = 50 // approx. chars per line at glossaryColBWidth
	lines := (len([]rune(text)) + charsPerLine - 1) / charsPerLine
	if lines < 1 {
		lines = 1
	}
	h := float64(lines)*15 + 10
	if h < 30 {
		h = 30
	}
	return h
}

func writeGlossarySheet(f *excelize.File, ra *ReportAnalysis, st xlsxStyles) error {
	sheet := sheetGlossary
	f.NewSheet(sheet)
	setRTL(f, sheet)
	f.SetColWidth(sheet, "A", "A", 34) // term — wide enough for the longest entry, e.g. "סטטוס שונה באחד הימים או יותר?", on one line
	f.SetColWidth(sheet, "B", "B", glossaryColBWidth)

	titleStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 13, Color: "1F3864"},
		Alignment: &excelize.Alignment{Horizontal: "right"},
	})
	f.SetCellValue(sheet, "A1", "הסבר מונחים")
	f.SetCellStyle(sheet, "A1", "B1", titleStyle)
	f.MergeCell(sheet, "A1", "B1")
	f.SetRowHeight(sheet, 1, 24)

	f.SetCellValue(sheet, "A2", "מונח")
	f.SetCellStyle(sheet, "A2", "A2", st.header)
	f.SetCellValue(sheet, "B2", "הסבר")
	f.SetCellStyle(sheet, "B2", "B2", st.header)
	f.SetPanes(sheet, &excelize.Panes{
		Freeze: true, YSplit: 2, TopLeftCell: "A3", ActivePane: "bottomLeft",
	})

	sections := [][]string{
		{"זמינות", "החלק מהזמן שבו הכתובת הייתה פעילה והגיבה לבדיקות הניטור, מוצג באחוזים. \"" + heNoData + "\" משמעו שלא נאספו בדיקות בתקופה."},
		{"זמן מנותק", "משך הזמן הכולל שבו הכתובת לא הגיבה לבדיקות."},
		{"תקרית", "רצף זמן רצוף שבו הכתובת לא הייתה פעילה או הייתה לא יציבה."},
		{"השהיה (זמן הלוך-חזור)", "הזמן הממוצע שלקח לכתובת להשיב לבדיקה, במילישניות. נמוך יותר = טוב יותר."},
		{"זמינות מעל 99%?", "האם הזמינות של הכתובת בתקופה הגיעה ליעד הזמינות (99%) ומעלה - כן או לא."},
		{"כתובות זמינות מתחת ליעד", "כתובות שהיו זמינות בחלק מהתקופה (זמינות מעל 0%) אך לא הגיעו ליעד הזמינות של 99% - להבדיל מכתובות שהיו מנותקות לחלוטין לאורך כל התקופה."},
		{"שינוי זמינות מהתקופה הקודמת", "ההפרש בזמינות לעומת התקופה הקודמת באותו אורך (בנקודות אחוז)."},
		{"מגמה מול 30 הימים האחרונים", "משווה את זמינות הכתובת בתקופת הדוח לזמינות שלה-עצמה ב-30 הימים שלפני התקופה, כדי לזהות סטייה מהדפוס הרגיל של הכתובת: השתפר / הורע (שינוי של מעל 5 נקודות אחוז) / תקין (בטווח ±5 נקודות) / בסיס לא מספק (אין מספיק היסטוריה להשוואה). מוצג רק כשאפשרות זו נבחרה ביצירת הדוח."},
		{"תמונת בוקר 08:00", "הסטטוס של כל כתובת בשעה 08:00 בכל יום: פעיל / לא פעיל / לא יציב / " + heNoData + "."},
		{"תמונת ערב 20:00", "הסטטוס של כל כתובת בשעה 20:00 בכל יום: פעיל / לא פעיל / לא יציב / " + heNoData + "."},
		{"סטטוס שונה מאתמול בבוקר / בערב?", "בדוח יומי בלבד: האם הסטטוס בשעת התמונה (08:00 או 20:00) שונה מהסטטוס באותה שעה ביום הקודם - כן, לא, או \"-\" אם אין מספיק נתונים להשוואה."},
		{"סטטוס שונה באחד הימים או יותר?", "בדוח שבועי/חודשי/מותאם: האם הסטטוס בשעת התמונה (08:00 או 20:00) היה שונה בין יום אחד למשנהו במהלך התקופה - כן, לא, או \"-\" אם אין מספיק ימים עם נתונים להשוואה."},
		{"סטטוסים", "פעיל = הגיב כרגיל. לא פעיל = לא הגיב. לא יציב = הגיב לסירוגין."},
		{"לא נפתרה?", "האם התקרית עדיין פתוחה (טרם הסתיימה) בסוף התקופה - כן או לא."},
	}

	gridBorder := []excelize.Border{
		{Type: "top", Color: "D9D9D9", Style: 1},
		{Type: "bottom", Color: "D9D9D9", Style: 1},
		{Type: "left", Color: "D9D9D9", Style: 1},
		{Type: "right", Color: "D9D9D9", Style: 1},
	}
	zebraFill := excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"F2F5FB"}}

	termStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Alignment: &excelize.Alignment{Horizontal: "right"},
		Border:    gridBorder,
	})
	termStyleAlt, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Alignment: &excelize.Alignment{Horizontal: "right"},
		Fill:      zebraFill,
		Border:    gridBorder,
	})
	wrapStyle, _ := f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{WrapText: true, Vertical: "top", Horizontal: "right", ReadingOrder: 2},
		Border:    gridBorder,
	})
	wrapStyleAlt, _ := f.NewStyle(&excelize.Style{
		Alignment: &excelize.Alignment{WrapText: true, Vertical: "top", Horizontal: "right", ReadingOrder: 2},
		Fill:      zebraFill,
		Border:    gridBorder,
	})

	for i, sec := range sections {
		row := i + 3
		termCellStyle, descCellStyle := termStyle, wrapStyle
		if i%2 == 1 {
			termCellStyle, descCellStyle = termStyleAlt, wrapStyleAlt
		}
		f.SetCellValue(sheet, cn(1, row), sec[0])
		f.SetCellStyle(sheet, cn(1, row), cn(1, row), termCellStyle)
		f.SetCellValue(sheet, cn(2, row), sec[1])
		f.SetCellStyle(sheet, cn(2, row), cn(2, row), descCellStyle)
		f.SetRowHeight(sheet, row, glossaryRowHeight(sec[1]))
	}

	lastRow := len(sections) + 2
	if lastRow < 2 {
		lastRow = 2
	}
	_ = f.AutoFilter(sheet, "A2:B"+strconv.Itoa(lastRow), nil)

	return nil
}
