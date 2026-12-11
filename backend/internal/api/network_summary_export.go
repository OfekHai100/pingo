package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"

	"pinger/backend/internal/auth"
	"pinger/backend/internal/db"
	"pinger/backend/internal/domain"
)

// ── handler ───────────────────────────────────────────────────────────────────

func networkSummaryExportHandler(store *db.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := auth.GetUserID(c)
		role, _ := c.Get(auth.CtxRole)
		isAdmin := role == "admin"

		from, to, ok := parseSummaryWindow(c)
		if !ok {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid from/to parameters"})
			return
		}

		params := db.NetworkSummaryParams{
			UserID:       userID,
			IsAdmin:      isAdmin,
			From:         from,
			To:           to,
			ExcludeMuted: c.Query("exclude_muted") == "true",
		}

		dbCtx, cancel := dbReadContext(c)
		defer cancel()

		result, err := store.GetNetworkSummary(dbCtx, params)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load network summary"})
			return
		}

		// unfiltered result feeds the device-changes sheet's panel/dashboard
		// lookup, mirroring the on-screen panelContextMap which is built from
		// the unfiltered summary even when on-screen filters are active.
		unfiltered := result
		result = filterNetworkSummary(result, nsFilterParamsFromQuery(c))

		note, _ := store.GetSummaryNote(dbCtx, from, to)
		noteContent := ""
		if note != nil {
			noteContent = note.Content
		}

		deviceChanges, err := store.ListCRUDHistory(dbCtx, userID, isAdmin, "device", "", &from, &to)
		if err != nil {
			deviceChanges = nil
		}

		f := buildSummaryWorkbook(result, noteContent, deviceChanges, unfiltered)
		defer f.Close()

		filename := fmt.Sprintf("network-summary-%s.xlsx", from.Format("2006-01-02"))
		c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
		_ = f.Write(c.Writer)
	}
}

// ── filters (mirrors the on-screen filteredSummary computed) ──────────────────

// nsFilterParams mirrors the on-screen filters object in NetworkSummary.vue /
// WeekendSummary.vue, so the exported workbook reflects exactly what the user
// was looking at when they clicked "Excel" rather than the full window.
type nsFilterParams struct {
	Search             string
	Dashboards         map[string]bool
	Panels             map[string]bool
	Transitions        map[string]bool
	QualityTransitions map[string]bool
	CriticalOnly       bool
}

func parseCSVSet(raw string) map[string]bool {
	if raw == "" {
		return nil
	}
	set := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			set[part] = true
		}
	}
	return set
}

func nsFilterParamsFromQuery(c *gin.Context) nsFilterParams {
	return nsFilterParams{
		Search:             strings.ToLower(strings.TrimSpace(c.Query("search"))),
		Dashboards:         parseCSVSet(c.Query("dashboards")),
		Panels:             parseCSVSet(c.Query("panels")),
		Transitions:        parseCSVSet(c.Query("transitions")),
		QualityTransitions: parseCSVSet(c.Query("quality_transitions")),
		CriticalOnly:       c.Query("critical_only") == "true",
	}
}

// filterNetworkSummary prunes result's dashboard→panel→device→change tree
// and recomputes the summary counts, mirroring filteredSummary in
// NetworkSummary.vue field-for-field (including the GOOD default for blank
// quality values and dedup-by-device+timestamp for the recomputed counts).
func filterNetworkSummary(result *db.NetworkSummaryResult, f nsFilterParams) *db.NetworkSummaryResult {
	noSearch := f.Search == ""
	noDash := len(f.Dashboards) == 0
	noPanel := len(f.Panels) == 0
	noTrans := len(f.Transitions) == 0
	noQTrans := len(f.QualityTransitions) == 0
	noCritical := !f.CriticalOnly

	if noSearch && noDash && noPanel && noTrans && noQTrans && noCritical {
		return result
	}

	type seenKey struct {
		id int64
		ts time.Time
	}
	seen := map[seenKey]bool{}
	devDown := map[int64]bool{}
	devFlick := map[int64]bool{}
	devRecov := map[int64]bool{}
	devCrit := map[int64]bool{}

	// Host-network events (gateway/DC) aren't devices, so none of the
	// device-oriented filters below (search/dashboard/panel/critical) apply
	// to them — always carry them through unfiltered, same as From/To.
	filtered := &db.NetworkSummaryResult{From: result.From, To: result.To, HostNetworkEvents: result.HostNetworkEvents}

	for _, dash := range result.Dashboards {
		if !noDash && !f.Dashboards[dash.Name] {
			continue
		}
		var fPanels []db.PanelSummary
		for _, panel := range dash.Panels {
			if !noPanel && !f.Panels[panel.Name] {
				continue
			}
			var fDevices []db.DeviceSummary
			for _, device := range panel.Devices {
				if !noCritical && !device.IsCritical {
					continue
				}
				if !noSearch &&
					!strings.Contains(strings.ToLower(device.Name), f.Search) &&
					!strings.Contains(strings.ToLower(device.IP), f.Search) &&
					!strings.Contains(strings.ToLower(panel.Name), f.Search) &&
					!strings.Contains(strings.ToLower(dash.Name), f.Search) {
					continue
				}
				var changes []db.StatusChangeEntry
				for _, ch := range device.Changes {
					if !noTrans && !f.Transitions[ch.PreviousStatus+"→"+ch.NewStatus] {
						continue
					}
					pq, nq := ch.PreviousQuality, ch.NewQuality
					if pq == "" {
						pq = "GOOD"
					}
					if nq == "" {
						nq = "GOOD"
					}
					if !noQTrans && !f.QualityTransitions[pq+"→"+nq] {
						continue
					}
					changes = append(changes, ch)
				}
				if len(changes) == 0 {
					continue
				}
				for _, ch := range changes {
					key := seenKey{device.ID, ch.Timestamp}
					if seen[key] {
						continue
					}
					seen[key] = true
					switch ch.NewStatus {
					case "DOWN":
						devDown[device.ID] = true
					case "FLICKERING":
						devFlick[device.ID] = true
					case "UP":
						if ch.PreviousStatus != "UP" && ch.PreviousStatus != "" {
							devRecov[device.ID] = true
						}
					}
				}
				if device.IsCritical {
					devCrit[device.ID] = true
				}
				fDevices = append(fDevices, db.DeviceSummary{
					ID: device.ID, Name: device.Name, IP: device.IP,
					IsCritical: device.IsCritical, Changes: changes,
				})
			}
			if len(fDevices) > 0 {
				fPanels = append(fPanels, db.PanelSummary{ID: panel.ID, Name: panel.Name, Devices: fDevices})
			}
		}
		if len(fPanels) > 0 {
			filtered.Dashboards = append(filtered.Dashboards, db.DashboardSummary{ID: dash.ID, Name: dash.Name, Panels: fPanels})
		}
	}

	filtered.TotalChanges = len(seen)
	filtered.DevicesDown = len(devDown)
	filtered.DevicesFlickering = len(devFlick)
	filtered.DevicesRecovered = len(devRecov)
	filtered.CriticalAffected = len(devCrit)
	return filtered
}

