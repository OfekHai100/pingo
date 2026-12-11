import { defineStore } from 'pinia'
import apiService from '../services/api'

// Reasons mirror backend/internal/hostnet's Reason type.
export const HOST_NETWORK_REASON_NORMAL = 'normal'
export const HOST_NETWORK_REASON_GATEWAY = 'gateway'
export const HOST_NETWORK_REASON_DOMAIN = 'domain'
export const HOST_NETWORK_REASON_MASSIVE_OUTAGE = 'massive_outage'

// Status values mirror domain.StatusUp/Flickering/Down/Unknown - the gateway
// and domain controller are monitored through the exact same state machine
// as any real device, so they share its status vocabulary.
export const HOST_NETWORK_STATUS_UP = 'UP'
export const HOST_NETWORK_STATUS_FLICKERING = 'FLICKERING'
export const HOST_NETWORK_STATUS_DOWN = 'DOWN'
export const HOST_NETWORK_STATUS_UNKNOWN = 'UNKNOWN'

export const useHostNetworkStatusStore = defineStore('hostNetworkStatus', {
  state: () => ({
    active: false,
    reason: HOST_NETWORK_REASON_NORMAL,
    gatewayIp: '',
    // Granular per-check fields - refreshed every monitor tick (unlike
    // `reason`, which is debounced further on top), so the live indicators
    // they drive react immediately instead of lagging behind the banner.
    gatewayStatus: HOST_NETWORK_STATUS_UNKNOWN,
    domainJoined: false,
    domainName: '',
    domainChecked: false,
    domainStatus: HOST_NETWORK_STATUS_UNKNOWN,
    affectedDeviceCount: 0,
    totalDeviceCount: 0,
    checkedAt: null,
    loaded: false
  }),

  getters: {
    // Only worth showing a banner once the monitor has actually run and
    // found something other than normal - inactive (disabled/unsupported)
    // and confirmed-normal both render nothing.
    isVisible: (state) => state.active && state.reason !== HOST_NETWORK_REASON_NORMAL
  },

  actions: {
    async fetchInitial() {
      try {
        const { data } = await apiService.getHostNetworkStatus()
        this.applySnapshot(data)
      } catch {
        // Host-network status is a secondary, best-effort banner - a failed
        // initial fetch just means no banner until the next WS push.
      } finally {
        this.loaded = true
      }
    },

    applySnapshot(data) {
      if (!data) return
      this.active = !!data.active
      this.reason = data.reason || HOST_NETWORK_REASON_NORMAL
      this.gatewayIp = data.gatewayIp || ''
      this.gatewayStatus = data.gatewayStatus || HOST_NETWORK_STATUS_UNKNOWN
      this.domainJoined = !!data.domainJoined
      this.domainName = data.domainName || ''
      this.domainChecked = !!data.domainChecked
      this.domainStatus = data.domainStatus || HOST_NETWORK_STATUS_UNKNOWN
      this.affectedDeviceCount = data.affectedDeviceCount || 0
      this.totalDeviceCount = data.totalDeviceCount || 0
      this.checkedAt = data.checkedAt ? new Date(data.checkedAt) : null
    },

    addFromWebSocket(payload) {
      if (!payload) return
      this.active = true
      this.reason = payload.host_network_reason || HOST_NETWORK_REASON_NORMAL
      this.gatewayIp = payload.host_network_gateway_ip || ''
      this.gatewayStatus = payload.host_network_gateway_status || HOST_NETWORK_STATUS_UNKNOWN
      this.domainJoined = !!payload.host_network_domain_joined
      this.domainName = payload.host_network_domain_name || ''
      this.domainChecked = !!payload.host_network_domain_checked
      this.domainStatus = payload.host_network_domain_status || HOST_NETWORK_STATUS_UNKNOWN
      this.affectedDeviceCount = payload.affected_device_count || 0
      this.totalDeviceCount = payload.total_device_count || 0
      this.checkedAt = payload.timestamp ? new Date(payload.timestamp) : new Date()
    }
  }
})
