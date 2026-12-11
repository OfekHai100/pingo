import { useDashboardStore } from '../store/dashboard'
import { useAlertStore } from '../store/alerts'
import { useStatusNotificationsStore } from '../store/statusNotifications'
import { useCorrelatedOutageNotificationsStore } from '../store/correlatedOutageNotifications'
import { useHostNetworkStatusStore } from '../store/hostNetworkStatus'
import { useAdminStore } from '../store/admin'
import { useTopologyStore } from '../store/topology'
import apiService from './api'
import { readStoredAuthToken } from '../utils/authToken'

class WebSocketService {
  constructor() {
    this.socket = null
    this.isConnected = false
    this.isConnecting = false
    this.shouldReconnect = true
    this.reconnectAttempts = 0
    this.reconnectBaseDelayMs = 3000
    this.reconnectMaxDelayMs = 30000
    this.reconnectJitterMs = 2000
    this.subscribedDashboards = new Set()
    this.allDashboardsSynced = false
    this.storageListener = null
    // Guards the post-reconnect REST reconciliation (see onopen below) against
    // flapping connections: on a flaky network, repeated reconnect cycles would
    // otherwise each trigger a full fetchDashboards() — a GET /dashboards plus
    // one GET /dashboards/:id per dashboard — hammering the backend precisely
    // when it's struggling.
    this.lastReconciliationAt = 0
    this.reconciliationMinIntervalMs = 15000
  }

  init() {
    this.addStorageListener()

    // Initialize WebSocket connection when user is authenticated
    const storedAuth = readStoredAuthToken()
    if (storedAuth?.token) {
      this.connect()
    }
  }

  addStorageListener() {
    if (this.storageListener) return

    this.storageListener = (event) => {
      if (event.key === 'token') {
        if (event.newValue) {
          this.connect()
        } else {
          this.disconnect()
        }
      }
    }

    window.addEventListener('storage', this.storageListener)
  }

  removeStorageListener() {
    if (!this.storageListener) return

    window.removeEventListener('storage', this.storageListener)
    this.storageListener = null
  }

  connect() {
    this.addStorageListener()

    const token = readStoredAuthToken()?.token
    if (!token) return
    if (this.isConnected || this.isConnecting) return

    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    const wsUrl = `${protocol}//${window.location.host}/ws${token ? '?token=' + token : ''}`

    this.shouldReconnect = true
    this.isConnecting = true
    this.socket = new WebSocket(wsUrl)

    this.socket.onopen = () => {
      console.log('WebSocket connected')
      this.isConnecting = false
      this.isConnected = true
      const wasReconnect = this.reconnectAttempts > 0
      this.reconnectAttempts = 0

      // Resubscribe to previously subscribed dashboards
      this.subscribedDashboards.forEach(dashboardId => {
        this.subscribeToDashboard(dashboardId)
      })
      this.syncAllUserDashboards()

      // After a reconnect, do an immediate REST reconciliation to catch any
      // status changes that arrived while the WebSocket was disconnected.
      // Debounced: on a flapping connection, only the first reconnect in each
      // reconciliationMinIntervalMs window triggers the (expensive, N+1) fetch.
      if (wasReconnect) {
        const now = Date.now()
        if (now - this.lastReconciliationAt >= this.reconciliationMinIntervalMs) {
          this.lastReconciliationAt = now
          const dashboardStore = useDashboardStore()
          dashboardStore.fetchDashboards().catch(() => {})
        }
      }
    }

    this.socket.onmessage = (event) => {
      try {
        const data = JSON.parse(event.data)
        this.handleMessage(data)
      } catch (error) {
        console.error('Error parsing WebSocket message:', error)
      }
    }

    this.socket.onclose = () => {
      this.isConnecting = false
      this.isConnected = false
      this.allDashboardsSynced = false
      if (this.shouldReconnect && readStoredAuthToken()?.token) {
        this.reconnect()
      }
    }

    this.socket.onerror = (error) => {
      console.error('WebSocket error:', error)
      this.socket.close()
    }
  }

