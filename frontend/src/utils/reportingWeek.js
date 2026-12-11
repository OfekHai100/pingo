/**
 * Israeli reporting-week helpers.
 *
 * Reporting weeks run Sunday 00:00 – Saturday 23:59 in Asia/Jerusalem.
 * All date arithmetic uses calendar-day steps (equivalent to AddDate(0,0,n)
 * in Go) so DST transitions are handled correctly.
 */

/**
 * Returns the YYYY-MM-DD string of the Sunday that starts the current
 * reporting week in Asia/Jerusalem.  Uses the Intl API so the result is
 * correct regardless of the user's system timezone.
 */
export function currentReportingSunday() {
  const now = new Date()
  // en-CA locale always formats dates as YYYY-MM-DD.
  const jerDateStr = new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Jerusalem' }).format(now)
  const [year, month, day] = jerDateStr.split('-').map(Number)
  // Build a UTC instant for today-in-Jerusalem, then rewind to Sunday (day 0).
  const dayOfWeek = new Date(Date.UTC(year, month - 1, day)).getUTCDay()
  const sunday = new Date(Date.UTC(year, month - 1, day - dayOfWeek))
  return sunday.toISOString().slice(0, 10)
}

/**
 * Returns the YYYY-MM-DD string of the Saturday that ends the reporting week
 * beginning on the given Sunday date string.
 */
export function reportingWeekSaturday(sundayStr) {
  const [y, m, d] = sundayStr.split('-').map(Number)
  const sat = new Date(Date.UTC(y, m - 1, d + 6))
  return sat.toISOString().slice(0, 10)
}

/**
 * Returns the Sunday-based week-of-year number for the given date string
 * (YYYY-MM-DD). Weeks run Sunday→Saturday; week 1 is the week containing
 * January 1st. Mirrors the backend reports.ReportingWeekNumber so the UI and
 * the workbook agree on week numbering.
 */
export function reportingWeekNumber(dateStr) {
  const [y, m, d] = dateStr.split('-').map(Number)
  const date = new Date(Date.UTC(y, m - 1, d))
  // Sunday that starts this date's week.
  const sundayOfDate = new Date(date)
  sundayOfDate.setUTCDate(date.getUTCDate() - date.getUTCDay())
  // Sunday that starts the week containing Jan 1 of the same year.
  const jan1 = new Date(Date.UTC(y, 0, 1))
  const sundayOfJan1 = new Date(jan1)
  sundayOfJan1.setUTCDate(jan1.getUTCDate() - jan1.getUTCDay())
  const days = Math.round((sundayOfDate - sundayOfJan1) / 86400000)
  return Math.floor(days / 7) + 1
}

/**
 * Adds n calendar days to a YYYY-MM-DD string and returns a YYYY-MM-DD string.
 * Uses UTC arithmetic so the result is DST-independent.
 */
export function addReportingDays(dateStr, n) {
  const [y, m, d] = dateStr.split('-').map(Number)
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10)
}