// ── workbook ──────────────────────────────────────────────────────────────────

func buildSummaryWorkbook(result *db.NetworkSummaryResult, note string, deviceChanges []domain.LogEntry, unfiltered *db.NetworkSummaryResult) *excelize.File {
	f := excelize.NewFile()
	// Sheet1 (default) becomes the analysis summary; events go on a second
	// sheet; device configuration changes (create/delete/rename/IP/mute/
	// critical) go on a third — mirrors the "שינויי התקנים בתקופה" section
	// shown on screen, which the export previously omitted entirely.
	f.SetSheetName("Sheet1", "סיכום")
	f.NewSheet("אירועים")
	f.NewSheet("שינויי תצורה")

	data := analyzeSummary(result)
	writeSummarySheet(f, "סיכום", result, data, note)
	writeEventsSheet(f, "אירועים", result)
	writeDeviceChangesSheet(f, "שינויי תצורה", deviceChanges, unfiltered)
	return f
}

// ── summary sheet (mirrors the description card) ──────────────────────────────

type xlBullet struct {
	Text  string
	Color string // "red" | "yellow" | "green" | "orange" | ""
}

type nsSummaryData struct {
	OverviewText     string
	StatusItems      []xlBullet
	OutcomeItems     []xlBullet
	QualityItems     []xlBullet
	ExceptionalItems []xlBullet
	Verdict          string
	VerdictColor     string
}

func writeSummarySheet(f *excelize.File, sheet string, result *db.NetworkSummaryResult, data nsSummaryData, note string) {
	rtl := true
	f.SetSheetView(sheet, 0, &excelize.ViewOptions{RightToLeft: &rtl})

	// All styles are set on individual cells — no merge is used, which avoids
	// the merge+style interaction issues in excelize.
	titleStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 14, Color: "#FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#1F3864"}},
		Alignment: &excelize.Alignment{Horizontal: "right", Vertical: "center", WrapText: false},
	})
	secHdrStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11, Color: "#FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#4472C4"}},
		Alignment: &excelize.Alignment{Horizontal: "right", WrapText: false},
	})
	labelStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11},
		Alignment: &excelize.Alignment{Horizontal: "right"},
	})
	valStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 11},
		Alignment: &excelize.Alignment{Horizontal: "left"},
	})
	redStyle, _    := f.NewStyle(&excelize.Style{Font: &excelize.Font{Color: "#C00000", Size: 11}, Alignment: &excelize.Alignment{Horizontal: "right", WrapText: true}})
	yellowStyle, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Color: "#7F6000", Size: 11}, Alignment: &excelize.Alignment{Horizontal: "right", WrapText: true}})
	greenStyle, _  := f.NewStyle(&excelize.Style{Font: &excelize.Font{Color: "#375623", Size: 11}, Alignment: &excelize.Alignment{Horizontal: "right", WrapText: true}})
	orangeStyle, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Color: "#7F3F00", Size: 11}, Alignment: &excelize.Alignment{Horizontal: "right", WrapText: true}})
	normalStyle, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Size: 11}, Alignment: &excelize.Alignment{Horizontal: "right", WrapText: true}})

	pickStyle := func(color string) int {
		switch color {
		case "red":    return redStyle
		case "yellow": return yellowStyle
		case "green":  return greenStyle
		case "orange": return orangeStyle
		default:       return normalStyle
		}
	}

	// write sets a value and style on a single cell in column A.
	// The RLM (U+200F) prefix forces the bidi algorithm to treat the string
	// as RTL from the start, so leading digits don't break the layout.
	const rlm = "‏"
	write := func(row int, text string, style int) {
		cell := xln(1, row)
		f.SetCellValue(sheet, cell, rlm+text)
		f.SetCellStyle(sheet, cell, cell, style)
	}

	loc := time.Local
	row := 1

	// Determine day/night label matching the web page: the shift page only
	// calls a window "יום"/"לילה" when it's an exact 12h 09:00↔21:00 window;
	// any other window (a custom range, or a multi-day weekend window) gets
	// no day/night suffix, since guessing from the start hour alone would
	// mislabel e.g. a 3-day weekend export as "יום" just because it starts
	// at 12:30.
	fromT := result.From.In(loc)
	toT := result.To.In(loc)
	fromHM, toHM := fromT.Format("15:04"), toT.Format("15:04")
	isTwelveHours := toT.Sub(fromT) == 12*time.Hour
	title := "סיכום רשת"
	switch {
	case isTwelveHours && fromHM == "09:00" && toHM == "21:00":
		title += " - יום ☀️"
	case isTwelveHours && fromHM == "21:00" && toHM == "09:00":
		title += " - לילה 🌙"
	}

	// Title
	write(row, title, titleStyle)
	f.SetRowHeight(sheet, row, 28)
	row++

	// Window label (mirrors the subtitle under the page title)
	windowLabel := fmt.Sprintf("%s %s ← %s %s",
		result.From.In(loc).Format("02/01"),
		result.From.In(loc).Format("15:04"),
		result.To.In(loc).Format("02/01"),
		result.To.In(loc).Format("15:04"),
	)
	write(row, windowLabel, normalStyle)
	row++
	row++ // blank

	// Verdict
	write(row, "פסיקה: "+data.Verdict, pickStyle(data.VerdictColor))
	row++
	row++ // blank

	// Overview
	write(row, data.OverviewText, normalStyle)
	row++
	row++ // blank

	// Counts section
	write(row, "נתוני תקופה", secHdrStyle)
	row++
	for _, cr := range []struct {
		label string
		val   int
		color string
	}{
		{`סה"כ שינויי סטטוס`, result.TotalChanges, ""},
		{"התקנים שנפלו", result.DevicesDown, "red"},
		{"התקנים לא יציבים", result.DevicesFlickering, "yellow"},
		{"התקנים שהתאוששו", result.DevicesRecovered, "green"},
		{"קריטיים שהושפעו", result.CriticalAffected, "orange"},
	} {
		cell1, cell2 := xln(1, row), xln(2, row)
		f.SetCellValue(sheet, cell1, cr.label)
		f.SetCellStyle(sheet, cell1, cell1, labelStyle)
		f.SetCellValue(sheet, cell2, cr.val)
		vs := valStyle
		if cr.color != "" {
			vs = pickStyle(cr.color)
		}
		f.SetCellStyle(sheet, cell2, cell2, vs)
		row++
	}
	row++ // blank

	// Bullet sections
	type bulletSection struct {
		title string
		items []xlBullet
	}
	secs := []bulletSection{{"מצב התקנים", data.StatusItems}}
	if len(data.OutcomeItems) > 0 {
		secs = append(secs, bulletSection{"מאזן תקופה", data.OutcomeItems})
	}
	if len(data.QualityItems) > 0 {
		secs = append(secs, bulletSection{"איכות", data.QualityItems})
	}
	if len(data.ExceptionalItems) > 0 {
		secs = append(secs, bulletSection{"ממצאים חריגים", data.ExceptionalItems})
	}

	for _, sec := range secs {
		write(row, sec.title, secHdrStyle)
		row++
		for _, item := range sec.items {
			parts := strings.Split(item.Text, "\n")
			for i, part := range parts {
				text := part
				if i > 0 {
					text = "    " + part // indent continuation lines
				}
				write(row, text, pickStyle(item.Color))
				row++
			}
		}
		row++ // blank between sections
	}

	// Notes section (only rendered when a note exists)
	if strings.TrimSpace(note) != "" {
		write(row, "הערות", secHdrStyle)
		row++
		for _, line := range strings.Split(note, "\n") {
			write(row, line, normalStyle)
			row++
		}
	}

	f.SetColWidth(sheet, "A", "A", 72)
	f.SetColWidth(sheet, "B", "B", 12)
}