  reconnect() {
    if (!this.shouldReconnect || !readStoredAuthToken()?.token) return

    this.reconnectAttempts++
    const exponentialDelay = this.reconnectBaseDelayMs * (2 ** (this.reconnectAttempts - 1))
    const delay = Math.min(this.reconnectMaxDelayMs, exponentialDelay) +
      Math.floor(Math.random() * this.reconnectJitterMs)
    console.log(`Attempting to reconnect (attempt ${this.reconnectAttempts}) in ${delay}ms...`)

    setTimeout(() => {
      this.connect()
    }, delay)
  }

  disconnect() {
    this.shouldReconnect = false
    this.isConnecting = false
    // Deliberately does NOT remove the storage listener: it's the only thing
    // that notices a subsequent login from another tab (the 'storage' event
    // on the shared token key) and calls connect() again. Removing it here
    // meant a later cross-tab login could never reconnect this tab until a
    // full page reload. addStorageListener() already guards against
    // duplicate registration, so leaving it attached is safe.
    if (this.socket) {
      this.socket.close()
      this.socket = null
      this.isConnected = false
      this.allDashboardsSynced = false
      this.subscribedDashboards.clear()
      console.log('WebSocket disconnected')
    }
  }

  async syncAllUserDashboards() {
    if (!this.isConnected || this.allDashboardsSynced) return
    try {
      const response = await apiService.getDashboards()
      const dashboards = Array.isArray(response.data) ? response.data : []
      dashboards.forEach((d) => {
        if (d?.id != null) {
          this.subscribeToDashboard(d.id)
        }
      })
      this.allDashboardsSynced = true
    } catch (error) {
      console.error('Failed to sync dashboard subscriptions:', error)
    }
  }

  subscribeToDashboard(dashboardId) {
    if (!this.isConnected) {
      this.subscribedDashboards.add(dashboardId)
      this.connect()
      return
    }

    this.subscribedDashboards.add(dashboardId)
    this.socket.send(JSON.stringify({
      type: 'subscribe',
      dashboard_id: dashboardId
    }))
  }

  unsubscribeFromDashboard(dashboardId) {
    this.subscribedDashboards.delete(dashboardId)
    if (!this.isConnected) return

    this.socket.send(JSON.stringify({
      type: 'unsubscribe',
      dashboard_id: dashboardId
    }))
  }

  handleMessage(data) {
    const dashboardStore = useDashboardStore()
    const alertStore = useAlertStore()
    const statusNotificationsStore = useStatusNotificationsStore()
    const correlatedOutageNotificationsStore = useCorrelatedOutageNotificationsStore()
    const hostNetworkStatusStore = useHostNetworkStatusStore()

    switch (data.type) {
      case 'device_status_change':
        dashboardStore.updateDeviceStatus(data.device_id, data.new_status, data.quality)
        useTopologyStore().updateLinkedDeviceStatus(data.device_id, data.new_status, data.quality)
        if (data.prev_status !== data.new_status && !data.notifications_muted) {
          statusNotificationsStore.addFromWebSocket(data)
        }
        break

      case 'correlated_outage':
        correlatedOutageNotificationsStore.addFromWebSocket(data)
        break

      case 'host_network_status':
        hostNetworkStatusStore.addFromWebSocket(data)
        break

      case 'alert':
        alertStore.addAlert({
          id: data.id,
          message: data.message,
          deviceId: data.device_id,
          deviceName: data.device_name,
          ip: data.ip || null,
          dashboardId: data.dashboard_id,
          dashboardName: data.dashboard_name,
          panelId: data.panel_id,
          panelName: data.panel_name,
          newStatus: data.new_status,
          prevStatus: data.prev_status,
          timestamp: new Date(data.timestamp),
          isCritical: data.isCritical,
          acknowledged: false,
          note: data.note || null
        })
        break

      case 'password_reset_request': {
        const adminStore = useAdminStore()
        adminStore.onPasswordResetRequest(data.message)
        break
      }

      default:
        console.log('Unknown message type:', data.type)
    }
  }
}

// Create a singleton instance
const websocketService = new WebSocketService()

export default websocketService
