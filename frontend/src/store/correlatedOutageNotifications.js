import { defineStore } from 'pinia'

const AUTO_DISMISS_MS = 10 * 60 * 1000
// A hop keeps getting rebroadcast as more devices join the outage. Merge
// rebroadcasts for the same hop into the existing toast instead of stacking
// duplicates, as long as they arrive within this window of each other.
const GROUP_WINDOW_MS = 2 * 60 * 1000

const storeTimers = new WeakMap()

function getDismissTimers(store) {
  let timers = storeTimers.get(store)
  if (!timers) {
    timers = new Map()
    storeTimers.set(store, timers)
  }
  return timers
}

function toDate(value) {
  if (!value) return new Date()
  const date = value instanceof Date ? value : new Date(value)
  return Number.isFinite(date.getTime()) ? date : new Date()
}

export const useCorrelatedOutageNotificationsStore = defineStore('correlatedOutageNotifications', {
  state: () => ({
    notifications: [],
    nextId: 1
  }),

  actions: {
    scheduleDismiss(id) {
      const timers = getDismissTimers(this)
      const existing = timers.get(id)
      if (existing) clearTimeout(existing)
      timers.set(id, setTimeout(() => this.remove(id), AUTO_DISMISS_MS))
    },

    addFromWebSocket(payload) {
      const hop = payload?.hop || ''
      if (!hop) return
      const targets = Array.isArray(payload?.affected_targets) ? payload.affected_targets : []
      const hopDevices = Array.isArray(payload?.hop_devices) ? payload.hop_devices : []
      const timestamp = toDate(payload?.timestamp)
      const now = Date.now()

      const existing = this.notifications.find(n =>
        n.hop === hop && (now - toDate(n.timestamp).getTime()) < GROUP_WINDOW_MS
      )
      if (existing) {
        existing.targets = targets
        existing.hopDevices = hopDevices
        existing.timestamp = timestamp
        this.scheduleDismiss(existing.id)
        return
      }

      const id = this.nextId++
      this.notifications.push({ id, hop, hopDevices, targets, timestamp })
      this.scheduleDismiss(id)
    },

    remove(id) {
      const timers = getDismissTimers(this)
      const timer = timers.get(id)
      if (timer) {
        clearTimeout(timer)
        timers.delete(id)
      }
      this.notifications = this.notifications.filter(item => item.id !== id)
    },

    clearAll() {
      const timers = getDismissTimers(this)
      timers.forEach(timer => clearTimeout(timer))
      timers.clear()
      this.notifications = []
    }
  }
})