// ── events sheet (hierarchical: dashboard → panel → device → changes) ────────

func writeEventsSheet(f *excelize.File, sheet string, result *db.NetworkSummaryResult) {
	rtl := true
	f.SetSheetView(sheet, 0, &excelize.ViewOptions{RightToLeft: &rtl})
	const rlm = "‏"
	loc := time.Local

	// ── styles ───────────────────────────────────────────────────────────────
	dbStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 13, Color: "#FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#1F3864"}},
		Alignment: &excelize.Alignment{Horizontal: "right", Vertical: "center"},
	})
	panelStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11, Color: "#FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#4B2E7E"}},
		Alignment: &excelize.Alignment{Horizontal: "right", Vertical: "center"},
	})
	deviceStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 11},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#D9D9D9"}},
		Alignment: &excelize.Alignment{Horizontal: "right"},
	})
	deviceMetaStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 10},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#D9D9D9"}},
		Alignment: &excelize.Alignment{Horizontal: "right"},
	})
	critStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 10, Color: "#7F3F00"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#D9D9D9"}},
		Alignment: &excelize.Alignment{Horizontal: "right"},
	})
	downStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 10, Color: "#C00000"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#FFCCCC"}},
		Alignment: &excelize.Alignment{Horizontal: "right"},
	})
	flickStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 10, Color: "#7F6000"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#FFF5CC"}},
		Alignment: &excelize.Alignment{Horizontal: "right"},
	})
	upStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 10, Color: "#375623"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#CCFFCC"}},
		Alignment: &excelize.Alignment{Horizontal: "right"},
	})
	arrowStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 10},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#FFFFFF"}},
		Alignment: &excelize.Alignment{Horizontal: "center"},
	})

	changeStyle := func(newStatus string) (int, int) {
		switch newStatus {
		case "DOWN":       return downStyle, downStyle
		case "FLICKERING": return flickStyle, flickStyle
		case "UP":         return upStyle, upStyle
		default:           return 0, 0
		}
	}

	// ── column layout ─────────────────────────────────────────────────────────
	// A: level label / timestamp   B: IP / delta
	// C: prev status               D: prev quality
	// E: ←                        F: new status   G: new quality
	setRow := func(row, style int, vals ...interface{}) {
		for col, v := range vals {
			cell := xln(col+1, row)
			if v == nil {
				continue
			}
			f.SetCellValue(sheet, cell, v)
			if style != 0 {
				f.SetCellStyle(sheet, cell, cell, style)
			}
		}
	}

	row := 1
	for _, dash := range result.Dashboards {
		// Dashboard header — spans cols A–G with same style
		label := rlm + "לוח בקרה: " + dash.Name
		for col := 1; col <= 7; col++ {
			cell := xln(col, row)
			if col == 1 {
				f.SetCellValue(sheet, cell, label)
			}
			f.SetCellStyle(sheet, cell, cell, dbStyle)
		}
		f.SetRowHeight(sheet, row, 20)
		row++

		for _, panel := range dash.Panels {
			// Panel header
			plabel := rlm + "  פאנל: " + panel.Name
			for col := 1; col <= 7; col++ {
				cell := xln(col, row)
				if col == 1 {
					f.SetCellValue(sheet, cell, plabel)
				}
				f.SetCellStyle(sheet, cell, cell, panelStyle)
			}
			f.SetRowHeight(sheet, row, 18)
			row++

			for _, device := range panel.Devices {
				// Device row
				critLabel := ""
				if device.IsCritical {
					critLabel = "★ קריטי"
				}
				setRow(row, deviceStyle,
					rlm+"    "+device.Name)
				f.SetCellValue(sheet, xln(2, row), device.IP)
				f.SetCellStyle(sheet, xln(2, row), xln(2, row), deviceMetaStyle)
				f.SetCellValue(sheet, xln(3, row), fmt.Sprintf("%d שינויים", len(device.Changes)))
				f.SetCellStyle(sheet, xln(3, row), xln(3, row), deviceMetaStyle)
				if critLabel != "" {
					f.SetCellValue(sheet, xln(4, row), critLabel)
					f.SetCellStyle(sheet, xln(4, row), xln(4, row), critStyle)
				} else {
					f.SetCellStyle(sheet, xln(4, row), xln(4, row), deviceMetaStyle)
				}
				// fill remaining cols with device bg
				for col := 5; col <= 7; col++ {
					f.SetCellStyle(sheet, xln(col, row), xln(col, row), deviceMetaStyle)
				}
				f.SetRowHeight(sheet, row, 16)
				row++

				// Change rows
				for i, ch := range device.Changes {
					ts := ch.Timestamp.In(loc).Format("      02/01 15:04:05")
					delta := ""
					if i > 0 {
						delta = "כעבור " + nsDeltaStr(device.Changes[i-1].Timestamp, ch.Timestamp)
					}
					mainSt, altSt := changeStyle(ch.NewStatus)
					_ = altSt

					f.SetCellValue(sheet, xln(1, row), rlm+ts)
					f.SetCellStyle(sheet, xln(1, row), xln(1, row), mainSt)
					f.SetCellValue(sheet, xln(2, row), delta)
					f.SetCellStyle(sheet, xln(2, row), xln(2, row), mainSt)
					f.SetCellValue(sheet, xln(3, row), xlStatus(ch.PreviousStatus))
					f.SetCellStyle(sheet, xln(3, row), xln(3, row), mainSt)
					f.SetCellValue(sheet, xln(4, row), xlQualityForChange(ch.PreviousQuality, ch.PreviousStatus))
					f.SetCellStyle(sheet, xln(4, row), xln(4, row), mainSt)
					f.SetCellValue(sheet, xln(5, row), "←")
					f.SetCellStyle(sheet, xln(5, row), xln(5, row), arrowStyle)
					f.SetCellValue(sheet, xln(6, row), xlStatus(ch.NewStatus))
					f.SetCellStyle(sheet, xln(6, row), xln(6, row), mainSt)
					f.SetCellValue(sheet, xln(7, row), xlQualityForChange(ch.NewQuality, ch.NewStatus))
					f.SetCellStyle(sheet, xln(7, row), xln(7, row), mainSt)
					row++
				}
			}
		}
		row++ // blank row between dashboards
	}

	// ── host-network events (gateway/DC — the monitoring host's own
	// connectivity, not a device) ──────────────────────────────────────────
	if len(result.HostNetworkEvents) > 0 {
		label := rlm + "אירועי שער ברירת מחדל ודומיין (חיבור השרת המנטר עצמו)"
		for col := 1; col <= 7; col++ {
			cell := xln(col, row)
			if col == 1 {
				f.SetCellValue(sheet, cell, label)
			}
			f.SetCellStyle(sheet, cell, cell, dbStyle)
		}
		f.SetRowHeight(sheet, row, 20)
		row++

		for _, ev := range result.HostNetworkEvents {
			kindLabel := "שער ברירת מחדל"
			if ev.Kind == "domain" {
				kindLabel = "בקר דומיין"
				if ev.DomainName != nil && *ev.DomainName != "" {
					kindLabel += " (" + *ev.DomainName + ")"
				}
			}
			ts := ev.OccurredAt.In(loc).Format("      02/01 15:04:05")
			mainSt, _ := changeStyle(ev.NewStatus)

			f.SetCellValue(sheet, xln(1, row), rlm+ts)
			f.SetCellStyle(sheet, xln(1, row), xln(1, row), mainSt)
			f.SetCellValue(sheet, xln(2, row), kindLabel+" - "+ev.IP)
			f.SetCellStyle(sheet, xln(2, row), xln(2, row), mainSt)
			f.SetCellValue(sheet, xln(3, row), xlStatus(ev.OldStatus))
			f.SetCellStyle(sheet, xln(3, row), xln(3, row), mainSt)
			f.SetCellStyle(sheet, xln(4, row), xln(4, row), mainSt)
			f.SetCellValue(sheet, xln(5, row), "←")
			f.SetCellStyle(sheet, xln(5, row), xln(5, row), arrowStyle)
			f.SetCellValue(sheet, xln(6, row), xlStatus(ev.NewStatus))
			f.SetCellStyle(sheet, xln(6, row), xln(6, row), mainSt)
			f.SetCellStyle(sheet, xln(7, row), xln(7, row), mainSt)
			row++
		}
		row++
	}

	for i, w := range []float64{34, 18, 14, 14, 4, 14, 14} {
		col, _ := excelize.ColumnNumberToName(i + 1)
		f.SetColWidth(sheet, col, col, w)
	}
}

