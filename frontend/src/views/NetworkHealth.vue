<template>
  <div class="w-full px-4 py-6">
    <!-- Header -->
    <div class="flex flex-col md:flex-row md:items-center md:justify-between gap-3 mb-4">
      <div>
        <h1 class="text-2xl font-bold text-dark-text">בריאות הרשת</h1>
        <p class="text-sm text-dark-muted mt-1">תצוגת מצב כולל עם ניתוח אירועים ומגמות</p>
      </div>
      <div class="flex items-center gap-2">
        <a
          v-if="grafanaEmbedAvailable"
          :href="openInGrafanaUrl"
          target="_blank"
          rel="noopener noreferrer"
          class="btn-primary text-sm"
        >פתח ב-Grafana</a>
        <button class="btn-secondary" @click="$router.back()">חזרה</button>
      </div>
    </div>

    <!-- Scope filters (application controls — map names to numeric Grafana variables) -->
    <div class="bg-dark-card border border-dark-border rounded-lg p-3 mb-4 flex flex-wrap items-center gap-4">
      <span class="text-xs font-semibold text-dark-muted shrink-0">סינון תצוגה</span>

      <!-- Dashboard filter -->
      <div class="flex items-center gap-2">
        <label class="text-xs text-dark-muted">לוח:</label>
        <select
          v-model="selectedDashboardId"
          class="bg-dark-surface border border-dark-border rounded px-2 py-1 text-sm text-dark-text"
          @change="onDashboardChange"
        >
          <option value="">כל הלוחות</option>
          <option v-for="d in dashboards" :key="d.id" :value="String(d.id)">{{ d.name }}</option>
        </select>
      </div>

      <!-- Panel filter (shown only when a dashboard is selected) -->
      <div v-if="selectedDashboardId && selectedDashboardPanels.length" class="flex items-center gap-2">
        <label class="text-xs text-dark-muted">פאנל:</label>
        <select
          v-model="selectedPanelId"
          class="bg-dark-surface border border-dark-border rounded px-2 py-1 text-sm text-dark-text"
        >
          <option value="">כל הפאנלים</option>
          <option v-for="p in selectedDashboardPanels" :key="p.id" :value="String(p.id)">{{ p.name }}</option>
        </select>
      </div>

      <div class="flex items-center gap-2">
        <label class="text-xs text-dark-muted">טווח:</label>
        <select
          v-model="selectedTimeRange"
          class="bg-dark-surface border border-dark-border rounded px-2 py-1 text-sm text-dark-text"
          data-testid="network-health-time-range"
        >
          <option v-for="range in grafanaTimeRanges" :key="range.value" :value="range.value">{{ range.label }}</option>
        </select>
      </div>

      <!-- Exclude muted addresses -->
      <label class="flex items-center gap-1.5 cursor-pointer select-none">
        <input
          v-model="excludeMuted"
          type="checkbox"
          class="rounded"
          data-testid="network-health-exclude-muted"
        >
        <span class="text-xs text-dark-muted">ללא כתובות מושתקות</span>
      </label>

      <!-- Critical only -->
      <label class="flex items-center gap-1.5 cursor-pointer select-none">
        <input
          v-model="criticalOnly"
          type="checkbox"
          class="rounded"
          data-testid="network-health-critical-only"
        >
        <span class="text-xs text-dark-muted">כתובות קריטיות בלבד</span>
      </label>

    </div>

    <!-- Grafana embed -->
    <div v-if="grafanaEmbedAvailable" class="bg-dark-card border border-dark-border rounded-lg overflow-hidden">
      <div v-if="embedError" class="p-4 text-red-400 text-sm">
        {{ embedError }}
      </div>
      <div v-else-if="!embedReady" class="p-4 flex items-center gap-3 text-dark-muted text-sm">
        <div class="animate-spin rounded-full h-4 w-4 border-b-2 border-blue-500"></div>
        <span>טוען מדדי רשת...</span>
      </div>
      <!-- dir="ltr": Grafana UI is LTR regardless of application locale -->
      <div v-else dir="ltr">
        <iframe
          :src="debouncedInsightsUrl"
          class="w-full border-0 network-health-iframe"
          title="לוח בריאות הרשת"
          referrerpolicy="no-referrer-when-downgrade"
          scrolling="no"
          data-testid="network-health-iframe"
          @load="hideGrafanaScrollbars"
        ></iframe>
      </div>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import apiService from '../services/api'

