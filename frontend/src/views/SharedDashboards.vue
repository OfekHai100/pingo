<template>
  <div class="w-full px-4 py-6">
    <h1 class="text-2xl font-bold mb-6">שיתוף לוחות</h1>

    <div class="grid grid-cols-1 xl:grid-cols-2 gap-8">

      <!-- ═══ My shares ══════════════════════════════════════════════════ -->
      <section>
        <div class="flex items-center justify-between mb-3">
          <h2 class="text-lg font-semibold text-dark-text">לוחות שאני משתף</h2>
          <button class="btn-primary text-sm" @click="openAddPicker">+ הוסף שיתוף</button>
        </div>

        <div v-if="mySharesLoading" class="flex justify-center py-10">
          <div class="animate-spin rounded-full h-8 w-8 border-b-2 border-blue-500"></div>
        </div>
        <div v-else-if="mySharesError" class="bg-red-900/30 border border-red-700 rounded p-3 text-red-200 text-sm">
          {{ mySharesError }}
        </div>
        <div v-else-if="!myShares.length" class="card p-4 text-center text-dark-muted text-sm">
          לא שיתפת שום לוח או פאנל עדיין
        </div>
        <ul v-else class="space-y-2">
          <li
            v-for="group in myShares"
            :key="group.entity_type + group.entity_id"
            class="card p-3"
          >
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <div class="flex items-center gap-2">
                  <span class="text-xs font-semibold rounded px-1.5 py-0.5"
                    :class="group.entity_type === 'dashboard' ? 'bg-blue-500/20 text-blue-300' : 'bg-purple-500/20 text-purple-300'">
                    {{ group.entity_type === 'dashboard' ? 'לוח' : 'פאנל' }}
                  </span>
                  <span class="font-semibold text-dark-text bidi-text truncate">{{ group.entity_name }}</span>
                </div>
                <div v-if="group.dashboard_name" class="text-xs text-dark-muted mt-0.5 bidi-text">
                  {{ group.dashboard_name }}
                </div>
                <div class="mt-1.5 flex flex-wrap gap-1">
                  <span
                    v-for="sh in group.shares"
                    :key="sh.id"
                    class="text-xs bg-dark-surface border border-dark-border rounded px-1.5 py-0.5 text-dark-muted"
                  >
                    {{ sh.shared_to_user_id == null ? 'כולם' : (sh.shared_to_username || `#${sh.shared_to_user_id}`) }}
                  </span>
                </div>
              </div>
              <button
                class="btn-secondary text-xs shrink-0"
                @click="manageShare(group)"
              >
                ניהול
              </button>
            </div>
          </li>
        </ul>
      </section>

      <!-- ═══ Shared with me ════════════════════════════════════════════ -->
      <section>
        <h2 class="text-lg font-semibold text-dark-text mb-3">
          {{ isAdmin ? 'כל לוחות הבקרה' : 'לוחות שותפו איתי' }}
        </h2>

        <div v-if="sharedWithMeLoading" class="flex justify-center py-10">
          <div class="animate-spin rounded-full h-8 w-8 border-b-2 border-blue-500"></div>
        </div>
        <div v-else-if="sharedWithMeError" class="bg-red-900/30 border border-red-700 rounded p-3 text-red-200 text-sm">
          {{ sharedWithMeError }}
        </div>
        <div v-else-if="!sharedDashboards.length" class="card p-4 text-center text-dark-muted text-sm">
          {{ isAdmin ? 'אין לוחות בקרה של משתמשים אחרים' : 'לא שותפו איתך לוחות בקרה עדיין' }}
        </div>
        <template v-else>
          <!-- Admin: group by owner -->
          <template v-if="isAdmin">
            <div v-for="(group, owner) in groupedByOwner" :key="owner" class="mb-5">
              <h3 class="text-sm font-semibold text-dark-muted mb-2 border-b border-dark-border pb-1">{{ owner }}</h3>
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <SharedDashboardCard
                  v-for="d in group" :key="d.id"
                  :dashboard="d"
                  @click="openDashboard(d)"
                />
              </div>
            </div>
          </template>
          <div v-else class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <SharedDashboardCard
              v-for="d in sharedDashboards" :key="d.id"
              :dashboard="d"
              @click="openDashboard(d)"
            />
          </div>
        </template>
      </section>
    </div>

    <!-- ═══ Add share picker dialog ══════════════════════════════════════ -->
    <AppDialog
      :show="showAddPicker"
      title="בחר מה לשתף"
      @close="closeAddPicker"
    >
      <div class="space-y-4">
        <!-- Entity type toggle -->
        <div class="flex gap-2">
          <button
            :class="['flex-1 py-2 rounded text-sm font-semibold transition-colors', pickerType === 'dashboard' ? 'bg-blue-600 text-white' : 'bg-dark-surface text-dark-muted hover:text-dark-text']"
            @click="setPickerType('dashboard')"
          >לוח בקרה</button>
          <button
            :class="['flex-1 py-2 rounded text-sm font-semibold transition-colors', pickerType === 'panel' ? 'bg-purple-600 text-white' : 'bg-dark-surface text-dark-muted hover:text-dark-text']"
            @click="setPickerType('panel')"
          >פאנל</button>
        </div>

        <!-- Dashboard selector (always shown) -->
        <div class="space-y-1">
          <label class="text-sm text-dark-muted">{{ pickerType === 'dashboard' ? 'לוח בקרה' : 'לוח בקרה (לבחירת הפאנל)' }}</label>
          <select v-model="pickerDashboardId" class="form-input w-full text-right" @change="onPickerDashboardChange">
            <option :value="null">-- בחר לוח בקרה --</option>
            <option v-for="d in pickerDashboards" :key="d.id" :value="d.id">{{ d.name }}</option>
          </select>
        </div>

        <!-- Panel selector (only for panel type) -->
        <div v-if="pickerType === 'panel'" class="space-y-1">
          <label class="text-sm text-dark-muted">פאנל</label>
          <select v-model="pickerPanelId" class="form-input w-full text-right" :disabled="!pickerDashboardId">
            <option :value="null">-- בחר פאנל --</option>
            <option v-for="p in pickerPanels" :key="p.id" :value="p.id">{{ p.name }}</option>
          </select>
        </div>

        <div v-if="pickerError" class="text-sm text-red-300">{{ pickerError }}</div>
      </div>

      <template #actions>
        <button class="btn-secondary" @click="closeAddPicker">ביטול</button>
        <button
          class="btn-primary"
          :disabled="!canConfirmPicker"
          @click="confirmAddPicker"
        >
          שתף
        </button>
      </template>
    </AppDialog>

    <!-- ═══ Share management dialog ══════════════════════════════════════ -->
    <ShareDialog
      :show="Boolean(activeShareEntity)"
      :entity-type="activeShareEntity?.entityType || 'dashboard'"
      :entity-id="activeShareEntity?.entityId || null"
      @close="closeShareDialog"
    />
  </div>