// ── device changes sheet (mirrors the on-screen "שינויי התקנים בתקופה") ───────

type nsDeviceChangeEntry struct {
	Name, IP, From, To        string
	Muted, Critical           bool
	PanelName, DashboardName  string
	When                      time.Time
	By                        string
}

type nsDeviceChangeSections struct {
	Created, Deleted, Renamed, IPChanged, MuteToggled, CriticalToggled []nsDeviceChangeEntry
}

func nsAsString(v interface{}) string {
	s, _ := v.(string)
	return s
}

func nsAsBool(v interface{}) (bool, bool) {
	b, ok := v.(bool)
	return b, ok
}

func nsAsPanelID(v interface{}) (int64, bool) {
	switch t := v.(type) {
	case float64:
		return int64(t), true
	case int64:
		return t, true
	}
	return 0, false
}

func nsFirstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// buildDeviceChangeSections mirrors deviceChangeSections in NetworkSummary.vue:
// device create/delete/rename/IP-change/mute-toggle/critical-toggle events
// derived from the same 'logs' entity_type='device' audit rows the on-screen
// section reads via GET /logs/history.
func buildDeviceChangeSections(entries []domain.LogEntry, panelLoc map[int64][2]string) nsDeviceChangeSections {
	var sec nsDeviceChangeSections
	loc := func(v interface{}) (string, string) {
		id, ok := nsAsPanelID(v)
		if !ok {
			return "", ""
		}
		l, ok := panelLoc[id]
		if !ok {
			return "", ""
		}
		return l[0], l[1]
	}

	for _, e := range entries {
		prev, _ := e.PreviousValue.(map[string]interface{})
		next, _ := e.NewValue.(map[string]interface{})
		by := "?"
		if e.PerformedBy != nil && *e.PerformedBy != "" {
			by = *e.PerformedBy
		}

		switch e.ActionType {
		case "create":
			panelName, dashName := loc(next["panel_id"])
			sec.Created = append(sec.Created, nsDeviceChangeEntry{
				Name: nsAsString(next["name"]), IP: nsAsString(next["ip"]),
				PanelName: panelName, DashboardName: dashName, When: e.Timestamp, By: by,
			})
		case "delete":
			panelName, dashName := loc(prev["panel_id"])
			sec.Deleted = append(sec.Deleted, nsDeviceChangeEntry{
				Name: nsAsString(prev["name"]), IP: nsAsString(prev["ip"]),
				PanelName: panelName, DashboardName: dashName, When: e.Timestamp, By: by,
			})
		case "update":
			pid := next["panel_id"]
			if pid == nil {
				pid = prev["panel_id"]
			}
			panelName, dashName := loc(pid)
			pn, nn := nsAsString(prev["name"]), nsAsString(next["name"])

			if prev["name"] != nil && next["name"] != nil && pn != nn {
				sec.Renamed = append(sec.Renamed, nsDeviceChangeEntry{
					From: pn, To: nn, IP: nsFirstNonEmpty(nsAsString(next["ip"]), nsAsString(prev["ip"])),
					PanelName: panelName, DashboardName: dashName, When: e.Timestamp, By: by,
				})
			}
			pip, nip := nsAsString(prev["ip"]), nsAsString(next["ip"])
			if prev["ip"] != nil && next["ip"] != nil && pip != nip {
				sec.IPChanged = append(sec.IPChanged, nsDeviceChangeEntry{
					Name: nsFirstNonEmpty(nn, pn), From: pip, To: nip,
					PanelName: panelName, DashboardName: dashName, When: e.Timestamp, By: by,
				})
			}
			if pm, ok1 := nsAsBool(prev["notifications_muted"]); ok1 {
				if nm, ok2 := nsAsBool(next["notifications_muted"]); ok2 && pm != nm {
					sec.MuteToggled = append(sec.MuteToggled, nsDeviceChangeEntry{
						Name: nsFirstNonEmpty(nn, pn), Muted: nm,
						PanelName: panelName, DashboardName: dashName, When: e.Timestamp, By: by,
					})
				}
			}
			if pc, ok1 := nsAsBool(prev["is_critical"]); ok1 {
				if nc, ok2 := nsAsBool(next["is_critical"]); ok2 && pc != nc {
					sec.CriticalToggled = append(sec.CriticalToggled, nsDeviceChangeEntry{
						Name: nsFirstNonEmpty(nn, pn), Critical: nc,
						PanelName: panelName, DashboardName: dashName, When: e.Timestamp, By: by,
					})
				}
			}
		}
	}
	return sec
}