const GRAFANA_INSIGHTS_ENABLED = import.meta.env.VITE_GRAFANA_DEVICE_INSIGHTS_ENABLED === 'true'
const NETWORK_HEALTH_UID = import.meta.env.VITE_GRAFANA_NETWORK_HEALTH_UID || 'network-health'
const grafanaBaseUrl = import.meta.env.VITE_GRAFANA_BASE_URL
  ? import.meta.env.VITE_GRAFANA_BASE_URL.replace(/\/$/, '')
  : ''
const grafanaEmbedsEnabled = GRAFANA_INSIGHTS_ENABLED && Boolean(grafanaBaseUrl)

// Embed state
const embedReady = ref(false)
const embedError = ref(null)
const embedUnavailable = ref(false)
const grafanaEmbedAvailable = computed(() => grafanaEmbedsEnabled && !embedUnavailable.value)

// Scope filter state
const dashboards = ref([])
const selectedDashboardId = ref('')
const selectedPanelId = ref('')
const selectedTimeRange = ref('1h')
const selectedDashboardData = ref(null)
const excludeMuted = ref(true)
const mutedTargetIds = ref([])
const criticalOnly = ref(false)
const criticalTargetIds = ref([])
const grafanaTimeRanges = [
  { value: '1h', label: 'שעה אחרונה', from: 'now-1h', to: 'now' },
  { value: '6h', label: '6 שעות אחרונות', from: 'now-6h', to: 'now' },
  { value: '12h', label: '12 שעות אחרונות', from: 'now-12h', to: 'now' },
  { value: '24h', label: '24 שעות אחרונות', from: 'now-24h', to: 'now' },
  { value: '7d', label: '7 ימים אחרונים', from: 'now-7d', to: 'now' },
  { value: '14d', label: '14 ימים אחרונים', from: 'now-14d', to: 'now' },
  { value: '30d', label: '30 ימים אחרונים', from: 'now-30d', to: 'now' },
]

const selectedTimeRangeConfig = computed(() => (
  grafanaTimeRanges.find(range => range.value === selectedTimeRange.value) || grafanaTimeRanges[0]
))

// Target IDs resolved from the selected scope (empty = all visible).
// The Grafana variable scope_targets is set to this pipe-separated list.
const scopeTargetIds = computed(() => {
  if (!selectedDashboardId.value || !selectedDashboardData.value) return []
  const panels = selectedDashboardData.value.panels || []
  if (selectedPanelId.value) {
    // Single panel scope
    const panel = panels.find(p => String(p.id) === selectedPanelId.value)
    if (!panel) return []
    return (panel.devices || []).map(d => d.target_id).filter(Boolean)
  }
  // Whole dashboard scope
  return panels.flatMap(p => (p.devices || []).map(d => d.target_id)).filter(Boolean)
})

const selectedDashboardPanels = computed(() => {
  if (!selectedDashboardData.value) return []
  return (selectedDashboardData.value.panels || []).map(p => ({ id: p.id, name: p.name }))
})

// Grafana variable: pipe-separated numeric IDs or ".*" for all visible.
const scopeTargetsVar = computed(() => {
  const ids = scopeTargetIds.value
  if (!ids.length) return '.*'
  const unique = [...new Set(ids)].sort((a, b) => a - b)
  return unique.join('|')
})

// excluded_targets: pipe-separated muted IDs when toggle is on; "^$" = no-op.
const excludedTargetsVar = computed(() => {
  if (!excludeMuted.value || !mutedTargetIds.value.length) return '^$'
  return mutedTargetIds.value.join('|')
})

// critical_targets: pipe-separated critical IDs when toggle is on; ".*" = all.
const criticalTargetsVar = computed(() => {
  if (!criticalOnly.value || !criticalTargetIds.value.length) return '.*'
  return criticalTargetIds.value.join('|')
})

const grafanaInsightsUrl = computed(() => {
  if (!embedReady.value) return ''
  const params = new URLSearchParams({
    orgId: '1',
    from: selectedTimeRangeConfig.value.from,
    to: selectedTimeRangeConfig.value.to,
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'browser',
    theme: 'dark',
    kiosk: 'tv',
    refresh: '10s',
    'var-scope_targets': scopeTargetsVar.value,
    'var-excluded_targets': excludedTargetsVar.value,
    'var-critical_targets': criticalTargetsVar.value,
  })
  return `${grafanaBaseUrl}/d/${NETWORK_HEALTH_UID}/network-health?${params.toString()}`
})

