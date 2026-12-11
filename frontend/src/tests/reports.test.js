/**
 * Israeli reporting-week logic tests.
 *
 * These tests cover the pure helper functions exported from Reports.vue:
 * currentReportingSunday and reportingWeekSaturday.  They verify Sunday
 * defaults, week-range arithmetic, New Year boundaries, and leap years
 * without mounting the full component.
 */
import { describe, it, expect, vi, afterEach } from 'vitest'
import { currentReportingSunday, reportingWeekSaturday, reportingWeekNumber } from '../utils/reportingWeek'

// ── Helpers ───────────────────────────────────────────────────────────────────

function fakeNowInJerusalem(isoDateInJer) {
  // Create a UTC instant whose Jerusalem-timezone date matches isoDateInJer.
  // Jerusalem is UTC+2 (standard) / UTC+3 (summer).  Using UTC+2 is a safe
  // approximation for test purposes; the key invariant is that the Jerusalem
  // date string matches the input.
  const [y, m, d] = isoDateInJer.split('-').map(Number)
  return new Date(Date.UTC(y, m - 1, d, 12, 0, 0)) // noon UTC ≈ afternoon JER
}

function mockDate(dateStr) {
  const fakeDate = fakeNowInJerusalem(dateStr)
  vi.setSystemTime(fakeDate)
}

// ── currentReportingSunday ────────────────────────────────────────────────────

describe('currentReportingSunday', () => {
  afterEach(() => vi.useRealTimers())

  it('returns a string matching YYYY-MM-DD', () => {
    vi.useFakeTimers()
    mockDate('2026-06-10')
    expect(currentReportingSunday()).toMatch(/^\d{4}-\d{2}-\d{2}$/)
    vi.useRealTimers()
  })

  it('returns a Sunday when today is Wednesday', () => {
    vi.useFakeTimers()
    // 2026-06-10 is a Wednesday; the reporting week started 2026-06-07 (Sun).
    mockDate('2026-06-10')
    const result = currentReportingSunday()
    const [y, m, d] = result.split('-').map(Number)
    const dow = new Date(Date.UTC(y, m - 1, d)).getUTCDay()
    expect(dow).toBe(0) // Sunday
  })

  it('returns the same day when today is Sunday', () => {
    vi.useFakeTimers()
    // 2026-06-07 is a Sunday.
    mockDate('2026-06-07')
    expect(currentReportingSunday()).toBe('2026-06-07')
    vi.useRealTimers()
  })

  it('returns the same day when today is Saturday', () => {
    vi.useFakeTimers()
    // 2026-06-13 is a Saturday; still in the week that started 2026-06-07.
    mockDate('2026-06-13')
    expect(currentReportingSunday()).toBe('2026-06-07')
    vi.useRealTimers()
  })

  // New Year boundary: the Sunday before New Year lands in the old year.
  it('New Year boundary — Sunday in late December stays in old year', () => {
    vi.useFakeTimers()
    // 2026-12-29 is a Tuesday; the week started 2026-12-27 (Sunday).
    mockDate('2026-12-29')
    expect(currentReportingSunday()).toBe('2026-12-27')
    vi.useRealTimers()
  })

  // New Year boundary from the other side: Sunday on Jan 1.
  it('New Year boundary — Sunday on Jan 1 of new year', () => {
    vi.useFakeTimers()
    // 2023-01-01 is a Sunday.
    mockDate('2023-01-01')
    expect(currentReportingSunday()).toBe('2023-01-01')
    vi.useRealTimers()
  })

  // Item 1: January 1 falls mid-week → week started in the previous year.
  it('Jan 1 on a Thursday returns the previous Sunday in December', () => {
    vi.useFakeTimers()
    // 2026-01-01 is a Thursday (day 4).  The reporting week started 2025-12-28 (Sun).
    mockDate('2026-01-01')
    expect(currentReportingSunday()).toBe('2025-12-28')
    vi.useRealTimers()
  })

  // Item 2: UTC date is still Dec 31 but Jerusalem has already crossed midnight
  // into Jan 1.  Israel is UTC+2 in winter, so 22:01 UTC Dec 31 = 00:01 Jan 1 JER.
  // 2026-01-01 is a Thursday in Jerusalem → reporting week started 2025-12-28.
  it('Jerusalem midnight crossing: UTC Dec 31 22:01 is already Jan 1 in Jerusalem', () => {
    vi.useFakeTimers()
    // 22:01 UTC on Dec 31 2025 = 00:01 Jan 1 2026 in Jerusalem (UTC+2 winter).
    vi.setSystemTime(new Date(Date.UTC(2025, 11, 31, 22, 1, 0)))
    expect(currentReportingSunday()).toBe('2025-12-28')
    vi.useRealTimers()
  })

  it('result is always a Sunday (spot-check 20 consecutive days)', () => {
    vi.useFakeTimers()
    const start = new Date(Date.UTC(2026, 5, 1)) // 2026-06-01
    for (let i = 0; i < 20; i++) {
      const d = new Date(start)
      d.setUTCDate(start.getUTCDate() + i)
      vi.setSystemTime(d)
      const result = currentReportingSunday()
      const [y, m, day] = result.split('-').map(Number)
      const dow = new Date(Date.UTC(y, m - 1, day)).getUTCDay()
      expect(dow, `Failed for input date ${d.toISOString()}`).toBe(0)
    }
    vi.useRealTimers()
  })
})

