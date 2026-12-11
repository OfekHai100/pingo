<template>
  <div class="w-full px-4 py-6">
    <div class="flex flex-col md:flex-row md:items-center md:justify-between gap-3 mb-4">
      <button class="btn-secondary" @click="router.push('/dashboard')">חזרה ללוחות הבקרה</button>
    </div>

    <div class="flex items-center justify-between gap-3 mb-4">
      <h1 class="text-lg font-semibold text-dark-text">{{ heading }} ({{ filteredDevices.length }})</h1>
      <button
        type="button"
        class="mute-filter-toggle"
        :class="{ 'mute-filter-toggle-active': hideMuted }"
        @click="hideMuted = !hideMuted"
      >
        <span class="mute-filter-toggle-track"><span class="mute-filter-toggle-knob"></span></span>
        <span class="mute-filter-toggle-label">הסתר מושתקים</span>
      </button>
    </div>

    <input
      v-model="search"
      type="text"
      class="form-input w-full mb-4"
      placeholder="חיפוש לפי שם, IP, פאנל או לוח..."
      autocomplete="off"
    >

    <div v-if="!groupedRows.length" class="card p-6 text-center text-dark-muted">לא נמצאו מכשירים</div>

    <div v-else class="card p-4">
      <div
        v-for="row in groupedRows"
        :key="row.key"
        class="py-2 px-2 border-b border-dark-border last:border-0"
        :class="{ 'device-row-critical': row.isCritical }"
      >
        <div class="bidi-text text-dark-text">
          {{ row.ip || 'ללא כתובת IP' }}
          <span v-if="row.isCritical" class="critical-badge">קריטי</span>
        </div>
        <div v-if="row.deviceNames.length" class="text-xs text-dark-muted mt-1">
          התקן:
          <template v-for="(name, i) in row.deviceNames" :key="name">
            <span v-if="i > 0">, </span>
            <button class="name-link bidi-text" @click="navigateToDevice(row.deviceIds[i])">{{ name }}</button>
          </template>
        </div>
        <div v-if="row.dashboardNames.length" class="text-xs text-dark-muted mt-1">
          לוח:
          <template v-for="(name, i) in row.dashboardNames" :key="name">
            <span v-if="i > 0">, </span>
            <button class="name-link bidi-text" @click="navigateToDashboard(row.dashboardIds[i])">{{ name }}</button>
          </template>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { storeToRefs } from 'pinia'
import { useDashboardStore } from '../store/dashboard'

const route = useRoute()
const router = useRouter()
const { dashboards } = storeToRefs(useDashboardStore())

// This page is the drill-down behind a fleet-wide stat card on /dashboard: it
// reads directly from the already-loaded dashboard store (the same data the
// stat cards themselves are computed from), so it always matches those
// counters exactly and needs no separate backend call.
function normalizeStatus(status) {
  const value = String(status || 'UNKNOWN').toUpperCase()
  return value === 'UP' || value === 'DOWN' || value === 'FLICKERING' ? value : 'UNKNOWN'
}

const statusFilter = computed(() => {
  const s = String(route.query.status || '').toUpperCase()
  return ['UP', 'FLICKERING', 'DOWN'].includes(s) ? s : null
})
const criticalOnly = computed(() => route.query.critical === 'true')

const STATUS_LABELS = { UP: 'פעילים', FLICKERING: 'לא יציבים', DOWN: 'לא פעילים' }
const heading = computed(() => {
  const parts = []
  if (criticalOnly.value) parts.push('קריטיים')
  parts.push(statusFilter.value ? STATUS_LABELS[statusFilter.value] : 'כל ההתקנים')
  return parts.join(' ')
})

const allDevices = computed(() => {
  const out = []
  for (const dashboard of dashboards.value || []) {
    for (const panel of dashboard.panels || []) {
      for (const device of panel.devices || []) {
        out.push({
          ...device,
          dashboardId: dashboard.id,
          dashboardName: dashboard.name,
          panelId: panel.id,
          panelName: panel.name,
        })
      }
    }
  }
  return out
})

const hideMuted = ref(false)