// writeDeviceChangesSheet renders the six device-configuration-change
// groupings shown on screen under "שינויי התקנים בתקופה" — previously the
// export omitted this section entirely.
func writeDeviceChangesSheet(f *excelize.File, sheet string, entries []domain.LogEntry, unfiltered *db.NetworkSummaryResult) {
	rtl := true
	f.SetSheetView(sheet, 0, &excelize.ViewOptions{RightToLeft: &rtl})
	const rlm = "‏"
	loc := time.Local

	panelLoc := map[int64][2]string{}
	if unfiltered != nil {
		for _, dash := range unfiltered.Dashboards {
			for _, panel := range dash.Panels {
				panelLoc[panel.ID] = [2]string{panel.Name, dash.Name}
			}
		}
	}
	sections := buildDeviceChangeSections(entries, panelLoc)

	hdrStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Size: 12, Color: "#FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"#4472C4"}},
		Alignment: &excelize.Alignment{Horizontal: "right", Vertical: "center"},
	})
	rowStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 11},
		Alignment: &excelize.Alignment{Horizontal: "right"},
	})
	metaStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Size: 10, Color: "#5B6577"},
		Alignment: &excelize.Alignment{Horizontal: "right"},
	})

	write := func(row, col int, text string, style int) {
		cell := xln(col, row)
		f.SetCellValue(sheet, cell, rlm+text)
		if style != 0 {
			f.SetCellStyle(sheet, cell, cell, style)
		}
	}

	row := 1
	group := func(title string, count int, renderRows func(startRow int) int) {
		if count == 0 {
			return
		}
		write(row, 1, fmt.Sprintf("%s (%d)", title, count), hdrStyle)
		for col := 2; col <= 2; col++ {
			f.SetCellStyle(sheet, xln(col, row), xln(col, row), hdrStyle)
		}
		row++
		row = renderRows(row)
		row++ // blank
	}

	locSuffix := func(e nsDeviceChangeEntry) string {
		if e.PanelName == "" {
			return ""
		}
		return fmt.Sprintf(" - %s · %s", e.PanelName, e.DashboardName)
	}
	meta := func(e nsDeviceChangeEntry) string {
		return fmt.Sprintf("%s · %s", e.When.In(loc).Format("02/01 15:04:05"), e.By)
	}

	group("התקנים שנוספו", len(sections.Created), func(r int) int {
		for _, e := range sections.Created {
			write(r, 1, fmt.Sprintf("+ %s (%s)%s", e.Name, e.IP, locSuffix(e)), rowStyle)
			write(r, 2, meta(e), metaStyle)
			r++
		}
		return r
	})
	group("התקנים שהוסרו", len(sections.Deleted), func(r int) int {
		for _, e := range sections.Deleted {
			write(r, 1, fmt.Sprintf("− %s (%s)%s", e.Name, e.IP, locSuffix(e)), rowStyle)
			write(r, 2, meta(e), metaStyle)
			r++
		}
		return r
	})
	group("שינוי שם", len(sections.Renamed), func(r int) int {
		for _, e := range sections.Renamed {
			write(r, 1, fmt.Sprintf("%s ← %s%s", e.From, e.To, locSuffix(e)), rowStyle)
			write(r, 2, meta(e), metaStyle)
			r++
		}
		return r
	})
	group("שינוי כתובת IP", len(sections.IPChanged), func(r int) int {
		for _, e := range sections.IPChanged {
			write(r, 1, fmt.Sprintf("%s: %s ← %s%s", e.Name, e.From, e.To, locSuffix(e)), rowStyle)
			write(r, 2, meta(e), metaStyle)
			r++
		}
		return r
	})
	group("שינוי השתקה", len(sections.MuteToggled), func(r int) int {
		for _, e := range sections.MuteToggled {
			state := "בוטלה השתקה"
			if e.Muted {
				state = "הושתק"
			}
			write(r, 1, fmt.Sprintf("%s - %s%s", e.Name, state, locSuffix(e)), rowStyle)
			write(r, 2, meta(e), metaStyle)
			r++
		}
		return r
	})
	group("שינוי סיווג קריטי", len(sections.CriticalToggled), func(r int) int {
		for _, e := range sections.CriticalToggled {
			state := "הוסר מקריטי"
			if e.Critical {
				state = "סומן כקריטי"
			}
			write(r, 1, fmt.Sprintf("%s - %s%s", e.Name, state, locSuffix(e)), rowStyle)
			write(r, 2, meta(e), metaStyle)
			r++
		}
		return r
	})

	total := len(sections.Created) + len(sections.Deleted) + len(sections.Renamed) +
		len(sections.IPChanged) + len(sections.MuteToggled) + len(sections.CriticalToggled)
	if total == 0 {
		write(1, 1, "לא נרשמו שינויי תצורת התקנים בתקופה זו.", rowStyle)
	}

	f.SetColWidth(sheet, "A", "A", 70)
	f.SetColWidth(sheet, "B", "B", 26)
}

// nsDeltaStr formats the duration between two timestamps in Hebrew.
func nsDeltaStr(prev, curr time.Time) string {
	sec := int(curr.Sub(prev).Round(time.Second).Seconds())
	if sec < 0 { sec = -sec }
	plural := func(n int, one, many string) string {
		if n == 1 { return fmt.Sprintf("%d %s", n, one) }
		return fmt.Sprintf("%d %s", n, many)
	}
	if sec < 60 { return plural(sec, "שנייה", "שניות") }
	m, rs := sec/60, sec%60
	if m < 60 {
		if rs > 0 { return plural(m, "דקה", "דקות") + " ו-" + plural(rs, "שנייה", "שניות") }
		return plural(m, "דקה", "דקות")
	}
	h, rm := m/60, m%60
	if h < 24 {
		if rm > 0 { return plural(h, "שעה", "שעות") + " ו-" + plural(rm, "דקה", "דקות") }
		return plural(h, "שעה", "שעות")
	}
	d, rh := h/24, h%24
	if rh > 0 { return plural(d, "יום", "ימים") + " ו-" + plural(rh, "שעה", "שעות") }
	return plural(d, "יום", "ימים")
}