// Debounced so a burst of reactive updates (e.g. a dashboard filter change
// resolving its id list asynchronously) collapses into a single iframe
// navigation, instead of reloading the embed mid-load and tripping Grafana's
// own internal performance instrumentation (loadDashboardScene marks).
const debouncedInsightsUrl = ref('')
let insightsUrlDebounceTimer = null
watch(grafanaInsightsUrl, (url) => {
  clearTimeout(insightsUrlDebounceTimer)
  if (!url) {
    debouncedInsightsUrl.value = ''
    return
  }
  insightsUrlDebounceTimer = setTimeout(() => {
    debouncedInsightsUrl.value = url
  }, 300)
}, { immediate: true })

onBeforeUnmount(() => clearTimeout(insightsUrlDebounceTimer))

const openInGrafanaUrl = computed(() => {
  const params = new URLSearchParams({
    orgId: '1',
    from: selectedTimeRangeConfig.value.from,
    to: selectedTimeRangeConfig.value.to,
    refresh: '10s',
    'var-scope_targets': scopeTargetsVar.value,
    'var-excluded_targets': excludedTargetsVar.value,
    'var-critical_targets': criticalTargetsVar.value,
  })
  return `${grafanaBaseUrl}/d/${NETWORK_HEALTH_UID}/network-health?${params.toString()}`
})

async function bootstrap() {
  if (!grafanaEmbedsEnabled) return
  embedReady.value = false
  embedError.value = null
  embedUnavailable.value = false
  try {
    await apiService.bootstrapGrafanaEmbed(0) // 0 = network-wide, no specific target check
    embedReady.value = true
  } catch (err) {
    const status = err?.response?.status
    if (status === 501) {
      // Grafana not configured — show nothing (feature off)
      embedError.value = null
      embedReady.value = false
      embedUnavailable.value = true
    } else {
      embedError.value = 'שגיאה בטעינת לוח Grafana. ודא שה-Grafana פועל ומוגדר.'
    }
  }
}

async function loadDashboards() {
  try {
    const res = await apiService.getDashboards()
    dashboards.value = res.data || []
  } catch {
    // Non-fatal: filter just won't populate
  }
}

async function loadMutedTargetIds() {
  try {
    const res = await apiService.getMutedTargetIds()
    mutedTargetIds.value = res.data?.target_ids ?? []
  } catch {
    // Non-fatal: exclude-muted filter stays inactive
  }
}

async function loadCriticalTargetIds() {
  try {
    const res = await apiService.getCriticalTargetIds()
    criticalTargetIds.value = res.data?.target_ids ?? []
  } catch {
    // Non-fatal: critical-only filter stays inactive
  }
}

watch(excludeMuted, (val) => { if (val) loadMutedTargetIds() })
watch(criticalOnly, (val) => { if (val) loadCriticalTargetIds() })

async function onDashboardChange() {
  selectedPanelId.value = ''
  selectedDashboardData.value = null
  if (!selectedDashboardId.value) return
  try {
    const res = await apiService.getDashboard(selectedDashboardId.value)
    selectedDashboardData.value = res.data
  } catch {
    // Non-fatal: panel filter won't populate
  }
}

function hideGrafanaScrollbars(event) {
  try {
    const doc = event.target?.contentDocument || event.target?.contentWindow?.document
    if (!doc) return
    if (doc.documentElement) doc.documentElement.style.overflow = 'hidden'
    if (doc.body) doc.body.style.overflow = 'hidden'
  } catch {
    // Cross-origin direct Grafana embeds cannot be styled from the parent page.
  }
}

onMounted(async () => {
  const tasks = [bootstrap(), loadDashboards()]
  if (excludeMuted.value) tasks.push(loadMutedTargetIds())
  if (criticalOnly.value) tasks.push(loadCriticalTargetIds())
  await Promise.all(tasks)
})
</script>

<style scoped>
.network-health-iframe {
  height: 2050px;
  max-height: 2050px;
  min-height: calc(100dvh - 8rem);
  display: block;
  overflow: hidden;
}

@media (max-width: 900px) {
  .network-health-iframe {
    height: 3000px;
    max-height: 3000px;
  }
}
</style>