// ── reportingWeekSaturday ─────────────────────────────────────────────────────

describe('reportingWeekSaturday', () => {
  it('returns 6 days after the given Sunday', () => {
    expect(reportingWeekSaturday('2026-06-07')).toBe('2026-06-13')
  })

  it('New Year boundary — Saturday crosses into new year', () => {
    // Sunday 2026-12-27 → Saturday 2027-01-02
    expect(reportingWeekSaturday('2026-12-27')).toBe('2027-01-02')
  })

  it('leap year — week crosses Feb 29', () => {
    // Sunday 2004-02-29 (leap day) → Saturday 2004-03-06
    expect(reportingWeekSaturday('2004-02-29')).toBe('2004-03-06')
  })

  it('week ending in March after DST spring-forward', () => {
    // Sunday 2026-03-29 → Saturday 2026-04-04
    // Israel clocks went forward on 2026-03-27 (Fri); week-end arithmetic
    // uses calendar days (AddDate-equivalent) so the result is 7 days later.
    expect(reportingWeekSaturday('2026-03-29')).toBe('2026-04-04')
  })

  it('returns a Saturday (day 6)', () => {
    const result = reportingWeekSaturday('2026-06-07')
    const [y, m, d] = result.split('-').map(Number)
    const dow = new Date(Date.UTC(y, m - 1, d)).getUTCDay()
    expect(dow).toBe(6) // Saturday
  })
})

// ── reportingWeekNumber (Sunday-based week-of-year) ────────────────────────────

describe('reportingWeekNumber', () => {
  it('week containing Jan 1 is week 1', () => {
    // 2026-01-01 is a Thursday; its Sunday-week starts 2025-12-28 → week 1.
    expect(reportingWeekNumber('2026-01-01')).toBe(1)
    expect(reportingWeekNumber('2026-01-03')).toBe(1) // Saturday, same week
  })

  it('the next Sunday starts week 2', () => {
    expect(reportingWeekNumber('2026-01-04')).toBe(2)
  })

  it('all days within one Sunday→Saturday week share a number', () => {
    const sun = reportingWeekNumber('2026-06-07') // Sunday
    expect(reportingWeekNumber('2026-06-13')).toBe(sun) // Saturday same week
    expect(reportingWeekNumber('2026-06-14')).toBe(sun + 1) // next Sunday
  })
})

// ── Non-Sunday validation ─────────────────────────────────────────────────────

describe('non-Sunday date validation (inline logic)', () => {
  function isSunday(dateStr) {
    const [y, m, d] = dateStr.split('-').map(Number)
    return new Date(Date.UTC(y, m - 1, d)).getUTCDay() === 0
  }

  it('rejects Monday', () => expect(isSunday('2026-06-08')).toBe(false))
  it('rejects Tuesday', () => expect(isSunday('2026-06-09')).toBe(false))
  it('rejects Saturday', () => expect(isSunday('2026-06-13')).toBe(false))
  it('accepts Sunday', () => expect(isSunday('2026-06-07')).toBe(true))
  it('accepts Sunday at New Year', () => expect(isSunday('2027-01-03')).toBe(true))
})