</template>

<script setup>
import { ref, computed, onMounted, onUnmounted, watch, defineComponent, h } from 'vue'
import { useRouter } from 'vue-router'
import { useAuthStore } from '../store/auth'
import { useDashboardStore } from '../store/dashboard'
import apiService from '../services/api'
import websocketService from '../services/websocket'
import AppDialog from '../components/AppDialog.vue'
import ShareDialog from '../components/ShareDialog.vue'

// ── Inline card component ─────────────────────────────────────────────────────
const SharedDashboardCard = defineComponent({
  props: { dashboard: Object },
  emits: ['click'],
  setup(props, { emit }) {
    return () => h('div', {
      class: 'card hover:border-blue-500 transition-colors duration-200 cursor-pointer p-3',
      onClick: () => emit('click'),
    }, [
      h('div', { class: 'flex justify-between items-start mb-2 gap-2' }, [
        h('span', { class: 'font-semibold text-dark-text bidi-text truncate text-sm' }, props.dashboard.name),
        props.dashboard.owner_username
          ? h('span', { class: 'text-xs text-dark-muted shrink-0' }, props.dashboard.owner_username)
          : null,
      ]),
      // Panel count + critical count
      h('div', { class: 'flex gap-3 text-xs text-dark-muted mb-2' }, [
        h('span', {}, `פאנלים: ${props.dashboard.panelCount || 0}`),
        props.dashboard.criticalDevices
          ? h('span', { class: 'text-amber-400' }, `קריטיים: ${props.dashboard.criticalDevices}`)
          : null,
      ]),
      // Status dots
      h('div', { class: 'flex gap-3 text-xs text-dark-muted' }, [
        h('span', { class: 'flex items-center gap-1' }, [
          h('span', { class: 'w-2 h-2 rounded-full bg-status-up inline-block' }),
          String(props.dashboard.upDevices || 0),
        ]),
        h('span', { class: 'flex items-center gap-1' }, [
          h('span', { class: 'w-2 h-2 rounded-full bg-status-flickering inline-block' }),
          String(props.dashboard.flickeringDevices || 0),
        ]),
        h('span', { class: 'flex items-center gap-1' }, [
          h('span', { class: 'w-2 h-2 rounded-full bg-status-down inline-block' }),
          String(props.dashboard.downDevices || 0),
        ]),
      ]),
    ])
  },
})

