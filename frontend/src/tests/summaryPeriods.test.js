import { describe, expect, it } from 'vitest'
import { activeShiftWindow, activeWeekendWindow, currentShiftWindow, currentWeekendWindow, listSummaryPeriods, splitWeekLabel, sundayWeekNumber } from '../utils/summaryPeriods'

const MS_PER_HOUR = 60 * 60 * 1000
const MS_PER_DAY = 24 * MS_PER_HOUR

function unixSec(date) {
  return Math.floor(date.getTime() / 1000)
}

describe('summaryPeriods', () => {
  const now = new Date(2026, 5, 25, 19, 0, 0)

  it('mirrors the existing shift window rules', () => {
    const window = currentShiftWindow(now)

    expect(window.from).toEqual(new Date(2026, 5, 24, 21, 0, 0))
    expect(window.to).toEqual(new Date(2026, 5, 25, 9, 0, 0))
    expect(window.isDay).toBe(false)
    expect(window.label).toContain('לילה')
  })

  it('activeShiftWindow returns the in-progress day shift when now is inside 09:00-21:00', () => {
    const window = activeShiftWindow(now) // 25/06/2026 19:00, mid day-shift

    expect(window.from).toEqual(new Date(2026, 5, 25, 9, 0, 0))
    expect(window.to).toEqual(new Date(2026, 5, 25, 21, 0, 0))
    expect(window.isDay).toBe(true)
  })

  it('activeShiftWindow returns the in-progress night shift when now is after 21:00', () => {
    const lateEvening = new Date(2026, 5, 25, 23, 0, 0)

    const window = activeShiftWindow(lateEvening)

    expect(window.from).toEqual(new Date(2026, 5, 25, 21, 0, 0))
    expect(window.to).toEqual(new Date(2026, 5, 26, 9, 0, 0))
    expect(window.isDay).toBe(false)
  })

  it('activeShiftWindow returns the in-progress night shift when now is before 09:00', () => {
    const earlyMorning = new Date(2026, 5, 25, 3, 0, 0)

    const window = activeShiftWindow(earlyMorning)

    expect(window.from).toEqual(new Date(2026, 5, 24, 21, 0, 0))
    expect(window.to).toEqual(new Date(2026, 5, 25, 9, 0, 0))
    expect(window.isDay).toBe(false)
  })

  it('mirrors the existing completed weekend window rules', () => {
    const window = currentWeekendWindow(now)

    expect(window.from).toEqual(new Date(2026, 5, 18, 12, 30, 0))
    expect(window.to).toEqual(new Date(2026, 5, 21, 12, 30, 0))
    expect(window.label).toContain('סוף שבוע')
    expect(window.label).toContain('שבוע 25')
  })

  it('activeWeekendWindow returns the in-progress weekend when now is inside Thu 12:30 - Sun 12:30', () => {
    // `now` (25/06/2026 19:00) is itself a Thursday after 12:30, so the
    // active weekend is this Thu → Sun, not the previously completed one.
    const window = activeWeekendWindow(now)

    expect(window.from).toEqual(new Date(2026, 5, 25, 12, 30, 0))
    expect(window.to).toEqual(new Date(2026, 5, 28, 12, 30, 0))
  })

  it('activeWeekendWindow falls back to the last completed weekend before Thursday 12:30', () => {
    const beforeStart = new Date(2026, 5, 25, 12, 0, 0) // same Thursday, 12:00

    const window = activeWeekendWindow(beforeStart)

    expect(window.from).toEqual(new Date(2026, 5, 18, 12, 30, 0))
    expect(window.to).toEqual(new Date(2026, 5, 21, 12, 30, 0))
  })

  it('activeWeekendWindow falls back to the last completed weekend on a weekday', () => {
    const monday = new Date(2026, 5, 22, 10, 0, 0) // the Monday right after a weekend ends

    const window = activeWeekendWindow(monday)

    expect(window.from).toEqual(new Date(2026, 5, 18, 12, 30, 0))
    expect(window.to).toEqual(new Date(2026, 5, 21, 12, 30, 0))
  })

  it('calculates week numbers with Sunday as the first day and Saturday as the last', () => {
    expect(sundayWeekNumber(new Date(2026, 5, 20, 12, 0, 0))).toBe(25)
    expect(sundayWeekNumber(new Date(2026, 5, 21, 12, 0, 0))).toBe(26)
  })

  it('splits weekend labels so only the week number can be emphasized', () => {
    expect(splitWeekLabel('סוף שבוע - שבוע 25: 18/06/2026 12:30 ← 21/06/2026 12:30')).toEqual([
      { text: 'סוף שבוע - ', bold: false },
      { text: 'שבוע 25', bold: true },
      { text: ': 18/06/2026 12:30 ← 21/06/2026 12:30', bold: false },
    ])
  })

  it('lists shift and weekend periods from the trailing 30 days newest first', () => {
    const periods = listSummaryPeriods(now, 30)
    const cutoffMs = now.getTime() - 30 * MS_PER_DAY

    expect(periods.length).toBeGreaterThan(0)
    expect(periods.some(period => period.type === 'shift')).toBe(true)
    expect(periods.some(period => period.type === 'weekend')).toBe(true)

    for (let i = 0; i < periods.length; i++) {
      const period = periods[i]

      expect(period.to.getTime()).toBeGreaterThan(cutoffMs)
      expect(period.to.getTime()).toBeLessThanOrEqual(now.getTime())
      expect(period.query).toEqual({ from: unixSec(period.from), to: unixSec(period.to) })
      expect(period.route).toBe(period.type === 'shift' ? '/network-summary' : '/weekend-summary')

      if (i > 0) {
        expect(periods[i - 1].to.getTime()).toBeGreaterThanOrEqual(period.to.getTime())
      }
    }
  })

  it('aligns shift windows to 09:00 and 21:00 and alternates day/night', () => {
    const shifts = listSummaryPeriods(now, 30).filter(period => period.type === 'shift')

    expect(shifts.length).toBeGreaterThan(2)

    for (let i = 0; i < shifts.length; i++) {
      const shift = shifts[i]
      expect(shift.to.getTime() - shift.from.getTime()).toBe(12 * MS_PER_HOUR)

      if (shift.isDay) {
        expect(shift.from.getHours()).toBe(9)
        expect(shift.to.getHours()).toBe(21)
      } else {
        expect(shift.from.getHours()).toBe(21)
        expect(shift.to.getHours()).toBe(9)
      }

      expect(shift.from.getMinutes()).toBe(0)
      expect(shift.to.getMinutes()).toBe(0)

      if (i > 0) {
        expect(shifts[i - 1].isDay).toBe(!shift.isDay)
      }
    }
  })

  it('aligns weekend windows to Thursday 12:30 through Sunday 12:30', () => {
    const weekends = listSummaryPeriods(now, 30).filter(period => period.type === 'weekend')

    expect(weekends.length).toBeGreaterThan(0)

    for (const weekend of weekends) {
      expect(weekend.from.getDay()).toBe(4)
      expect(weekend.to.getDay()).toBe(0)
      expect(weekend.from.getHours()).toBe(12)
      expect(weekend.from.getMinutes()).toBe(30)
      expect(weekend.to.getHours()).toBe(12)
      expect(weekend.to.getMinutes()).toBe(30)
      expect(weekend.to.getTime() - weekend.from.getTime()).toBe(72 * MS_PER_HOUR)
      expect(weekend.label).toContain(`שבוע ${sundayWeekNumber(weekend.from)}`)
    }
  })
})
