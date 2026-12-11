// Datetime-local <input> helpers for the report builder's custom range.
//
// The old named-preset machinery (this/last week, this/last month, shifts) was
// removed when the builder moved to an explicit Day / Week / Month / Custom
// granularity selector. Week/month ranges are now derived in ReportBuilder.vue
// from the Sunday-based helpers in utils/reportingWeek.js.

const pad = (n) => String(n).padStart(2, '0')

// Format a Date to 'YYYY-MM-DDTHH:MM' for <input type="datetime-local">.
export function toDatetimeLocal(date) {
  if (!date) return ''
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

// Parse a datetime-local string back to a local Date.
export function fromDatetimeLocal(str) {
  if (!str) return null
  return new Date(str)
}