// ── Setup ─────────────────────────────────────────────────────────────────────
const router = useRouter()
const authStore = useAuthStore()
const dashboardStore = useDashboardStore()
const isAdmin = computed(() => authStore.isAdmin)

// My shares
const myShares = ref([])
const mySharesLoading = ref(true)
const mySharesError = ref(null)

// Shared with me
const sharedDashboards = ref([])
const sharedWithMeLoading = ref(true)
const sharedWithMeError = ref(null)

// Share management dialog
const activeShareEntity = ref(null)

// Add-share picker
const showAddPicker = ref(false)
const pickerType = ref('dashboard')
const pickerDashboardId = ref(null)
const pickerPanelId = ref(null)
const pickerDashboards = ref([])
const pickerPanels = ref([])
const pickerError = ref(null)

const canConfirmPicker = computed(() => {
  if (pickerType.value === 'dashboard') return pickerDashboardId.value != null
  return pickerPanelId.value != null
})

const groupedByOwner = computed(() => {
  const groups = {}
  for (const d of sharedDashboards.value) {
    const key = d.owner_username || `user ${d.user_id}`
    if (!groups[key]) groups[key] = []
    groups[key].push(d)
  }
  return groups
})

// ── Load functions ────────────────────────────────────────────────────────────
function enrichDashboard(d) {
  const panels = d.panels || []
  const devices = panels.flatMap(p => p.devices || [])
  const norm = s => { const v = String(s || '').toUpperCase(); return ['UP', 'DOWN', 'FLICKERING'].includes(v) ? v : 'UNKNOWN' }
  return {
    ...d,
    panelCount: panels.length,
    upDevices: devices.filter(dv => norm(dv.status) === 'UP').length,
    downDevices: devices.filter(dv => norm(dv.status) === 'DOWN').length,
    flickeringDevices: devices.filter(dv => norm(dv.status) === 'FLICKERING').length,
    criticalDevices: devices.filter(dv => dv.is_critical).length,
  }
}

async function loadMyShares() {
  mySharesLoading.value = true
  mySharesError.value = null
  try {
    const resp = await apiService.getMyShares()
    myShares.value = Array.isArray(resp.data) ? resp.data : []
  } catch {
    mySharesError.value = 'שגיאה בטעינת השיתופים שלי'
  } finally {
    mySharesLoading.value = false
  }
}

