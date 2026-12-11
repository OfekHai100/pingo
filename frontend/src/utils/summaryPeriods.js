const MS_PER_HOUR = 60 * 60 * 1000
const MS_PER_DAY = 24 * MS_PER_HOUR

function fmtDate(d) {
  const dd = String(d.getDate()).padStart(2, '0')
  const mm = String(d.getMonth() + 1).padStart(2, '0')
  return `${dd}/${mm}/${d.getFullYear()}`
}

function atTime(date, hour, minute = 0) {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate(), hour, minute, 0, 0)
}

function addMs(date, ms) {
  return new Date(date.getTime() + ms)
}

function addDays(date, days) {
  const d = new Date(date)
  d.setDate(d.getDate() + days)
  return d
}

function unixSec(date) {
  return Math.floor(date.getTime() / 1000)
}

function shiftLabel(from, to, isDay) {
  if (isDay) return `יום: ${fmtDate(from)} 09:00 ← 21:00`
  return `לילה: ${fmtDate(from)} 21:00 ← ${fmtDate(to)} 09:00`
}

export function sundayWeekNumber(date) {
  const year = date.getFullYear()
  const dayOfYear = Math.floor((Date.UTC(year, date.getMonth(), date.getDate()) - Date.UTC(year, 0, 1)) / MS_PER_DAY)
  const jan1Day = new Date(Date.UTC(year, 0, 1)).getUTCDay()
  return Math.floor((dayOfYear + jan1Day) / 7) + 1
}

function weekendWeekNumber(from, to) {
  const anchor = to.getDay() === 0 ? addDays(to, -1) : from
  return sundayWeekNumber(anchor)
}

export function weekendSummaryLabel(from, to) {
  return `סוף שבוע - שבוע ${weekendWeekNumber(from, to)}: ${fmtDate(from)} ${toTimeText(from)} ← ${fmtDate(to)} ${toTimeText(to)}`
}

export function splitWeekLabel(label) {
  const match = String(label || '').match(/^(.*?)(שבוע \d+)(.*)$/)
  if (!match) return [{ text: label || '', bold: false }]
  return [
    { text: match[1], bold: false },
    { text: match[2], bold: true },
    { text: match[3], bold: false },
  ].filter(part => part.text)
}

export function toTimeText(date) {
  const hh = String(date.getHours()).padStart(2, '0')
  const mm = String(date.getMinutes()).padStart(2, '0')
  return `${hh}:${mm}`
}

// Rebuilds a period entry (same shape as listSummaryPeriods() rows) from a
// saved-summary record, so it can be displayed even after it has fallen
// outside the normal generated window.
export function periodFromSaved(entry) {
  const from = new Date(entry.period_from * 1000)
  const to = new Date(entry.period_to * 1000)

  if (entry.type === 'weekend') {
    return {
      type: 'weekend',
      from,
      to,
      label: weekendSummaryLabel(from, to),
      route: '/weekend-summary',
      query: { from: entry.period_from, to: entry.period_to },
    }
  }

  const isDay = toTimeText(from) === '09:00' && toTimeText(to) === '21:00'
  return {
    type: 'shift',
    from,
    to,
    isDay,
    label: shiftLabel(from, to, isDay),
    route: '/network-summary',
    query: { from: entry.period_from, to: entry.period_to },
  }
}

function makeShiftWindow(from, isDay) {
  const to = addMs(from, 12 * MS_PER_HOUR)
  return {
    from,
    to,
    label: shiftLabel(from, to, isDay),
    isDay,
  }
}

function makeWeekendWindow(to) {
  const from = addDays(to, -3)
  return {
    from,
    to,
    label: weekendSummaryLabel(from, to),
  }
}

export function currentShiftWindow(now = new Date()) {
  const minuteOfDay = now.getHours() * 60 + now.getMinutes()
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  const yesterday = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1)

  if (minuteOfDay >= 9 * 60 && minuteOfDay < 21 * 60) {
    return makeShiftWindow(atTime(yesterday, 21), false)
  }

  if (minuteOfDay >= 21 * 60) {
    return makeShiftWindow(atTime(today, 9), true)
  }

  return makeShiftWindow(atTime(yesterday, 9), true)
}

// Unlike currentShiftWindow() (always the last COMPLETED shift, relied on by
// NetworkSummary.vue for finished-report display), this returns the shift
// `now` is currently inside — day (09:00-21:00) or night (21:00-09:00).
// Shifts tile the full 24h with no gap, so unlike activeWeekendWindow() there
// is no "outside any shift" fallback case to handle.
export function activeShiftWindow(now = new Date()) {
  const minuteOfDay = now.getHours() * 60 + now.getMinutes()
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  const yesterday = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1)

  if (minuteOfDay >= 9 * 60 && minuteOfDay < 21 * 60) {
    return makeShiftWindow(atTime(today, 9), true)
  }

  if (minuteOfDay >= 21 * 60) {
    return makeShiftWindow(atTime(today, 21), false)
  }

  return makeShiftWindow(atTime(yesterday, 21), false)
}

export function currentWeekendWindow(now = new Date()) {
  const to = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  to.setDate(to.getDate() - now.getDay())
  to.setHours(12, 30, 0, 0)

  if (to >= now) to.setDate(to.getDate() - 7)

  return makeWeekendWindow(to)
}

// Unlike currentWeekendWindow() (always the last COMPLETED weekend, relied on
// by WeekendSummary.vue for finished-report display), this returns the
// in-progress weekend if `now` falls inside Thu 12:30 → Sun 12:30, and only
// falls back to the last completed one otherwise. For live "how's this
// weekend going" snapshots.
export function activeWeekendWindow(now = new Date()) {
  const to = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  to.setDate(to.getDate() + ((7 - now.getDay()) % 7))
  to.setHours(12, 30, 0, 0)
  const from = addDays(to, -3)

  if (now >= from && now < to) {
    return makeWeekendWindow(to)
  }

  return currentWeekendWindow(now)
}

export function listSummaryPeriods(now = new Date(), days = 30) {
  const cutoffMs = now.getTime() - days * MS_PER_DAY
  const periods = []

  let shift = currentShiftWindow(now)
  while (shift.to.getTime() > cutoffMs) {
    periods.push({
      type: 'shift',
      from: shift.from,
      to: shift.to,
      isDay: shift.isDay,
      label: shift.label,
      route: '/network-summary',
      query: { from: unixSec(shift.from), to: unixSec(shift.to) },
    })

    shift = makeShiftWindow(addMs(shift.from, -12 * MS_PER_HOUR), !shift.isDay)
  }

  let weekend = currentWeekendWindow(now)
  while (weekend.to.getTime() > cutoffMs) {
    periods.push({
      type: 'weekend',
      from: weekend.from,
      to: weekend.to,
      label: weekend.label,
      route: '/weekend-summary',
      query: { from: unixSec(weekend.from), to: unixSec(weekend.to) },
    })

    weekend = makeWeekendWindow(addDays(weekend.to, -7))
  }

  return periods.sort((a, b) => b.to.getTime() - a.to.getTime())
}
