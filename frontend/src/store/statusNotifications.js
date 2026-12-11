import { defineStore } from 'pinia'

const AUTO_DISMISS_MS = 10 * 60 * 1000
const STORAGE_KEY = 'status-change-notifications'
const storeTimers = new WeakMap()
const storeDisposePatched = new WeakSet()

function getDismissTimers(store) {
  let timers = storeTimers.get(store)
  if (!timers) {
    timers = new Map()
    storeTimers.set(store, timers)
  }
  return timers
}

function clearDismissTimers(store) {
  const timers = getDismissTimers(store)
  timers.forEach(timer => clearTimeout(timer))
  timers.clear()
}

function ensureStoreLifecycle(store) {
  if (storeDisposePatched.has(store)) return

  const originalDispose = store.$dispose.bind(store)
  store.$dispose = () => {
    clearDismissTimers(store)
    store._hydrated = false
    originalDispose()
  }

  storeDisposePatched.add(store)
}

function normalizeStatus(status) {
  const value = String(status || 'UNKNOWN').toUpperCase()
  if (value === 'UP' || value === 'DOWN' || value === 'FLICKERING') return value
  return 'UNKNOWN'
}

function toDate(value) {
  if (!value) return new Date()
  const date = value instanceof Date ? value : new Date(value)
  return Number.isFinite(date.getTime()) ? date : new Date()
}

function loadStoredNotifications() {
  if (typeof window === 'undefined') return []

  try {
    const stored = JSON.parse(window.localStorage.getItem(STORAGE_KEY) || '[]')
    if (!Array.isArray(stored)) return []

    const now = Date.now()
    return stored
      .map(item => ({
        ...item,
        timestamp: toDate(item?.timestamp),
        expiresAt: toDate(item?.expiresAt).toISOString(),
      }))
      .filter(item =>
        item?.id != null &&
        Number.isFinite(new Date(item.expiresAt).getTime()) &&
        new Date(item.expiresAt).getTime() > now
      )
      .sort((a, b) => toDate(a.timestamp) - toDate(b.timestamp))
  } catch {
    return []
  }
}

export const useStatusNotificationsStore = defineStore('statusNotifications', {
  state: () => ({
    notifications: [],
    nextId: 1,
    _hydrated: false
  }),

  actions: {
    hydrate() {
      ensureStoreLifecycle(this)
      if (this._hydrated) return
      this._hydrated = true

      this.notifications = loadStoredNotifications()
      this.nextId = this.notifications.reduce((maxId, item) => (
        Math.max(maxId, Number(item.id) || 0)
      ), 0) + 1

      this.notifications.forEach(notification => {
        this.scheduleDismiss(notification.id, notification.expiresAt)
      })
      this.persist()
    },

    persist() {
      if (typeof window === 'undefined') return

      window.localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify(this.notifications.map(item => ({
          ...item,
          timestamp: toDate(item.timestamp).toISOString(),
          expiresAt: toDate(item.expiresAt).toISOString(),
        })))
      )
    },

    scheduleDismiss(id, expiresAt) {
      ensureStoreLifecycle(this)
      const dismissTimers = getDismissTimers(this)
      const existingTimer = dismissTimers.get(id)
      if (existingTimer) {
        clearTimeout(existingTimer)
        dismissTimers.delete(id)
      }

      const expiryDate = toDate(expiresAt)
      const remainingMs = expiryDate.getTime() - Date.now()
      if (remainingMs <= 0) {
        this.remove(id)
        return
      }

      const timer = setTimeout(() => {
        this.remove(id)
      }, remainingMs)
      dismissTimers.set(id, timer)
    },

    addFromWebSocket(payload) {
      ensureStoreLifecycle(this)
      this.hydrate()

      const deviceId = payload?.device_id ?? null
      const newStatus = normalizeStatus(payload?.new_status)
      const prevStatus = normalizeStatus(payload?.prev_status)

      // Suppress exact duplicates: same device, same transition, within 10 s.
      const DEDUP_WINDOW_MS = 10_000
      const now = Date.now()
      const isDuplicate = this.notifications.some(n =>
        n.deviceId === deviceId &&
        n.newStatus === newStatus &&
        n.prevStatus === prevStatus &&
        (now - toDate(n.timestamp).getTime()) < DEDUP_WINDOW_MS
      )
      if (isDuplicate) return

      const id = this.nextId++
      const notification = {
        id,
        deviceId,
        deviceName: String(payload?.device_name || (deviceId != null ? `התקן ${deviceId}` : 'התקן לא ידוע')),
        ip: payload?.ip || null,
        dashboardId: payload?.dashboard_id ?? null,
        dashboardName: String(payload?.dashboard_name || (payload?.dashboard_id != null ? `לוח ${payload.dashboard_id}` : 'לוח לא ידוע')),
        panelName: String(payload?.panel_name || (payload?.panel_id != null ? `פאנל ${payload.panel_id}` : 'פאנל לא ידוע')),
        prevStatus,
        newStatus,
        isCritical: Boolean(payload?.isCritical),
        note: payload?.note || null,
        timestamp: toDate(payload?.timestamp),
        expiresAt: new Date(now + AUTO_DISMISS_MS).toISOString()
      }

      this.notifications.push(notification)
      this.scheduleDismiss(notification.id, notification.expiresAt)
      this.persist()
    },

    remove(id) {
      ensureStoreLifecycle(this)
      this.hydrate()

      const dismissTimers = getDismissTimers(this)
      const timer = dismissTimers.get(id)
      if (timer) {
        clearTimeout(timer)
        dismissTimers.delete(id)
      }
      this.notifications = this.notifications.filter(item => item.id !== id)
      this.persist()
    },

    clearAll() {
      ensureStoreLifecycle(this)
      this.hydrate()

      clearDismissTimers(this)
      this.notifications = []
      this.persist()
    },

    disposeTimers() {
      ensureStoreLifecycle(this)
      clearDismissTimers(this)
      this._hydrated = false
    }
  }
})

export function attachStatusNotificationsLifecycle(app, pinia) {
  const store = useStatusNotificationsStore(pinia)
  ensureStoreLifecycle(store)

  let cleanedUp = false
  const cleanup = () => {
    if (cleanedUp) return
    cleanedUp = true
    store.$dispose()
  }

  if (typeof window !== 'undefined') {
    window.addEventListener('beforeunload', cleanup, { once: true })
  }

  const originalUnmount = app.unmount.bind(app)
  app.unmount = (...args) => {
    if (typeof window !== 'undefined') {
      window.removeEventListener('beforeunload', cleanup)
    }
    cleanup()
    return originalUnmount(...args)
  }

  if (import.meta.hot) {
    import.meta.hot.dispose(() => {
      if (typeof window !== 'undefined') {
        window.removeEventListener('beforeunload', cleanup)
      }
      cleanup()
    })
  }

  return store
}
