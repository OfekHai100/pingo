// Display-only Hebrew translation of pinger-setup.exe's own stdout lines,
// for the GUI's log panel. pinger-setup's actual output (installer/cmd_install.go,
// cmd_uninstall.go) stays English and unchanged -- both because other things
// key off its exact text (the "[n/total]" progress regex in main.go, the
// uninstall literal-match step list) and because it's also a standalone CLI
// tool used directly from a terminal, where English is the right default.
//
// Every rendered line deliberately starts with a Hebrew letter -- no leading
// bracket, dash, parenthesis or indent. The log box is a plain (non-Rich)
// EDIT control, which picks each line's reading direction from a simplified
// per-line heuristic rather than the full Unicode bidi algorithm: a line
// starting with a neutral character gets its direction guessed, while one
// starting with a letter is read correctly (see reorderLeadingBracket in
// main.go for how the same quirk bit the untranslated English output). So
// step numbers are phrased into the sentence ("שלב 3 מתוך 8 - ...") instead
// of being bracketed at the front, and sub-steps aren't indented.
package main

import (
	"fmt"
	"regexp"
)

type logTranslation struct {
	pattern *regexp.Regexp
	render  func(m []string) string
}

func step(n int, total, text string) string {
	return fmt.Sprintf("שלב %d מתוך %s - %s", n, total, text)
}

