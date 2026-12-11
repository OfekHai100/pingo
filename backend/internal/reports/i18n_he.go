package reports

// Hebrew localisation for the human-facing report renderer (the XLSX workbook).
//
// The canonical analysis (the JSON persisted in report_jobs.analysis for the
// Grafana bridge) keeps every machine value — enum tokens, raw fractions,
// snake_case JSON keys — untouched. Only the downloadable XLSX workbook is
// localised so the people who read it see Hebrew. The matching value builders in
// xlsx.go must stay in the same column order as the *He header slices below.

// ---------------------------------------------------------------------------
// Hebrew display headers — the column header rows for each sheet (and the CSV).
//
// Each slice is the column-order contract for its sheet; the matching value
// builders (deviceHealthRow / deviceHealthCSVRow in xlsx.go/csv.go and the
// inline writers) must stay in the same order. The canonical machine schema is
// the TargetAnalysis JSON struct tags in types.go, which keep the English
// snake_case keys. The sheet names live in the sheet* constants in xlsx.go.
// ---------------------------------------------------------------------------

// deviceHealthHeadersHe — the per-address health table, trimmed to the metrics a
// non-technical reader needs. Order must match deviceHealthRow in xlsx.go.
var deviceHealthHeadersHe = []string{
	"כתובת",
	"קריטי",
	"זמינות %",
	"זמן מנותק",
	"מספר תקריות",
	"השהיה ממוצעת (ms)",
	"זמינות מעל 99%?",
	"שינוי זמינות מהתקופה הקודמת",
	"מגמה מול 30 הימים האחרונים",
}

var incidentHeadersHe = []string{
	"כתובת",
	"התחלה",
	"סיום",
	"משך",
	"סטטוס",
	"לא נפתרה?",
}

var dashPanelHeadersHe = []string{
	"לוח",
	"פאנל",
	"התקן",
	"כתובת",
	"קריטי",
	"מושתק",
	"זמינות %",
}

var changelogHeadersHe = []string{
	"תאריך ושעה",
	"סוג",
	"פעולה",
	"שם",
	"IP",
	"פרטים",
	"משתמש",
}

// snapshotFixedHeadersHe — the leading (non-day) columns of the 08:00 snapshot
// matrix. The day columns are appended dynamically per report.
var snapshotFixedHeadersHe = []string{
	"לוח",
	"פאנל",
	"התקן",
	"כתובת",
}

// ---------------------------------------------------------------------------
// Enum / value translations
// ---------------------------------------------------------------------------

const heNoData = "אין נתונים"

// heBool renders a boolean as Hebrew כן/לא.
func heBool(b bool) string {
	if b {
		return "כן"
	}
	return "לא"
}

// heReportType maps a report-type (granularity) token to its Hebrew label,
// matching the frontend report builder/library labels.
func heReportType(t string) string {
	switch t {
	case TypeDaily:
		return "דוח יומי"
	case TypeWeekly:
		return "דוח שבועי"
	case TypeMonthly:
		return "דוח חודשי"
	case TypeCustom:
		return "דוח מותאם"
	// Legacy tokens (no longer produced by the UI).
	case TypeWeeklyNetworkHealth:
		return "בריאות רשת שבועית"
	case TypeAvailabilitySLA:
		return "דוח זמינות"
	case TypeShiftHandover:
		return "חפיפת משמרת"
	case TypeIncidentSummary:
		return "סיכום תקריות"
	case TypeDeviceEvidence:
		return "ראיות התקן"
	default:
		return t
	}
}

// heOptBool renders an optional boolean (nil = not applicable / insufficient
// data) as Hebrew כן/לא/-. Shared by every "yes/no or unknown" column: the
// availability-target verdict, and the snapshot-sheet status-changed columns.
func heOptBool(v *bool) string {
	if v == nil {
		return "-"
	}
	if *v {
		return "כן"
	}
	return "לא"
}

// hePeriodClass maps a BucketClass to its Hebrew label.
func hePeriodClass(c BucketClass) string {
	switch c {
	case BucketClassFuture:
		return "עתידי"
	case BucketClassInProgress:
		return "בתהליך"
	case BucketClassNoData:
		return "ללא נתונים"
	case BucketClassCollectionGap:
		return "פער איסוף"
	case BucketClassComplete:
		return "הושלם"
	default:
		return string(c)
	}
}

// heStatus maps a device status token to its Hebrew label, matching the app UI.
func heStatus(s string) string {
	switch s {
	case "UP":
		return "פעיל"
	case "DOWN":
		return "לא פעיל"
	case "FLICKERING":
		return "לא יציב"
	case "UNKNOWN":
		return "לא ידוע"
	default:
		return s
	}
}

// heQuality maps a quality token to its Hebrew label, matching the app UI.
func heQuality(q string) string {
	switch q {
	case "GOOD":
		return "טובה"
	case "DEGRADED":
		return "ירודה"
	case "BAD":
		return "גרועה"
	default:
		return q
	}
}

// heBaselineStatus maps a baseline-status token to its Hebrew label.
func heBaselineStatus(s string) string {
	switch s {
	case "NORMAL":
		return "תקין"
	case "IMPROVED":
		return "השתפר"
	case "DEGRADED":
		return "הורע"
	case "INSUFFICIENT_BASELINE":
		return "בסיס לא מספק"
	case "":
		return ""
	default:
		return s
	}
}

// heScopeKind maps a report scope kind token to its Hebrew label.
func heScopeKind(kind string) string {
	switch kind {
	case "dashboard":
		return "לוח בקרה"
	case "panel":
		return "פאנל"
	case "device":
		return "התקן"
	default:
		return "כל הכתובות"
	}
}

// boolPtr returns a pointer to b, for excelize option structs.
func boolPtr(b bool) *bool { return &b }
