<template>
  <div class="w-full px-4 py-6">
    <div class="flex flex-col md:flex-row md:items-center md:justify-between gap-3 mb-4">
      <button class="btn-secondary" @click="router.push('/status-history')">חזרה להיסטוריית סטטוס</button>
      <button class="btn-secondary" :disabled="loading" @click="fetchDevices">{{ $t('common.refresh') }}</button>
    </div>

    <h1 class="text-base leading-relaxed text-dark-text mb-6">{{ heading }}</h1>

    <div v-if="loading" class="flex justify-center items-center h-32">
      <div class="animate-spin rounded-full h-10 w-10 border-b-2 border-blue-500"></div>
    </div>

    <div v-else-if="error" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-4 rounded">
      <p>{{ error }}</p>
    </div>

    <div v-else-if="!rows.length" class="card p-6 text-center text-dark-muted">לא נמצאו מכשירים</div>

    <div v-else class="grid grid-cols-1 md:grid-cols-3 gap-4">
      <div class="card p-4">
        <h2 class="text-sm font-semibold text-green-400 mb-3">פעילים כרגע ({{ upRows.length }})</h2>
        <p v-if="!upRows.length" class="text-sm text-dark-muted">אין מכשירים</p>
        <div v-for="row in upRows" :key="row.targetId" class="py-2 px-2 border-b border-dark-border last:border-0" :class="{ 'device-row-critical': row.hasCriticalDevice }">
          <div class="bidi-text text-dark-text">
            {{ row.ip }}
            <span v-if="row.hasCriticalDevice" class="critical-badge">קריטי</span>
          </div>
          <div v-if="row.statusSince" class="text-xs text-dark-muted mt-1">
            בסטטוס זה מאז: {{ formatDateTime24(row.statusSince) }}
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

      <div class="card p-4">
        <h2 class="text-sm font-semibold text-yellow-300 mb-3">לא יציבים כרגע ({{ flickeringRows.length }})</h2>
        <p v-if="!flickeringRows.length" class="text-sm text-dark-muted">אין מכשירים</p>
        <div v-for="row in flickeringRows" :key="row.targetId" class="py-2 px-2 border-b border-dark-border last:border-0" :class="{ 'device-row-critical': row.hasCriticalDevice }">
          <div class="bidi-text text-dark-text">
            {{ row.ip }}
            <span v-if="row.hasCriticalDevice" class="critical-badge">קריטי</span>
          </div>
          <div v-if="row.statusSince" class="text-xs text-dark-muted mt-1">
            בסטטוס זה מאז: {{ formatDateTime24(row.statusSince) }}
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

      <div class="card p-4">
        <h2 class="text-sm font-semibold text-red-400 mb-3">לא פעילים כרגע ({{ downRows.length }})</h2>
        <p v-if="!downRows.length" class="text-sm text-dark-muted">אין מכשירים</p>
        <div v-for="row in downRows" :key="row.targetId" class="py-2 px-2 border-b border-dark-border last:border-0" :class="{ 'device-row-critical': row.hasCriticalDevice }">
          <div class="bidi-text text-dark-text">
            {{ row.ip }}
            <span v-if="row.hasCriticalDevice" class="critical-badge">קריטי</span>
          </div>
          <div v-if="row.statusSince" class="text-xs text-dark-muted mt-1">
            בסטטוס זה מאז: {{ formatDateTime24(row.statusSince) }}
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
  </div>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import apiService from '../services/api'
import { formatDateTime24 } from '../utils/dateTime'
import { createRequestAbortManager, isAbortError } from '../utils/requestAbort'
import { translateApiError } from '../utils/apiErrors'

const route = useRoute()
const router = useRouter()

const rows = ref([])
const loading = ref(true)
const error = ref(null)
const requests = createRequestAbortManager()

// This page is the drill-down behind a "went down"/"went unstable" counter
// on /status-history: it always shows every device that transitioned to the
// given status in the given fixed period, color-coded by *current* status,
// regardless of which specific sub-counter (the total, or one of the
// current-status breakdown numbers) was clicked — they all describe the
// same underlying list.
const PERIOD_LABELS = { today: 'היום', '7days': 'ב-7 הימים האחרונים', sunday: 'מתחילת השבוע' }
const STATUS_VERB = { down: 'ללא פעילים', flickering: 'ללא יציבים' }
const period = computed(() => (PERIOD_LABELS[route.query.period] ? route.query.period : 'today'))
const status = computed(() => (STATUS_VERB[route.query.status] ? route.query.status : 'down'))
const heading = computed(() =>
  `המכשירים הבאים הפכו ${STATUS_VERB[status.value]} ${PERIOD_LABELS[period.value]}, מתוכם המכשירים בירוק פעילים כרגע, ` +
  `המכשירים בצהוב לא יציבים כרגע והמכשירים באדום לא פעילים כרגע`
)

function mapRow(r) {
  return {
    targetId: r.target_id,
    ip: r.ip,
    currentStatus: String(r.current_status || '').toUpperCase(),
    statusSince: r.status_since || null,
    deviceNames: r.device_names || [],
    deviceIds: r.device_ids || [],
    dashboardNames: r.dashboard_names || [],
    dashboardIds: r.dashboard_ids || [],
    hasCriticalDevice: Boolean(r.has_critical_device),
  }
}

const upRows = computed(() => rows.value.filter(r => r.currentStatus === 'UP'))
const flickeringRows = computed(() => rows.value.filter(r => r.currentStatus === 'FLICKERING'))
const downRows = computed(() => rows.value.filter(r => r.currentStatus === 'DOWN'))

// Forwards every filter carried over from /status-history (see
// navigateToDownDevices there) plus the period, so this list always matches
// exactly what the clicked counter was counting.
function buildParams() {
  const q = route.query
  const p = { period: period.value, status: status.value }
  for (const key of ['search', 'critical_only', 'status_only', 'exclude_muted', 'transitions', 'quality_transitions', 'dashboards', 'panels']) {
    if (q[key] !== undefined && q[key] !== '') p[key] = q[key]
  }
  return p
}

async function fetchDevices() {
  const controller = requests.begin('load')
  loading.value = true
  error.value = null
  try {
    const response = await apiService.getDownDevices(buildParams(), { signal: controller.signal })
    if (!requests.isCurrent('load', controller)) return
    rows.value = (response.data?.rows || []).map(mapRow)
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('load', controller)) return
    error.value = translateApiError(err, 'שגיאה בטעינת רשימת המכשירים')
  } finally {
    if (requests.isCurrent('load', controller)) loading.value = false
    requests.clear('load', controller)
  }
}

function navigateToDevice(id) {
  if (id) router.push('/device/' + id)
}
function navigateToDashboard(id) {
  if (id) router.push('/panel/' + id)
}

onMounted(fetchDevices)
// Re-fetch if the user navigates here again with a different period/filter
// set (e.g. clicking a different counter) without this component remounting.
watch(() => route.fullPath, fetchDevices)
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
</style>