// ── analysis (mirrors Vue summaryParagraph computed) ─────────────────────────

type nsDevStats struct {
	Name              string
	IP                string
	IsCritical        bool
	WentDown          bool
	WentFlickering    bool
	Recovered         bool
	LastStatus        string
	ChangeCount       int
	DownCount         int
	BadQualityWhileUp bool
	InitialStatus     string
	FinalStatus       string
	InitialQuality    string
	FinalQuality      string
	WentBad           bool
	WentDegraded      bool
	QualityRecovered  bool
	LastQuality       string
	EarliestTs        time.Time
	LatestTs          time.Time
	seenTs            map[time.Time]bool
}

// nsCorrelationWindow mirrors sched.correlationWindow (backend/internal/sched/correlation.go)
// — keep in sync if that constant changes. Transitions that share a traceroute
// hop within this window of each other are treated as one correlated-outage
// cluster, the same grouping rule the live correlated_outage notification uses.
const nsCorrelationWindow = 90 * time.Second

// nsCorrelatedEntry is one UP→DOWN/FLICKERING transition with a resolved
// last-reachable-before-failure hop, collected for cross-device clustering.
type nsCorrelatedEntry struct {
	hop        string
	deviceName string
	ts         time.Time
}

func analyzeSummary(result *db.NetworkSummaryResult) nsSummaryData {
	devMap := map[string]*nsDevStats{}
	affectedDashboards := map[string]bool{}
	affectedPanels := map[string]bool{}
	var firstTs, lastTs time.Time
	var downTimes []time.Time
	var correlated []nsCorrelatedEntry

	for _, dash := range result.Dashboards {
		for _, panel := range dash.Panels {
			for _, device := range panel.Devices {
				key := device.IP
				if _, ok := devMap[key]; !ok {
					devMap[key] = &nsDevStats{
						Name:       device.Name,
						IP:         device.IP,
						IsCritical: device.IsCritical,
						seenTs:     map[time.Time]bool{},
					}
				}
				d := devMap[key]
				if device.IsCritical {
					d.IsCritical = true
				}
				for _, ch := range device.Changes {
					if d.seenTs[ch.Timestamp] {
						continue
					}
					d.seenTs[ch.Timestamp] = true
					t := ch.Timestamp
					if firstTs.IsZero() || t.Before(firstTs) { firstTs = t }
					if lastTs.IsZero() || t.After(lastTs)    { lastTs = t }
					affectedDashboards[dash.Name] = true
					affectedPanels[dash.Name+"\x00"+panel.Name] = true
					d.ChangeCount++
					if ch.NewStatus == "DOWN" { d.WentDown = true; d.DownCount++; downTimes = append(downTimes, t) }
					if ch.NewStatus == "FLICKERING" { d.WentFlickering = true }
					if ch.PreviousStatus == "UP" && (ch.NewStatus == "DOWN" || ch.NewStatus == "FLICKERING") && ch.OneBeforeHop != "" {
						correlated = append(correlated, nsCorrelatedEntry{hop: ch.OneBeforeHop, deviceName: device.Name, ts: t})
					}
					if ch.NewStatus == "UP" && (ch.PreviousStatus == "DOWN" || ch.PreviousStatus == "FLICKERING") { d.Recovered = true }
					if ch.NewStatus == "UP" && ch.NewQuality == "BAD" { d.BadQualityWhileUp = true }
					d.LastStatus = ch.NewStatus
					if d.EarliestTs.IsZero() || t.Before(d.EarliestTs) {
						d.EarliestTs = t; d.InitialStatus = ch.PreviousStatus; d.InitialQuality = ch.PreviousQuality
					}
					if d.LatestTs.IsZero() || t.After(d.LatestTs) {
						d.LatestTs = t; d.FinalStatus = ch.NewStatus; d.FinalQuality = ch.NewQuality
					}
					pq, nq := ch.PreviousQuality, ch.NewQuality
					if nq == "BAD" && pq != "BAD"                         { d.WentBad = true }
					if nq == "DEGRADED" && pq == "GOOD"                   { d.WentDegraded = true }
					if nq == "GOOD" && (pq == "BAD" || pq == "DEGRADED")  { d.QualityRecovered = true }
					if nq != "" && nq != pq                               { d.LastQuality = nq }
				}
			}
		}
	}

	// Cascade detection: find busiest 5-min window with ≥ 3 DOWN events
	sort.Slice(downTimes, func(i, j int) bool { return downTimes[i].Before(downTimes[j]) })
	var cascadeCount int
	var cascadeTime time.Time
	for i := range downTimes {
		cnt := 1
		for j := i + 1; j < len(downTimes); j++ {
			if downTimes[j].Sub(downTimes[i]) <= 5*time.Minute { cnt++ } else { break }
		}
		if cnt > cascadeCount { cascadeCount = cnt; cascadeTime = downTimes[i] }
	}

	// Correlated-outage detection: cluster UP→DOWN/FLICKERING transitions that
	// share a hop within nsCorrelationWindow of each other (same rule the live
	// correlated_outage notification uses), then keep clusters with ≥ 2
	// distinct devices.
	sort.Slice(correlated, func(i, j int) bool {
		if correlated[i].hop != correlated[j].hop { return correlated[i].hop < correlated[j].hop }
		return correlated[i].ts.Before(correlated[j].ts)
	})
	var correlatedGroups [][]nsCorrelatedEntry
	for i := 0; i < len(correlated); {
		j := i + 1
		for j < len(correlated) && correlated[j].hop == correlated[i].hop && correlated[j].ts.Sub(correlated[j-1].ts) <= nsCorrelationWindow {
			j++
		}
		seen := map[string]bool{}
		var uniq []nsCorrelatedEntry
		for _, e := range correlated[i:j] {
			if seen[e.deviceName] { continue }
			seen[e.deviceName] = true
			uniq = append(uniq, e)
		}
		if len(uniq) >= 2 {
			correlatedGroups = append(correlatedGroups, uniq)
		}
		i = j
	}

	all := make([]*nsDevStats, 0, len(devMap))
	for _, d := range devMap { all = append(all, d) }

	fil := func(fn func(*nsDevStats) bool) []*nsDevStats {
		out := make([]*nsDevStats, 0)
		for _, d := range all { if fn(d) { out = append(out, d) } }
		return out
	}

	criticalDown    := fil(func(d *nsDevStats) bool { return d.IsCritical && d.WentDown })
	unrecoveredDown := fil(func(d *nsDevStats) bool { return d.WentDown && d.LastStatus == "DOWN" })
	wentFlick       := fil(func(d *nsDevStats) bool { return d.WentFlickering })
	unrecovFlick    := fil(func(d *nsDevStats) bool { return d.WentFlickering && d.LastStatus == "FLICKERING" })
	recovered       := fil(func(d *nsDevStats) bool { return d.Recovered })
	wentBad         := fil(func(d *nsDevStats) bool { return d.WentBad })
	wentDegraded    := fil(func(d *nsDevStats) bool { return d.WentDegraded && !d.WentBad })
	qualityRecov    := fil(func(d *nsDevStats) bool { return d.QualityRecovered })
	stillBad        := fil(func(d *nsDevStats) bool { return d.WentBad && d.LastQuality == "BAD" })
	stillDegraded   := fil(func(d *nsDevStats) bool { return (d.WentDegraded || d.WentBad) && d.LastQuality == "DEGRADED" })
	netWorse        := fil(func(d *nsDevStats) bool { return d.InitialStatus != "" && nsNetOutcome(d) > 0 })
	netBetter       := fil(func(d *nsDevStats) bool { return d.InitialStatus != "" && nsNetOutcome(d) < 0 })
	netSame         := fil(func(d *nsDevStats) bool { return d.InitialStatus != "" && nsNetOutcome(d) == 0 && d.ChangeCount > 0 })
	critUnrecov     := fil(func(d *nsDevStats) bool { return d.IsCritical && d.WentDown && d.LastStatus == "DOWN" })
	flapping        := fil(func(d *nsDevStats) bool { return d.DownCount >= 3 })
	badWhileUp      := fil(func(d *nsDevStats) bool { return d.BadQualityWhileUp })

	// slAll joins every device name; inserts a newline after every 6 names so
	// long lists wrap neatly within the cell (requires WrapText on the style).
	const namesPerLine = 6
	joinLines := func(parts []string) string {
		if len(parts) <= namesPerLine { return strings.Join(parts, ", ") }
		var lines []string
		for i := 0; i < len(parts); i += namesPerLine {
			end := i + namesPerLine
			if end > len(parts) { end = len(parts) }
			lines = append(lines, strings.Join(parts[i:end], ", "))
		}
		return strings.Join(lines, ",\n")
	}
	slAll := func(devs []*nsDevStats) string {
		names := make([]string, 0, len(devs))
		for _, d := range devs { names = append(names, d.Name) }
		return joinLines(names)
	}
	netLbl := func(d *nsDevStats) string {
		if d.InitialStatus != d.FinalStatus { return xlStatus(d.InitialStatus) + " ← " + xlStatus(d.FinalStatus) }
		if d.InitialQuality != "" && d.FinalQuality != "" && d.InitialQuality != d.FinalQuality {
			return "איכות " + xlQuality(d.InitialQuality) + " ← " + xlQuality(d.FinalQuality)
		}
		return ""
	}
	hhmm := func(t time.Time) string { return t.In(time.Local).Format("15:04") }

	// ── Overview ──────────────────────────────────────────────────────────
	var scopeParts []string
	if len(affectedDashboards) > 0 { scopeParts = append(scopeParts, fmt.Sprintf("%d לוחות בקרה", len(affectedDashboards))) }
	if len(affectedPanels) > 0     { scopeParts = append(scopeParts, fmt.Sprintf("%d פאנלים", len(affectedPanels))) }
	overview := fmt.Sprintf("%d שינויי סטטוס", result.TotalChanges)
	if len(scopeParts) > 0 {
		overview += " ברחבי " + strings.Join(scopeParts, " ו-")
	}
	if !firstTs.IsZero() && !lastTs.IsZero() {
		if hhmm(firstTs) == hhmm(lastTs) { overview += " - כולם סביב השעה " + hhmm(firstTs) } else { overview += " - בין " + hhmm(firstTs) + " ל-" + hhmm(lastTs) }
	}
	overview += "."

	// ── Status items ──────────────────────────────────────────────────────
	var statusItems []xlBullet
	if result.DevicesDown > 0 {
		t := fmt.Sprintf("%d התקנים הפכו ללא פעילים", result.DevicesDown)
		if len(criticalDown) > 0 { t += fmt.Sprintf(" - מתוכם %d קריטיים (%s)", len(criticalDown), slAll(criticalDown)) }
		statusItems = append(statusItems, xlBullet{t + ".", "red"})
	}
	if len(unrecoveredDown) > 0 {
		statusItems = append(statusItems, xlBullet{fmt.Sprintf("%d נותרו ללא פעילים בסיום: %s.", len(unrecoveredDown), slAll(unrecoveredDown)), "red"})
	}
	if len(wentFlick) > 0 {
		statusItems = append(statusItems, xlBullet{fmt.Sprintf("%d התקנים נכנסו למצב לא יציב: %s.", len(wentFlick), slAll(wentFlick)), "yellow"})
	}
	if len(unrecovFlick) > 0 {
		statusItems = append(statusItems, xlBullet{fmt.Sprintf("%d נותרו לא יציבים בסיום התקופה: %s.", len(unrecovFlick), slAll(unrecovFlick)), "yellow"})
	}
	if len(recovered) > 0 {
		statusItems = append(statusItems, xlBullet{fmt.Sprintf("%d התקנים התאוששו וחזרו לפעילות: %s.", len(recovered), slAll(recovered)), "green"})
	}
	if len(statusItems) == 0 {
		statusItems = append(statusItems, xlBullet{"לא נרשמו שינויי סטטוס.", ""})
	}

	// ── Outcome items ─────────────────────────────────────────────────────
	var outcomeItems []xlBullet
	for _, pair := range []struct {
		devs  []*nsDevStats
		label string
		color string
	}{
		{netWorse, "סיימו גרוע יותר", "red"},
		{netBetter, "סיימו טוב יותר", "green"},
	} {
		if len(pair.devs) == 0 { continue }
		parts := make([]string, 0, len(pair.devs))
		for _, d := range pair.devs {
			if lbl := netLbl(d); lbl != "" { parts = append(parts, d.Name+" ("+lbl+")") } else { parts = append(parts, d.Name) }
		}
		t := fmt.Sprintf("%d %s: %s", len(pair.devs), pair.label, strings.Join(parts, ", "))
		outcomeItems = append(outcomeItems, xlBullet{t + ".", pair.color})
	}
	if len(netSame) > 0 && (len(netWorse) > 0 || len(netBetter) > 0) {
		outcomeItems = append(outcomeItems, xlBullet{fmt.Sprintf("%d חוו שינויים אך חזרו לאותו מצב: %s.", len(netSame), slAll(netSame)), ""})
	}

	// ── Quality items ─────────────────────────────────────────────────────
	var qualityItems []xlBullet
	if len(wentBad) > 0      { qualityItems = append(qualityItems, xlBullet{fmt.Sprintf("%d הגיעו לאיכות גרועה: %s.", len(wentBad), slAll(wentBad)), "red"}) }
	if len(stillBad) > 0     { qualityItems = append(qualityItems, xlBullet{fmt.Sprintf("%d נותרו באיכות גרועה בסיום: %s.", len(stillBad), slAll(stillBad)), "red"}) }
	if len(wentDegraded) > 0 { qualityItems = append(qualityItems, xlBullet{fmt.Sprintf("%d ירדו לאיכות ירודה: %s.", len(wentDegraded), slAll(wentDegraded)), "yellow"}) }
	if len(stillDegraded) > 0{ qualityItems = append(qualityItems, xlBullet{fmt.Sprintf("%d נותרו באיכות ירודה בסיום: %s.", len(stillDegraded), slAll(stillDegraded)), "yellow"}) }
	if len(qualityRecov) > 0 { qualityItems = append(qualityItems, xlBullet{fmt.Sprintf("%d חזרו לאיכות תקינה: %s.", len(qualityRecov), slAll(qualityRecov)), "green"}) }

	// ── Exceptional items ─────────────────────────────────────────────────
	var exceptItems []xlBullet
	if cascadeCount >= 3 && !cascadeTime.IsZero() {
		exceptItems = append(exceptItems, xlBullet{fmt.Sprintf("נפילה מאסיבית: %d התקנים נפלו תוך 5 דקות סביב %s - ייתכן כשל תשתיתי.", cascadeCount, hhmm(cascadeTime)), "yellow"})
	}
	for _, group := range correlatedGroups {
		names := make([]string, 0, len(group))
		for _, e := range group { names = append(names, e.deviceName) }
		hop := group[0].hop
		hopLabel := hop
		if hopStats, ok := devMap[hop]; ok {
			hopLabel = fmt.Sprintf("%s (%s)", hopStats.Name, hop)
		}
		exceptItems = append(exceptItems, xlBullet{fmt.Sprintf("תקלה משותפת: %d התקנים נפלו יחד סביב %s דרך קפיצת ניתוב משותפת %s - %s.", len(group), hhmm(group[0].ts), hopLabel, strings.Join(names, ", ")), "orange"})
	}
	if len(flapping) > 0 {
		parts := make([]string, 0, len(flapping))
		for _, d := range flapping { parts = append(parts, fmt.Sprintf("%s (%d×)", d.Name, d.DownCount)) }
		exceptItems = append(exceptItems, xlBullet{"נפילות חוזרות: " + joinLines(parts) + " - מצריכים בדיקה.", "yellow"})
	}
	maxCh := 0
	for _, d := range all { if d.ChangeCount > maxCh { maxCh = d.ChangeCount } }
	if maxCh >= 6 {
		churny := fil(func(d *nsDevStats) bool { return d.ChangeCount == maxCh })
		names := make([]string, 0)
		for _, d := range churny { names = append(names, d.Name) }
		exceptItems = append(exceptItems, xlBullet{fmt.Sprintf("%s רשמו %d שינויים - ערך חריג.", strings.Join(names, ", "), maxCh), "yellow"})
	}
	if len(critUnrecov) > 0 {
		names := make([]string, 0)
		for _, d := range critUnrecov { names = append(names, d.Name) }
		exceptItems = append(exceptItems, xlBullet{"התקנים קריטיים שלא התאוששו: " + strings.Join(names, ", ") + ".", "red"})
	}
	if len(badWhileUp) > 0 {
		exceptItems = append(exceptItems, xlBullet{fmt.Sprintf("%d התקנים דיווחו על איכות גרועה בזמן פעילות: %s - פעילות לא מהימנה.", len(badWhileUp), slAll(badWhileUp)), "yellow"})
	}

	// ── Verdict ───────────────────────────────────────────────────────────
	verdict, vcolor := nsVerdict(result, critUnrecov, cascadeCount, len(unrecoveredDown), len(qualityItems))

	return nsSummaryData{
		OverviewText:     overview,
		StatusItems:      statusItems,
		OutcomeItems:     outcomeItems,
		QualityItems:     qualityItems,
		ExceptionalItems: exceptItems,
		Verdict:          verdict,
		VerdictColor:     vcolor,
	}
}

