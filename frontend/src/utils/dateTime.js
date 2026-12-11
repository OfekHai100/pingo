const DATE_TIME_FORMATTER = new Intl.DateTimeFormat('en-GB', {
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hour12: false,
  hourCycle: 'h23',
})

const TIME_FORMATTER = new Intl.DateTimeFormat('en-GB', {
  hour: '2-digit',
  minute: '2-digit',
  second: '2-digit',
  hour12: false,
  hourCycle: 'h23',
})

function normalizeDate(value) {
  if (!value) return null
  const date = value instanceof Date ? value : new Date(value)
  return Number.isFinite(date.getTime()) ? date : null
}

export function formatDateTime24(value, fallback = '-') {
  const date = normalizeDate(value)
  return date ? DATE_TIME_FORMATTER.format(date) : fallback
}

export function formatTime24(value, fallback = '-') {
  const date = normalizeDate(value)
  return date ? TIME_FORMATTER.format(date) : fallback
}

export function formatRelativeTime(value, nowMs = Date.now(), fallback = '-') {
  const date = normalizeDate(value)
  if (!date) return fallback
  const diffSec = Math.round((nowMs - date.getTime()) / 1000)
  if (diffSec < 0) return fallback
  if (diffSec < 5) return 'עכשיו'
  if (diffSec < 60) return `לפני ${diffSec} שניות`
  const diffMin = Math.floor(diffSec / 60)
  if (diffMin < 60) return `לפני ${diffMin} דקות`
  return formatDateTime24(value, fallback)
}
