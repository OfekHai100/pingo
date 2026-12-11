import { defineStore } from 'pinia'
import { useAuthStore } from './auth'

export const useAdminStore = defineStore('admin', {
  state: () => ({
    pendingResetCount:         0,
    pendingRegistrationCount:  0,
    lastResetRequester:        null,
  }),

  getters: {
    totalPendingCount: (state) => state.pendingResetCount + state.pendingRegistrationCount,
  },

  actions: {
    setInitialCounts(registrations, resets) {
      this.pendingRegistrationCount = registrations
      this.pendingResetCount        = resets
    },

    onPasswordResetRequest(username) {
      const authStore = useAuthStore()
      if (!authStore.isAdmin) return
      this.pendingResetCount++
      this.lastResetRequester = username
    },

    onNewRegistration() {
      const authStore = useAuthStore()
      if (!authStore.isAdmin) return
      this.pendingRegistrationCount++
    },

    clearResetBadge() {
      this.pendingResetCount  = 0
      this.lastResetRequester = null
    },

    clearAllBadges() {
      this.pendingResetCount         = 0
      this.pendingRegistrationCount  = 0
      this.lastResetRequester        = null
    },
  },
})