func nsVerdict(result *db.NetworkSummaryResult, critUnrecov []*nsDevStats, cascadeCount, unrecovDown, qualityItems int) (string, string) {
	switch {
	case result.TotalChanges == 0:
		return "שקט לחלוטין - לא נרשמו אירועים", "green"
	case len(critUnrecov) > 0 || cascadeCount >= 3:
		return "קשה - נפילות חמורות שדורשות תשומת לב", "red"
	case result.DevicesDown >= 5:
		return "סוער עם נפילות נרחבות", "red"
	case result.DevicesDown > 0 && unrecovDown == 0:
		return "עם תקלות שהוסדרו במהלכו", "yellow"
	case result.DevicesDown > 0:
		return "עם נפילות חלקיות", "yellow"
	case result.DevicesFlickering > 0 && result.DevicesDown == 0:
		return "עם אי-יציבות קלה", "yellow"
	case qualityItems > 0 && result.DevicesDown == 0:
		return "יציב עם ירידה באיכות", "yellow"
	default:
		return "יציב ברובו", "green"
	}
}

func nsNetOutcome(d *nsDevStats) int {
	sI, sF := nsSevRank(d.InitialStatus), nsSevRank(d.FinalStatus)
	qI, qF := nsQualRank(d.InitialQuality), nsQualRank(d.FinalQuality)
	if sd := sF - sI; sd != 0 { return sd }
	if qI >= 0 && qF >= 0 { return qF - qI }
	return 0
}

