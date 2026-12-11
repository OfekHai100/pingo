const SNOOZE_DURATION_MS = {
  '24h': 24 * 60 * 60 * 1000,
  '7d': 7 * 24 * 60 * 60 * 1000,
  '30d': 30 * 24 * 60 * 60 * 1000,
}

export function buildNotificationMutePayload(mode) {
  if (mode === 'always') {
    return { notifications_muted: true }
  }

  if (mode.startsWith('custom:')) {
    const until = new Date(mode.slice(7))
    if (!Number.isFinite(until.getTime())) {
      throw new Error(`תאריך השתקה מותאם אישית לא תקין: ${mode}`)
    }
    return {
      notifications_muted: true,
      notifications_muted_until: until.toISOString(),
    }
  }

  const durationMs = SNOOZE_DURATION_MS[mode]
  if (!durationMs) {
    throw new Error(`מצב השתקת התראות לא נתמך: ${mode}`)
  }

  return {
    notifications_muted: true,
    notifications_muted_until: new Date(Date.now() + durationMs).toISOString(),
  }
}