var logTranslations = []logTranslation{
	// -- install: numbered steps (cmd_install.go) --------------------------
	{regexp.MustCompile(`^\[1/(\d+)\] Creating install/data directories\.\.\.$`), func(m []string) string {
		return step(1, m[1], "יוצר תיקיות התקנה ונתונים...")
	}},
	{regexp.MustCompile(`^\[2/(\d+)\] Extracting payload\.\.\.$`), func(m []string) string {
		return step(2, m[1], "מחלץ את קבצי ההתקנה (זה החלק הארוך)...")
	}},
	{regexp.MustCompile(`^\[3/(\d+)\] Pointing current -> (\S+)\.\.\.$`), func(m []string) string {
		return step(3, m[1], fmt.Sprintf("מגדיר את גרסה %s כגרסה הפעילה...", m[2]))
	}},
	{regexp.MustCompile(`^\[4/(\d+)\] Reusing secrets from adopted data directory\.\.\.$`), func(m []string) string {
		return step(4, m[1], "משתמש במפתחות האבטחה הקיימים...")
	}},
	{regexp.MustCompile(`^\[4/(\d+)\] Generating secrets\.\.\.$`), func(m []string) string {
		return step(4, m[1], "יוצר מפתחות אבטחה...")
	}},
	{regexp.MustCompile(`^\[5/(\d+)\] Initializing PostgreSQL\.\.\.$`), func(m []string) string {
		return step(5, m[1], "מאתחל את מסד הנתונים...")
	}},
	{regexp.MustCompile(`^\[6/(\d+)\] Rendering config\.\.\.$`), func(m []string) string {
		return step(6, m[1], "בונה את קובצי ההגדרות...")
	}},
	{regexp.MustCompile(`^\[7/(\d+)\] Bootstrapping first admin and starting services\.\.\.$`), func(m []string) string {
		return step(7, m[1], "יוצר חשבון מנהל ומפעיל את השירותים...")
	}},
	{regexp.MustCompile(`^\[8/(\d+)\] Verifying full mode\.\.\.$`), func(m []string) string {
		return step(8, m[1], "בודק שהמערכת עלתה כמו שצריך...")
	}},

	// -- install: adopt-data sub-lines --------------------------------------
	{regexp.MustCompile(`^  --adopt-data: skipping initdb \(reusing existing pgdata\)$`), func([]string) string {
		return "מדלג על אתחול מסד הנתונים - נעשה שימוש בנתונים הקיימים"
	}},
	{regexp.MustCompile(`^  --adopt-data: skipping CREATE DATABASE.*$`), func([]string) string {
		return "מדלג על יצירת מסד נתונים חדש - כבר קיים"
	}},
	{regexp.MustCompile(`^  --adopt-data: skipping create-admin.*$`), func([]string) string {
		return "מדלג על יצירת חשבון מנהל - נעשה שימוש בחשבונות הקיימים"
	}},
	{regexp.MustCompile(`^Validating adoptable data at (.+)\.\.\.$`), func(m []string) string {
		return fmt.Sprintf("בודק את הנתונים הקיימים בתיקייה %s...", m[1])
	}},

	// -- install: autostart + summary ---------------------------------------
	{regexp.MustCompile(`^Registering autostart\.\.\.$`), func([]string) string {
		return "מגדיר הפעלה אוטומטית עם ההתחברות למחשב..."
	}},
	{regexp.MustCompile(`^  -> schtasks$`), func([]string) string {
		return "הפעלה אוטומטית נרשמה במתזמן המשימות של Windows"
	}},
	{regexp.MustCompile(`^  -> hkcu-run-key$`), func([]string) string {
		return "הפעלה אוטומטית נרשמה ברשימת ההפעלה של המשתמש"
	}},
	{regexp.MustCompile(`^  -> systemd$`), func([]string) string {
		return "הפעלה אוטומטית נרשמה ב-systemd"
	}},
	{regexp.MustCompile(`^Install complete: (.+)$`), func(m []string) string {
		return fmt.Sprintf("ההתקנה הושלמה בהצלחה. %s", m[1])
	}},
	{regexp.MustCompile(`^URL: (.+)$`), func(m []string) string {
		return fmt.Sprintf("כתובת הכניסה למערכת:  %s", m[1])
	}},
	{regexp.MustCompile(`^Admin username: (.+)$`), func(m []string) string {
		return fmt.Sprintf("שם משתמש:  %s", m[1])
	}},
	{regexp.MustCompile(`^Admin password \(default -- change it after first login\): (.+)$`), func(m []string) string {
		return fmt.Sprintf("סיסמה:  %s   (מומלץ להחליף אחרי הכניסה הראשונה)", m[1])
	}},
	{regexp.MustCompile(`^Adopted existing data -- log in with whatever admin account\(s\) already existed in that data directory\.$`), func([]string) string {
		return "נעשה שימוש בנתונים קיימים - יש להתחבר עם חשבון המנהל שכבר קיים בהם"
	}},
	{regexp.MustCompile(`^Data dir: (.+)$`), func(m []string) string {
		return fmt.Sprintf("תיקיית הנתונים:  %s", m[1])
	}},

	// -- uninstall (cmd_uninstall.go) ---------------------------------------
	{regexp.MustCompile(`^Stopping services\.\.\.$`), func([]string) string { return "עוצר את השירותים..." }},
	// cmd_uninstall.go calls runStop internally (cmd_lifecycle.go), whose
	// own lines print in between "Stopping services..." and "Removing
	// autostart..." -- covered here too, not just install's service lines.
	{regexp.MustCompile(`^stopping backend\.\.\.$`), func([]string) string { return "עוצר את שירות Pingo..." }},
	{regexp.MustCompile(`^stopping grafana\.\.\.$`), func([]string) string { return "עוצר את Grafana..." }},
	{regexp.MustCompile(`^stopping prometheus\.\.\.$`), func([]string) string { return "עוצר את Prometheus..." }},
	{regexp.MustCompile(`^stopping postgres\.\.\.$`), func([]string) string { return "עוצר את מסד הנתונים..." }},
	{regexp.MustCompile(`^stop complete$`), func([]string) string { return "כל השירותים נעצרו" }},
	{regexp.MustCompile(`^Removing autostart\.\.\.$`), func([]string) string { return "מבטל את ההפעלה האוטומטית..." }},
	{regexp.MustCompile(`^Purging data directory \(--purge-data\): (.+)$`), func(m []string) string {
		return fmt.Sprintf("מוחק את תיקיית הנתונים:  %s", m[1])
	}},
	{regexp.MustCompile(`^Data preserved at: (.+) \(pass --purge-data to remove it\)$`), func(m []string) string {
		return fmt.Sprintf("הנתונים נשמרו ולא נמחקו:  %s", m[1])
	}},
	{regexp.MustCompile(`^Removing install directory: (.+)$`), func(m []string) string {
		return fmt.Sprintf("מסיר את תיקיית ההתקנה:  %s", m[1])
	}},
	{regexp.MustCompile(`^Uninstall complete\.$`), func([]string) string { return "ההסרה הושלמה בהצלחה." }},
}

// translateLogLine renders a friendly Hebrew version of a known
// pinger-setup.exe stdout line, or falls back to the original English line
// (run through the existing leading-bracket bidi workaround) for anything
// that doesn't match -- raw Go errors and any output not anticipated here.
// That fallback is an accepted, unavoidable gap: arbitrary error text can't
// be translated.
func translateLogLine(line string) string {
	for _, t := range logTranslations {
		if m := t.pattern.FindStringSubmatch(line); m != nil {
			return t.render(m)
		}
	}
	return reorderLeadingBracket(line)
}
