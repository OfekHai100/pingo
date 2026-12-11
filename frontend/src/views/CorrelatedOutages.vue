<template>
  <div class="w-full px-4 py-6">
    <div class="flex flex-col md:flex-row md:items-center md:justify-between gap-3 mb-4">
      <button class="btn-secondary" @click="router.push('/status-history')">חזרה להיסטוריית סטטוס</button>
      <button class="btn-secondary" :disabled="loading" @click="fetchEvents">{{ $t('common.refresh') }}</button>
    </div>

    <h1 class="text-lg font-semibold text-dark-text mb-4">תקלות משותפות ({{ events.length }})</h1>

    <div v-if="loading" class="flex justify-center items-center h-32">
      <div class="animate-spin rounded-full h-10 w-10 border-b-2 border-blue-500"></div>
    </div>

    <div v-else-if="error" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-4 rounded">
      <p>{{ error }}</p>
    </div>

    <div v-else-if="!events.length" class="card p-6 text-center text-dark-muted">
      לא נמצאו תקלות משותפות בטווח הזמן ובסינון שנבחרו
    </div>

    <div v-else class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <CorrelatedOutageCard
        v-for="event in events"
        :key="event.id"
        :hop="event.hop"
        :hop-devices="event.hop_devices"
        :targets="event.targets"
        :timestamp="event.timestamp"
        @go-to-device="navigateToDevice"
      />
    </div>
  </div>
</template>

<script setup>
import { ref, onMounted, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import apiService from '../services/api'
import CorrelatedOutageCard from '../components/CorrelatedOutageCard.vue'
import { createRequestAbortManager, isAbortError } from '../utils/requestAbort'
import { translateApiError } from '../utils/apiErrors'

const route = useRoute()
const router = useRouter()

const events = ref([])
const loading = ref(true)
const error = ref(null)
const requests = createRequestAbortManager()

// Forwards every filter + date range carried over from /status-history (see
// goToCorrelatedOutages there), so this list matches exactly what the button
// was flagging as relevant.
function buildParams() {
  const q = route.query
  const p = {}
  for (const key of ['from', 'to', 'search', 'critical_only', 'exclude_muted', 'transitions', 'quality_transitions', 'dashboards', 'panels']) {
    if (q[key] !== undefined && q[key] !== '') p[key] = q[key]
  }
  return p
}

async function fetchEvents() {
  const controller = requests.begin('load')
  loading.value = true
  error.value = null
  try {
    const response = await apiService.getCorrelatedOutages(buildParams(), { signal: controller.signal })
    if (!requests.isCurrent('load', controller)) return
    events.value = response.data?.events || []
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('load', controller)) return
    error.value = translateApiError(err, 'שגיאה בטעינת תקלות משותפות')
  } finally {
    if (requests.isCurrent('load', controller)) loading.value = false
    requests.clear('load', controller)
  }
}

function navigateToDevice(id) {
  if (id) router.push('/device/' + id)
}

onMounted(fetchEvents)
// Re-fetch if the user navigates here again with a different filter set
// without this component remounting.
watch(() => route.fullPath, fetchEvents)
</script>