func nsSevRank(s string) int {
	switch s { case "UP": return 0; case "FLICKERING": return 1; case "DOWN": return 2; default: return -1 }
}

func nsQualRank(q string) int {
	switch q { case "GOOD": return 0; case "DEGRADED": return 1; case "BAD": return 2; default: return -1 }
}

// ── shared helpers ────────────────────────────────────────────────────────────

// xln returns the Excel cell name for 1-based col and row.
func xln(col, row int) string {
	name, _ := excelize.CoordinatesToCellName(col, row)
	return name
}

func xlStatus(s string) string {
	switch s { case "DOWN": return "לא פעיל"; case "FLICKERING": return "לא יציב"; case "UP": return "פעיל"; default: return s }
}

func xlQuality(q string) string {
	switch q { case "GOOD": return "תקינה"; case "DEGRADED": return "ירודה"; case "BAD": return "גרועה"; default: return q }
}

// xlQualityForChange mirrors the on-screen qualityLabel(): quality is only
// meaningful (and only shown) for BAD/DEGRADED while the device isn't
// DOWN — a "good" quality badge is noise, and quality is undefined while
// disconnected.
func xlQualityForChange(q, status string) string {
	if q == "" || status == "DOWN" {
		return ""
	}
	switch q { case "DEGRADED": return "ירודה"; case "BAD": return "גרועה"; default: return "" }
}