async function loadSharedWithMe() {
  sharedWithMeLoading.value = true
  sharedWithMeError.value = null
  try {
    // Step 1: get the list of shared dashboards (IDs + owner_username metadata).
    const listResp = await apiService.getSharedWithMe()
    const list = Array.isArray(listResp.data) ? listResp.data : []
    const myId = authStore.user?.id
    const filtered = list.filter(d => d.user_id !== myId)

    // Step 2: for each entry, call getDashboard(id) to get full panel/device data.
    // getDashboard is the same endpoint Panel.vue uses and is guaranteed to return
    // panels and devices. We merge the owner_username from the list response.
    const full = await Promise.all(
      filtered.map(async (meta) => {
        try {
          const detailResp = await apiService.getDashboard(meta.id)
          return { ...detailResp.data, owner_username: meta.owner_username }
        } catch {
          return meta
        }
      })
    )

    sharedDashboards.value = full.map(enrichDashboard)
  } catch {
    sharedWithMeError.value = 'שגיאה בטעינת הנתונים'
  } finally {
    sharedWithMeLoading.value = false
  }
}

// ── Navigation ────────────────────────────────────────────────────────────────
function openDashboard(d) {
  router.push(`/panel/${d.id}`)
}

// ── Share management ──────────────────────────────────────────────────────────
function manageShare(group) {
  activeShareEntity.value = {
    entityType: group.entity_type,
    entityId: group.entity_id,
  }
}

function closeShareDialog() {
  activeShareEntity.value = null
  loadMyShares()
}

// ── Add-share picker ──────────────────────────────────────────────────────────
async function openAddPicker() {
  pickerType.value = 'dashboard'
  pickerDashboardId.value = null
  pickerPanelId.value = null
  pickerPanels.value = []
  pickerError.value = null
  showAddPicker.value = true
  try {
    const resp = await apiService.getDashboards()
    pickerDashboards.value = Array.isArray(resp.data) ? resp.data : []
  } catch {
    pickerError.value = 'שגיאה בטעינת לוחות הבקרה'
  }
}

function closeAddPicker() {
  showAddPicker.value = false
}

function setPickerType(type) {
  pickerType.value = type
  pickerPanelId.value = null
}

async function onPickerDashboardChange() {
  pickerPanelId.value = null
  pickerPanels.value = []
  if (!pickerDashboardId.value || pickerType.value !== 'panel') return
  try {
    const resp = await apiService.getDashboard(pickerDashboardId.value)
    pickerPanels.value = (resp.data?.panels || [])
  } catch {
    pickerError.value = 'שגיאה בטעינת פאנלים'
  }
}

function confirmAddPicker() {
  if (!canConfirmPicker.value) return
  const entityType = pickerType.value
  const entityId = entityType === 'dashboard' ? pickerDashboardId.value : pickerPanelId.value
  showAddPicker.value = false
  activeShareEntity.value = { entityType, entityId }
}

// ── Init ──────────────────────────────────────────────────────────────────────
const _wsSharedIds = []

onMounted(async () => {
  await Promise.all([loadMyShares(), loadSharedWithMe()])
  sharedDashboards.value.forEach(d => {
    websocketService.subscribeToDashboard(d.id)
    _wsSharedIds.push(d.id)
  })
})

onUnmounted(() => {
  _wsSharedIds.forEach(id => websocketService.unsubscribeFromDashboard(id))
  _wsSharedIds.length = 0
})

// Re-enrich card summaries when device statuses change via WebSocket without
// navigating away from this page.
watch(
  () => dashboardStore.deviceStatusMap,
  (map) => {
    sharedDashboards.value = sharedDashboards.value.map(dashboard => {
      const panels = dashboard.panels || []
      let dashChanged = false
      const newPanels = panels.map(panel => {
        let panelChanged = false
        const newDevices = (panel.devices || []).map(device => {
          const newStatus = map[Number(device.id)]
          if (newStatus !== undefined && newStatus !== device.status) {
            panelChanged = true
            return { ...device, status: newStatus }
          }
          return device
        })
        if (panelChanged) {
          dashChanged = true
          return { ...panel, devices: newDevices }
        }
        return panel
      })
      return dashChanged ? enrichDashboard({ ...dashboard, panels: newPanels }) : dashboard
    })
  },
  { deep: true }
)
</script>
