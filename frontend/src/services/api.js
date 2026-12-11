import axios from 'axios'
import { readStoredAuthToken, clearAuthToken } from '../utils/authToken'

// Endpoints that are reachable without a valid session — a 401 from one of
// these is an expected "bad credentials" response, not a session expiry, and
// must not trigger the global redirect-to-login below.
const PUBLIC_AUTH_PATHS = ['/auth/login', '/auth/register', '/auth/forgot-password']

function isPublicAuthRequest(url) {
  return typeof url === 'string' && PUBLIC_AUTH_PATHS.some(path => url.startsWith(path))
}

// Configure axios defaults
// Vite dev server proxies /api to backend on :8080
axios.defaults.baseURL = '/api'

// Add request interceptor for authentication
axios.interceptors.request.use(
  config => {
    const storedAuth = readStoredAuthToken()
    if (storedAuth?.token) {
      config.headers['Authorization'] = `Bearer ${storedAuth.token}`
    }
    return config
  },
  error => Promise.reject(error)
)

// Global session-expiry handling: every authenticated endpoint 401s once the
// 24h JWT expires, but without this, each in-flight/subsequent request just
// fails silently on its own — nothing ever tells the user their session
// ended or sends them back to /login. A page sitting idle past token expiry
// would otherwise show broken, unexplained failures until the user happens
// to navigate somewhere and the router guard (router/index.js) catches it.
// Exported (rather than an inline arrow passed straight to axios) so it can
// be unit-tested directly without fighting axios's interceptor internals.
export function handleResponseError(error) {
  if (error.response?.status === 401 && !isPublicAuthRequest(error.config?.url)) {
    clearAuthToken()
    if (window.location.pathname !== '/login') {
      window.location.href = '/login'
    }
  }
  return Promise.reject(error)
}

axios.interceptors.response.use(
  response => response,
  handleResponseError
)

