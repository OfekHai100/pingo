import { defineStore } from 'pinia'
import apiService from '../services/api'
import { translateApiError } from '../utils/apiErrors'

const ALERT_TRANSITION_COOLDOWN_MS = 90 * 1000

function toIsoTimestamp(value) {
  if (!value) return ''
  try {
    return new Date(value).toISOString()
  } catch {
    return ''
  }
}

function buildAlertKey(alert) {
  if (!alert) return ''
  if (alert.key) return alert.key
  if (alert.id != null) return `log:${alert.id}`
  const devicePart = alert.deviceId != null ? String(alert.deviceId) : 'na'
  const timePart = toIsoTimestamp(alert.timestamp)
  const msgPart = String(alert.message || '').slice(0, 180)
  return `ws:${devicePart}:${timePart}:${msgPart}`
}

function buildTransitionKey(alert) {
  const devicePart = alert?.deviceId != null ? String(alert.deviceId) : String(alert?.deviceName || 'na')
  const messagePart = String(alert?.message || '').slice(0, 180)
  const criticalPart = alert?.isCritical ? 'critical' : 'noncritical'
  return `${devicePart}:${criticalPart}:${messagePart}`
}

function statusHebrew(s) {
  switch (String(s || '').toUpperCase()) {
    case 'UP': return 'פעיל'
    case 'DOWN': return 'לא פעיל'
    case 'FLICKERING': return 'לא יציב'
    default: return s || 'לא ידוע'
  }
}

function toTimestampMs(value) {
  const date = value instanceof Date ? value : new Date(value)
  const ts = date.getTime()
  return Number.isFinite(ts) ? ts : Date.now()
}

export const useAlertStore = defineStore('alerts', {
  state: () => ({
    criticalAlerts: [],
    nonCriticalAlerts: [],
    seenAlertKeys: {},
    dismissedAlertKeys: {},
    lastTransitionSeenAt: {},
    loading: false,
    error: null
  }),

  getters: {
    hasCriticalAlerts: (state) => state.criticalAlerts.length > 0,
    hasNonCriticalAlerts: (state) => state.nonCriticalAlerts.length > 0,
    unacknowledgedCriticalAlerts: (state) => state.criticalAlerts.filter(alert => !alert.acknowledged)
  },

  actions: {
    normalizeAlert(raw) {
      const previous = raw?.previous_value || {}
      const next = raw?.new_value || {}
      const nextStatus = String(next.status || 'UNKNOWN').toUpperCase()
      const prevStatus = String(previous.status || 'UNKNOWN').toUpperCase()

      const message =
        raw?.action_type === 'status_change'
          ? `התקן ${raw.entity_id} שינה סטטוס מ-${statusHebrew(prevStatus)} ל-${statusHebrew(nextStatus)}`
          : `התראה ${raw.entity_id} אושרה`

      return {
        id: raw.id,
        key: `log:${raw.id}`,
        message,
        deviceId: raw.entity_id,
        deviceName: `התקן ${raw.entity_id}`,
        timestamp: raw.timestamp ? new Date(raw.timestamp) : new Date(),
        isCritical: nextStatus === 'DOWN' || nextStatus === 'FLICKERING',
        acknowledged: raw?.action_type === 'alert_ack'
      }
    },

    normalizeAlertHistoryItem(raw) {
      const prevStatus = String(raw?.previous_status || 'UNKNOWN').toUpperCase()
      const newStatus = String(raw?.new_status || 'UNKNOWN').toUpperCase()
      const deviceId = raw?.device_id ?? raw?.target_id ?? null
      const deviceName = raw?.device_name || (deviceId != null ? `התקן ${deviceId}` : 'התקן לא ידוע')

      return {
        id: raw?.id,
        key: raw?.id != null ? `history:${raw.id}` : undefined,
        message: `${deviceName} שינה סטטוס מ-${statusHebrew(prevStatus)} ל-${statusHebrew(newStatus)}`,
        deviceId,
        deviceName,
        timestamp: raw?.timestamp ? new Date(raw.timestamp) : new Date(),
        isCritical: raw?.is_critical === true,
        // History should not spawn live modals on app bootstrap.
        acknowledged: true
      }
    },

    async fetchAlerts() {
      this.loading = true
      this.error = null

      try {
        const response = await apiService.getAlerts()
        const rows = Array.isArray(response.data) ? response.data : []
        const alerts = rows.map(raw => this.normalizeAlert(raw))

        alerts.forEach(alert => {
          const key = buildAlertKey(alert)
          if (key) {
            this.seenAlertKeys[key] = true
            if (this.dismissedAlertKeys[key]) {
              alert.acknowledged = true
            }
          }
          this.lastTransitionSeenAt[buildTransitionKey(alert)] = toTimestampMs(alert.timestamp)
        })

        // Keep live UI clean; new WebSocket events drive popups.
        this.criticalAlerts = []
        this.nonCriticalAlerts = []
      } catch (error) {
        this.error = translateApiError(error, 'שגיאה בטעינת ההתראות')
      } finally {
        this.loading = false
      }
    },

    dismissAlert(alertOrId) {
      const targetId = typeof alertOrId === 'number' ? alertOrId : alertOrId?.id
      const targetKey = buildAlertKey(alertOrId)

      const mark = (alert) => {
        if (!alert) return
        alert.acknowledged = true
        const key = buildAlertKey(alert)
        if (key) this.dismissedAlertKeys[key] = true
      }

      this.criticalAlerts.forEach(alert => {
        if ((targetId != null && alert.id === targetId) || (targetKey && buildAlertKey(alert) === targetKey)) {
          mark(alert)
        }
      })
      this.nonCriticalAlerts.forEach(alert => {
        if ((targetId != null && alert.id === targetId) || (targetKey && buildAlertKey(alert) === targetKey)) {
          mark(alert)
        }
      })
    },

    async acknowledgeAlert(alertOrId) {
      const targetId = typeof alertOrId === 'number' ? alertOrId : alertOrId?.id
      try {
        if (targetId != null) {
          await apiService.acknowledgeAlert(targetId)
        }
        this.dismissAlert(alertOrId)
        return true
      } catch (error) {
        this.error = translateApiError(error, 'שגיאה באישור ההתראה')
        this.dismissAlert(alertOrId)
        return false
      }
    },

    // Add a new alert (from WebSocket)
    addAlert(alert) {
      const normalized = {
        ...alert,
        timestamp: alert?.timestamp ? new Date(alert.timestamp) : new Date(),
        acknowledged: Boolean(alert?.acknowledged)
      }
      normalized.key = buildAlertKey(normalized)

      const transitionKey = buildTransitionKey(normalized)
      const nowTs = toTimestampMs(normalized.timestamp)
      const lastTs = this.lastTransitionSeenAt[transitionKey]
      if (lastTs != null && (nowTs - lastTs) < ALERT_TRANSITION_COOLDOWN_MS) {
        return
      }
      this.lastTransitionSeenAt[transitionKey] = nowTs

      if (normalized.key && this.seenAlertKeys[normalized.key]) {
        return
      }
      if (normalized.key) {
        this.seenAlertKeys[normalized.key] = true
      }
      if (normalized.key && this.dismissedAlertKeys[normalized.key]) {
        normalized.acknowledged = true
      }

      if (normalized.isCritical) {
        this.criticalAlerts.push(normalized)
      } else {
        this.nonCriticalAlerts.push(normalized)
      }
    },

    clearNonCriticalAlerts() {
      this.nonCriticalAlerts = []
    }
  }
})
