import { defineStore } from 'pinia'
import apiService from '../services/api'
import websocketService from '../services/websocket'
import { useStatusNotificationsStore } from './statusNotifications'
import {
  clearAuthToken,
  readStoredAuthToken,
  storeAuthToken,
} from '../utils/authToken'

export const useAuthStore = defineStore('auth', {
  state: () => {
    const storedAuth = readStoredAuthToken()

    return {
      user: null,
      token: storedAuth?.token || null,
      tokenExp: storedAuth?.expMs || null,
      loading: false,
      error: null
    }
  },
  
  getters: {
    isAuthenticated: (state) => Boolean(state.token),
    isAdmin: (state) => state.user?.role === 'admin',
    username: (state) => state.user?.username
  },
  
  actions: {
    setSession(token, user) {
      const storedAuth = storeAuthToken(token)
      if (!storedAuth) {
        this.logout()
        return false
      }

      this.token = storedAuth.token
      this.tokenExp = storedAuth.expMs
      this.user = user
      return true
    },

    ensureSessionFresh() {
      const storedAuth = readStoredAuthToken()
      if (!storedAuth) {
        this.user = null
        this.token = null
        this.tokenExp = null
        return false
      }

      this.token = storedAuth.token
      this.tokenExp = storedAuth.expMs
      return true
    },

    async login(username, password) {
      this.loading = true
      this.error = null
      
      try {
        const response = await apiService.login({ username, password })
        const ok = this.setSession(response.data.token, response.data.user)
        if (!ok) {
          this.error = 'תגובת ההתחברות לא כללה אסימון תקף'
          return false
        }
        
        // Token will be handled by apiService interceptors
        
        // Connect to WebSocket after successful login
        websocketService.connect()
        
        return true
      } catch (error) {
        this.error = error.response?.data?.error || error.response?.data?.message || 'ההתחברות נכשלה'
        return false
      } finally {
        this.loading = false
      }
    },

    async register(username, password, note = '') {
      this.loading = true
      this.error = null

      try {
        const response = await apiService.register({ username, password, note })
        return {
          ok: true,
          message: response.data?.message || null,
        }
      } catch (error) {
        this.error = error.response?.data?.error || error.response?.data?.message || 'ההרשמה נכשלה'
        return {
          ok: false,
          message: null,
        }
      } finally {
        this.loading = false
      }
    },
    
    logout() {
      const statusNotificationsStore = useStatusNotificationsStore()
      this.user = null
      this.token = null
      this.tokenExp = null
      clearAuthToken()
      statusNotificationsStore.clearAll()
      // Disconnect WebSocket on logout
      websocketService.disconnect()
    },
    
    async checkAuth() {
      if (!this.ensureSessionFresh()) return false
      
      try {
        // Token will be handled by apiService interceptors
        
        // Verify token validity
        const tokenAtRequestStart = this.token
        const response = await apiService.getProfile()
        if (!this.ensureSessionFresh() || this.token !== tokenAtRequestStart) return false
        this.user = response.data
        return true
      } catch {
        return false
      }
    }
  }
})