// API service methods
const apiService = {
  // Auth
  login: (credentials, config = {}) => axios.post('/auth/login', credentials, config),
  register: (payload, config = {}) => axios.post('/auth/register', payload, config),
  getProfile: (config = {}) => axios.get('/auth/me', config),
  
  // Dashboards
  getDashboards: (config = {}) => axios.get('/dashboards', config),
  getDashboard: (id, config = {}) => axios.get(`/dashboards/${id}`, config),
  getDashboardSnapshot: (id, at, config = {}) => axios.get(`/dashboards/${id}/snapshot`, { ...config, params: { at } }),
  createDashboard: (payload, config = {}) => axios.post('/dashboards', payload, config),
  updateDashboard: (id, payload, config = {}) => axios.patch(`/dashboards/${id}`, payload, config),
  updateDashboardNote: (id, payload, config = {}) => axios.patch(`/dashboards/${id}/note`, payload, config),
  updateDashboardNotifications: (id, payload, config = {}) => axios.patch(`/dashboards/${id}/notifications`, payload, config),
  reorderDashboardPanels: (id, payload, config = {}) => axios.patch(`/dashboards/${id}/panels/order`, payload, config),
  deleteDashboard: (id, config = {}) => axios.delete(`/dashboards/${id}`, config),
  
  // Panels
  getPanels: (config = {}) => axios.get('/panels', config),
  bulkDeletePanels: (panelIds, config = {}) => axios.delete('/panels/bulk', { ...config, data: { panel_ids: panelIds } }),
  bulkMovePanels: (panelIds, targetDashboardId, config = {}) => axios.patch('/panels/bulk-move', { panel_ids: panelIds, target_dashboard_id: targetDashboardId }, config),
  getPanel: (id, config = {}) => axios.get(`/panels/${id}`, config),
  createPanel: (payload, config = {}) => axios.post('/panels', payload, config),
  copyPanel: (id, payload, config = {}) => axios.post(`/panels/${id}/copy`, payload, config),
  updatePanel: (id, payload, config = {}) => axios.patch(`/panels/${id}`, payload, config),
  updatePanelNote: (id, payload, config = {}) => axios.patch(`/panels/${id}/note`, payload, config),
  updatePanelNotifications: (id, payload, config = {}) => axios.patch(`/panels/${id}/notifications`, payload, config),
  updatePanelCritical: (id, payload, config = {}) => axios.patch(`/panels/${id}/critical`, payload, config),
  deletePanel: (id, config = {}) => axios.delete(`/panels/${id}`, config),
  
  // Devices
  getDevice: (id, config = {}) => axios.get(`/devices/${id}`, config),
  getDevicesByIP: (ip, config = {}) => axios.get(`/devices`, { ...config, params: { ip } }),
  getDeviceDetails: (id, config = {}) => axios.get(`/devices/${id}/details`, config),
  createDevice: (payload, config = {}) => axios.post('/devices', payload, config),
  updateDevice: (id, payload, config = {}) => axios.patch(`/devices/${id}`, payload, config),
  updateDeviceNote: (id, payload, config = {}) => axios.patch(`/devices/${id}/note`, payload, config),
  updateDeviceNotifications: (id, payload, config = {}) => axios.patch(`/devices/${id}/notifications`, payload, config),
  reorderPanelDevices: (payload, config = {}) => axios.patch('/devices/order', payload, config),
  bulkDeleteDevices: (deviceIds, config = {}) => axios.delete('/devices/bulk', { ...config, data: { device_ids: deviceIds } }),
  bulkMoveDevices: (deviceIds, targetPanelId, config = {}) => axios.patch('/devices/bulk-move', { device_ids: deviceIds, target_panel_id: targetPanelId }, config),
  bulkUpdateDeviceType: (deviceIds, type, config = {}) => axios.patch('/devices/bulk-type', { device_ids: deviceIds, type }, config),
  deleteDevice: (id, config = {}) => axios.delete(`/devices/${id}`, config),
  getDeviceSnapshot: (id, config = {}) => axios.get(`/targets/${id}/snapshot`, config),
  getDeviceRoute: (id, config = {}) => axios.get(`/targets/${id}/route`, config),
  getCriticalTargetIds: (config = {}) => axios.get('/targets/critical-ids', config),
  getMutedTargetIds: (config = {}) => axios.get('/targets/muted-ids', config),

  // Host network status (host's own gateway/domain connectivity vs. a
  // genuine all-devices-down outage) - initial snapshot; live updates arrive
  // over the host_network_status WebSocket message.
  getHostNetworkStatus: (config = {}) => axios.get('/host-network/status', config),
  // Persisted gateway/domain-controller status transitions (separate from
  // per-device status-history - see migration 057_host_network_history.sql).
  getHostNetworkHistory: (params = {}, config = {}) => axios.get('/host-network/history', { ...config, params }),

  // Topologies
  getTopologies: (config = {}) => axios.get('/topologies', config),
  getTopology: (id, config = {}) => axios.get(`/topologies/${id}`, config),
  createTopology: (payload, config = {}) => axios.post('/topologies', payload, config),
  // Auto-generates (or reuses) a topology for one correlated-outage event -
  // the "show topology" button on CorrelatedOutageCard.
  createOutageTopology: (payload, config = {}) => axios.post('/topologies/from-outage', payload, config),
  // Traces every node's IP and wires each to the nearest other node in the
  // same topology found along that route - the "auto-wire" button on a
  // manually-built (non auto-created) topology.
  autoWireTopology: (id, config = {}) => axios.post(`/topologies/${id}/auto-wire`, undefined, config),
  updateTopology: (id, payload, config = {}) => axios.patch(`/topologies/${id}`, payload, config),
  updateTopologyNote: (id, payload, config = {}) => axios.patch(`/topologies/${id}/note`, payload, config),
  // Pins/unpins an auto-created (correlated-outage) topology against the
  // backend's retention cleanup - mirrors saveSummary/unsaveSummary below.
  updateTopologySaved: (id, saved, config = {}) => axios.patch(`/topologies/${id}/save`, { saved }, config),
  deleteTopology: (id, config = {}) => axios.delete(`/topologies/${id}`, config),
  createTopologyNode: (payload, config = {}) => axios.post('/topology-nodes', payload, config),
  updateTopologyNode: (id, payload, config = {}) => axios.patch(`/topology-nodes/${id}`, payload, config),
  updateTopologyNodePosition: (id, payload, config = {}) => axios.patch(`/topology-nodes/${id}/position`, payload, config),
  deleteTopologyNode: (id, config = {}) => axios.delete(`/topology-nodes/${id}`, config),
  createTopologyEdge: (payload, config = {}) => axios.post('/topology-edges', payload, config),
  updateTopologyEdge: (id, payload, config = {}) => axios.patch(`/topology-edges/${id}`, payload, config),
  deleteTopologyEdge: (id, config = {}) => axios.delete(`/topology-edges/${id}`, config),
  createTopologyBlock: (payload, config = {}) => axios.post('/topology-blocks', payload, config),
  updateTopologyBlock: (id, payload, config = {}) => axios.patch(`/topology-blocks/${id}`, payload, config),
  updateTopologyBlockGeometry: (id, payload, config = {}) => axios.patch(`/topology-blocks/${id}/geometry`, payload, config),
  deleteTopologyBlock: (id, config = {}) => axios.delete(`/topology-blocks/${id}`, config),
  searchDevices: (query, config = {}) => axios.get('/devices', { ...config, params: { search: query } }),

  // Password management
  changePassword: (payload, config = {}) => axios.patch('/auth/password', payload, config),
  forgotPassword: (payload, config = {}) => axios.post('/auth/forgot-password', payload, config),
  getPasswordResetRequests: (config = {}) => axios.get('/admin/password-reset-requests', config),
  approvePasswordReset: (id, payload, config = {}) => axios.post(`/admin/password-reset-requests/${id}/approve`, payload, config),
  denyPasswordReset: (id, config = {}) => axios.post(`/admin/password-reset-requests/${id}/deny`, undefined, config),
  getRegistrationHistory: (config = {}) => axios.get('/admin/registration-history', config),
  getPasswordResetHistory: (config = {}) => axios.get('/admin/password-reset-history', config),

  // Users (share picker)
  getUsers: (config = {}) => axios.get('/users', config),

  // Shares
  getDashboardShares: (id, config = {}) => axios.get(`/dashboards/${id}/shares`, config),
  createDashboardShare: (id, payload, config = {}) => axios.post(`/dashboards/${id}/shares`, payload, config),
  deleteDashboardShare: (id, shareId, config = {}) => axios.delete(`/dashboards/${id}/shares/${shareId}`, config),
  getPanelShares: (id, config = {}) => axios.get(`/panels/${id}/shares`, config),
  createPanelShare: (id, payload, config = {}) => axios.post(`/panels/${id}/shares`, payload, config),
  deletePanelShare: (id, shareId, config = {}) => axios.delete(`/panels/${id}/shares/${shareId}`, config),

  // Shared-with-me / my shares
  getSharedWithMe: (config = {}) => axios.get('/shared-with-me', config),
  getMyShares: (config = {}) => axios.get('/my-shares', config),

  // Runtime config (effective backend policy values the frontend must mirror)
  getConfig: (config = {}) => axios.get('/config', config),

  // Panel view preferences (personal display state, never WebSocket-broadcast)
  getPanelPreferences: (dashboardId, config = {}) => axios.get(`/preferences/dashboards/${dashboardId}`, config),
  setPanelPreferences: (dashboardId, payload, config = {}) => axios.put(`/preferences/dashboards/${dashboardId}`, payload, config),

  // Admin
  getPendingRegistrations: (config = {}) => axios.get('/admin/registrations', config),
  approveRegistration: (id, config = {}) => axios.post(`/admin/registrations/${id}/approve`, undefined, config),
  rejectRegistration: (id, config = {}) => axios.post(`/admin/registrations/${id}/reject`, undefined, config),
  getAdminUsers: (config = {}) => axios.get('/admin/users', config),
  promoteUser: (id, body, config = {}) => axios.post(`/admin/users/${id}/promote`, body, config),
  deleteAdminUser: (id, body, config = {}) => axios.post(`/admin/users/${id}/delete`, body, config),
  getAdminProbeConfig: (config = {}) => axios.get('/admin/probe-config', config),
  getDockerVolumes: (config = {}) => axios.get('/admin/docker-volumes', config),
  patchDockerVolumes: (body, config = {}) => axios.patch('/admin/docker-volumes', body, config),
  getAlertSettings: (config = {}) => axios.get('/admin/alert-settings', config),
  putAlertSettings: (body, config = {}) => axios.put('/admin/alert-settings', body, config),
  testChatAlert: (body, config = {}) => axios.post('/admin/alert-settings/test-chat', body, config),
  testEmailAlert: (body, config = {}) => axios.post('/admin/alert-settings/test-email', body, config),

  // Alerts
  getAlerts: (params = {}, config = {}) => axios.get('/alerts', { ...config, params }),
  getStatusChangeSummary: (params = {}, config = {}) => axios.get('/alerts/summary', { ...config, params }),
  getRecoveryTrend: (params = {}, config = {}) => axios.get('/analytics/recovery-trend', { ...config, params }),
  getDailyStatusCounts: (params = {}, config = {}) => axios.get('/analytics/daily-status-counts', { ...config, params }),
  getOutageHeatmap: (params = {}, config = {}) => axios.get('/analytics/outage-heatmap', { ...config, params }),
  getShiftTypeComparison: (params = {}, config = {}) => axios.get('/analytics/shift-type-comparison', { ...config, params }),
  getDurationDistribution: (params = {}, config = {}) => axios.get('/analytics/duration-distribution', { ...config, params }),
  getSlowestRecovery: (params = {}, config = {}) => axios.get('/analytics/slowest-recovery', { ...config, params }),
  getIncidentsByDashboard: (params = {}, config = {}) => axios.get('/analytics/incidents-by-dashboard', { ...config, params }),
  getStabilityByCriticality: (params = {}, config = {}) => axios.get('/analytics/stability-by-criticality', { ...config, params }),

  // Status history (paginated, server-side filtered)
  getStatusHistory: (params = {}, config = {}) => {
    const qs = new URLSearchParams()
    for (const [key, value] of Object.entries(params)) {
      if (Array.isArray(value)) {
        value.forEach(v => qs.append(key, v))
      } else if (value !== undefined && value !== null && value !== '') {
        qs.set(key, String(value))
      }
    }
    const query = qs.toString()
    return axios.get(query ? `/status-history?${query}` : '/status-history', config)
  },
  // Drill-down device list behind a "went down" counter on /status-history.
  getDownDevices: (params = {}, config = {}) => {
    const qs = new URLSearchParams()
    for (const [key, value] of Object.entries(params)) {
      if (Array.isArray(value)) {
        value.forEach(v => qs.append(key, v))
      } else if (value !== undefined && value !== null && value !== '') {
        qs.set(key, String(value))
      }
    }
    return axios.get(`/status-history/down-devices?${qs.toString()}`, config)
  },
  // Drill-down correlated-outage event list behind the "תקלה משותפת" button on /status-history.
  getCorrelatedOutages: (params = {}, config = {}) => {
    const qs = new URLSearchParams()
    for (const [key, value] of Object.entries(params)) {
      if (Array.isArray(value)) {
        value.forEach(v => qs.append(key, v))
      } else if (value !== undefined && value !== null && value !== '') {
        qs.set(key, String(value))
      }
    }
    return axios.get(`/status-history/correlated-outages?${qs.toString()}`, config)
  },
  getNetworkSummary: (from, to, excludeMuted = false, config = {}) =>
    axios.get('/network-summary', { ...config, params: { from, to, ...(excludeMuted ? { exclude_muted: 'true' } : {}) } }),
  exportNetworkSummary: (from, to, excludeMuted = false, extraFilters = {}, config = {}) =>
    axios.get('/network-summary/export', { ...config, responseType: 'blob', params: { from, to, ...(excludeMuted ? { exclude_muted: 'true' } : {}), ...extraFilters } }),
  listSummaryNotes: (from, to, config = {}) =>
    axios.get('/network-summary/notes', { ...config, params: { from, to } }),
  getSummaryNote: (from, to, config = {}) =>
    axios.get('/network-summary/note', { ...config, params: { from, to } }),
  upsertSummaryNote: (from, to, content, config = {}) =>
    axios.put('/network-summary/note', { content }, { ...config, params: { from, to } }),
  listSavedSummaries: (config = {}) =>
    axios.get('/network-summary/saved', config),
  saveSummary: (from, to, type, config = {}) =>
    axios.put('/network-summary/saved', {}, { ...config, params: { from, to, type } }),
  unsaveSummary: (from, to, type, config = {}) =>
    axios.delete('/network-summary/saved', { ...config, params: { from, to, type } }),
  getChangeHistory: (params = {}, config = {}) => axios.get('/logs/history', { ...config, params }),
  acknowledgeAlert: (id, config = {}) => axios.post(`/logs`, {
    entity_type: 'alert',
    entity_id: id,
    action_type: 'alert_ack'
  }, config),

  // Grafana embed access/configuration check.
  // Pass targetId > 0 for device-specific access; omit or pass 0 for network-wide.
  bootstrapGrafanaEmbed: (targetId = 0, config = {}) => {
    const params = targetId > 0 ? { target_id: targetId } : {}
    return axios.get(`/grafana/embed`, { ...config, params })
  },

  // Device analytics
  getDeviceAnalyticsTimeseries: (params = {}, config = {}) =>
    axios.get('/analytics/timeseries', { ...config, params }),
  getDeviceAnalyticsSummary: (id, params = {}, config = {}) =>
    axios.get(`/analytics/device/${id}/summary`, { ...config, params }),
  getDevicePromSummary: (id, config = {}) =>
    axios.get(`/analytics/device/${id}/prom-summary`, config),

  // Incident workflow
  getIncident: (id, config = {}) => axios.get(`/analytics/incidents/${id}`, config),
  updateIncident: (id, payload, config = {}) => axios.patch(`/analytics/incidents/${id}`, payload, config),
}

export default apiService