const filteredDevices = computed(() => allDevices.value.filter(d => {
  if (statusFilter.value && normalizeStatus(d.status) !== statusFilter.value) return false
  if (criticalOnly.value && !d.is_critical) return false
  if (hideMuted.value && d.notifications_muted === true) return false
  return true
}))

const search = ref('')
const visibleDevices = computed(() => {
  const q = search.value.trim().toLowerCase()
  if (!q) return filteredDevices.value
  return filteredDevices.value.filter(d =>
    (d.name || '').toLowerCase().includes(q) ||
    (d.ip || '').toLowerCase().includes(q) ||
    (d.panelName || '').toLowerCase().includes(q) ||
    (d.dashboardName || '').toLowerCase().includes(q)
  )
})

// Groups the filtered device instances by IP (matching the down-devices
// drill-down's shape) so a shared IP appearing on multiple dashboards/panels
// shows as one row with all its device names and dashboards listed beneath,
// instead of one row per instance.
const groupedRows = computed(() => {
  const groups = new Map()
  for (const d of visibleDevices.value) {
    const key = d.ip || `device-${d.id}`
    if (!groups.has(key)) {
      groups.set(key, {
        key,
        ip: d.ip || null,
        isCritical: false,
        deviceNameMap: new Map(),
        dashboardNameMap: new Map(),
      })
    }
    const g = groups.get(key)
    if (d.is_critical) g.isCritical = true
    if (d.name) g.deviceNameMap.set(d.name, d.id)
    if (d.dashboardName) g.dashboardNameMap.set(d.dashboardName, d.dashboardId)
  }
  return Array.from(groups.values())
    .map(g => {
      const deviceNames = Array.from(g.deviceNameMap.keys()).sort()
      const dashboardNames = Array.from(g.dashboardNameMap.keys()).sort()
      return {
        key: g.key,
        ip: g.ip,
        isCritical: g.isCritical,
        deviceNames,
        deviceIds: deviceNames.map(n => g.deviceNameMap.get(n)),
        dashboardNames,
        dashboardIds: dashboardNames.map(n => g.dashboardNameMap.get(n)),
      }
    })
    .sort((a, b) => (a.ip || '').localeCompare(b.ip || ''))
})

function navigateToDevice(id) {
  if (id) router.push('/device/' + id)
}
function navigateToDashboard(id) {
  if (id) router.push('/panel/' + id)
}
</script>

<style scoped>
.device-row-critical {
  border-right: 4px solid #fb923c;
  background: rgba(251, 146, 60, 0.06);
}
.critical-badge {
  display: inline-block;
  margin-right: 0.4rem;
  padding: 0 0.4rem;
  border-radius: 9999px;
  font-size: 0.65rem;
  font-weight: 600;
  color: #fb923c;
  background: rgba(251, 146, 60, 0.15);
}

.mute-filter-toggle {
  display: inline-flex;
  align-items: center;
  gap: 0.45rem;
  padding: 0.28rem 0.6rem;
  font-size: 0.78rem;
  font-weight: 600;
  color: var(--color-dark-muted, #94a3b8);
  background: var(--color-dark-surface, #0f172a);
  border: 1px solid var(--color-dark-border, #2d2d2d);
  border-radius: 0.54rem;
  cursor: pointer;
  white-space: nowrap;
  flex-shrink: 0;
  transition: border-color 0.15s, color 0.15s;
}

.mute-filter-toggle:hover {
  border-color: rgb(96 165 250 / 0.5);
  color: var(--color-dark-text, #e2e8f0);
}

.mute-filter-toggle.mute-filter-toggle-active {
  border-color: rgb(96 165 250 / 0.7);
  color: rgb(96 165 250);
}

.mute-filter-toggle-track {
  position: relative;
  display: inline-block;
  width: 28px;
  height: 16px;
  flex-shrink: 0;
  border-radius: 9999px;
  background: rgb(100 116 139 / 0.4);
  direction: ltr;
  transition: background 0.15s;
}

.mute-filter-toggle-active .mute-filter-toggle-track {
  background: rgb(96 165 250 / 0.9);
}

.mute-filter-toggle-knob {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 12px;
  height: 12px;
  border-radius: 9999px;
  background: #fff;
  transition: transform 0.15s;
}

.mute-filter-toggle-active .mute-filter-toggle-knob {
  transform: translateX(12px);
}
</style>
