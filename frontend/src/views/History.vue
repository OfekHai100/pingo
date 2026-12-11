<template>
  <div class="w-full px-4 py-6">
    <div class="flex flex-col md:flex-row md:items-center md:justify-between gap-3 mb-6">
      <h1 class="text-2xl font-bold text-dark-text">שינויי תצורה</h1>
      <button class="btn-secondary" :disabled="loading" @click="fetchHistory">
        {{ $t('common.refresh') }}
      </button>
    </div>

    <!-- Counting cards -->
    <div v-if="!loading && !error" class="card hist-stats-card mb-4">
      <div class="hist-stats-primary">
        <div class="hist-stat-main hist-stat-green">
          <div class="hist-stat-num">{{ counts.devicesAdded }}</div>
          <div class="hist-stat-lbl">התקנים שנוספו</div>
        </div>
        <div class="hist-stat-sep" />
        <div class="hist-stat-main hist-stat-red">
          <div class="hist-stat-num">{{ counts.devicesRemoved }}</div>
          <div class="hist-stat-lbl">התקנים שהוסרו</div>
        </div>
        <button class="hist-more-btn" type="button" @click="showMoreStats = !showMoreStats">
          {{ showMoreStats ? 'פחות' : 'פרטים נוספים' }}
          <span class="hist-more-arrow" :class="{ open: showMoreStats }">▾</span>
        </button>
      </div>

      <div v-if="showMoreStats" class="hist-stats-expanded">
        <div class="hist-group">
          <span class="hist-group-title">התקנים</span>
          <div class="hist-group-cards">
            <div class="hist-mini-card hist-mini-blue"><span class="hist-mini-num">{{ counts.devicesRenamed }}</span><span class="hist-mini-lbl">שינוי שם</span></div>
            <div class="hist-mini-card hist-mini-cyan"><span class="hist-mini-num">{{ counts.devicesIPChanged }}</span><span class="hist-mini-lbl">שינוי כתובת</span></div>
            <div class="hist-mini-card hist-mini-purple"><span class="hist-mini-num">{{ counts.devicesCopied }}</span><span class="hist-mini-lbl">הועתקו</span></div>
          </div>
        </div>
        <div class="hist-group">
          <span class="hist-group-title">פאנלים</span>
          <div class="hist-group-cards">
            <div class="hist-mini-card hist-mini-green"><span class="hist-mini-num">{{ counts.panelsAdded }}</span><span class="hist-mini-lbl">נוספו</span></div>
            <div class="hist-mini-card hist-mini-red"><span class="hist-mini-num">{{ counts.panelsRemoved }}</span><span class="hist-mini-lbl">הוסרו</span></div>
            <div class="hist-mini-card hist-mini-blue"><span class="hist-mini-num">{{ counts.panelsRenamed }}</span><span class="hist-mini-lbl">שינוי שם</span></div>
            <div class="hist-mini-card hist-mini-purple"><span class="hist-mini-num">{{ counts.panelsCopied }}</span><span class="hist-mini-lbl">הועתקו</span></div>
          </div>
        </div>
        <div class="hist-group">
          <span class="hist-group-title">לוחות בקרה</span>
          <div class="hist-group-cards">
            <div class="hist-mini-card hist-mini-green"><span class="hist-mini-num">{{ counts.dashboardsAdded }}</span><span class="hist-mini-lbl">נוספו</span></div>
            <div class="hist-mini-card hist-mini-red"><span class="hist-mini-num">{{ counts.dashboardsRemoved }}</span><span class="hist-mini-lbl">הוסרו</span></div>
            <div class="hist-mini-card hist-mini-blue"><span class="hist-mini-num">{{ counts.dashboardsRenamed }}</span><span class="hist-mini-lbl">שינוי שם</span></div>
            <div class="hist-mini-card hist-mini-purple"><span class="hist-mini-num">{{ counts.dashboardsCopied }}</span><span class="hist-mini-lbl">הועתקו</span></div>
          </div>
        </div>
        <div class="hist-group">
          <span class="hist-group-title">טופולוגיות</span>
          <div class="hist-group-cards">
            <div class="hist-mini-card hist-mini-green"><span class="hist-mini-num">{{ counts.topologiesAdded }}</span><span class="hist-mini-lbl">נוספו</span></div>
            <div class="hist-mini-card hist-mini-red"><span class="hist-mini-num">{{ counts.topologiesRemoved }}</span><span class="hist-mini-lbl">הוסרו</span></div>
            <div class="hist-mini-card hist-mini-blue"><span class="hist-mini-num">{{ counts.topologiesRenamed }}</span><span class="hist-mini-lbl">שינוי שם</span></div>
            <div class="hist-mini-card hist-mini-purple"><span class="hist-mini-num">{{ counts.topologyItemsAdded }}</span><span class="hist-mini-lbl">רכיבים נוספו</span></div>
            <div class="hist-mini-card hist-mini-slate"><span class="hist-mini-num">{{ counts.topologyItemsRemoved }}</span><span class="hist-mini-lbl">רכיבים הוסרו</span></div>
          </div>
        </div>
        <div class="hist-group">
          <span class="hist-group-title">הגדרות</span>
          <div class="hist-group-cards">
            <div class="hist-mini-card hist-mini-orange"><span class="hist-mini-num">{{ counts.devicesCriticalAdded }}</span><span class="hist-mini-lbl">סומנו קריטיים</span></div>
            <div class="hist-mini-card hist-mini-slate"><span class="hist-mini-num">{{ counts.devicesCriticalRemoved }}</span><span class="hist-mini-lbl">הוסרו מקריטיים</span></div>
            <div class="hist-mini-card hist-mini-amber"><span class="hist-mini-num">{{ counts.devicesMuted }}</span><span class="hist-mini-lbl">הושתקו</span></div>
            <div class="hist-mini-card hist-mini-teal"><span class="hist-mini-num">{{ counts.devicesUnmuted }}</span><span class="hist-mini-lbl">בוטל השתק</span></div>
          </div>
        </div>
      </div>
    </div>

    <div class="card p-4 mb-6">
      <div class="mb-4">
        <input
          v-model="searchQuery"
          type="search"
          class="form-input w-full"
          placeholder="חיפוש לפי שם, משתמש, כתובת IP, פאנל, לוח בקרה..."
          dir="rtl"
        />
      </div>

      <div class="flex flex-wrap items-end gap-x-4 gap-y-2">
        <!-- Action type multi-select -->
        <div class="relative" ref="actionDropdownRef">
          <label class="block text-sm font-medium text-dark-muted mb-1">סוג פעולה</label>
          <button type="button" class="multiselect-trigger" @click="actionOpen = !actionOpen">
            <span>{{ filters.actionTypes.length ? `${filters.actionTypes.length} נבחרו` : 'כל הפעולות' }}</span>
            <span class="multiselect-arrow" :class="{ 'multiselect-arrow-open': actionOpen }">▾</span>
          </button>
          <div v-if="actionOpen" class="multiselect-dropdown">
            <label class="multiselect-option multiselect-selectall">
              <input type="checkbox" class="h-3.5 w-3.5 flex-shrink-0"
                :checked="filters.actionTypes.length === ACTION_OPTIONS.length"
                :indeterminate="filters.actionTypes.length > 0 && filters.actionTypes.length < ACTION_OPTIONS.length"
                @change="toggleAllOptions(filters.actionTypes, ACTION_OPTIONS.map(o => o.value))">
              <span class="font-medium">בחר הכל</span>
            </label>
            <label v-for="opt in ACTION_OPTIONS" :key="opt.value" class="multiselect-option">
              <input type="checkbox" :value="opt.value" v-model="filters.actionTypes" class="h-3.5 w-3.5 flex-shrink-0">
              <span>{{ opt.label }}</span>
            </label>
          </div>
        </div>

        <!-- Entity type multi-select -->
        <div class="relative" ref="entityDropdownRef">
          <label class="block text-sm font-medium text-dark-muted mb-1">סוג פריט</label>
          <button type="button" class="multiselect-trigger" @click="entityOpen = !entityOpen">
            <span>{{ filters.entityTypes.length ? `${filters.entityTypes.length} נבחרו` : 'כל הפריטים' }}</span>
            <span class="multiselect-arrow" :class="{ 'multiselect-arrow-open': entityOpen }">▾</span>
          </button>
          <div v-if="entityOpen" class="multiselect-dropdown">
            <label class="multiselect-option multiselect-selectall">
              <input type="checkbox" class="h-3.5 w-3.5 flex-shrink-0"
                :checked="filters.entityTypes.length === ENTITY_OPTIONS.length"
                :indeterminate="filters.entityTypes.length > 0 && filters.entityTypes.length < ENTITY_OPTIONS.length"
                @change="toggleAllOptions(filters.entityTypes, ENTITY_OPTIONS.map(o => o.value))">
              <span class="font-medium">בחר הכל</span>
            </label>
            <label v-for="opt in ENTITY_OPTIONS" :key="opt.value" class="multiselect-option">
              <input type="checkbox" :value="opt.value" v-model="filters.entityTypes" class="h-3.5 w-3.5 flex-shrink-0">
              <span>{{ opt.label }}</span>
            </label>
          </div>
        </div>

        <div>
          <label class="block text-sm font-medium text-dark-muted mb-1">מתאריך</label>
          <input v-model="filters.from" type="datetime-local" class="form-input text-sm" />
        </div>

        <div>
          <label class="block text-sm font-medium text-dark-muted mb-1">עד תאריך</label>
          <input v-model="filters.to" type="datetime-local" class="form-input text-sm" />
        </div>

        <button type="button" class="btn-secondary text-sm py-1 px-3 mr-auto" :disabled="loading" @click="resetFilters">נקה</button>
      </div>

      <div v-if="!loading && !error && rows.length > 0" class="mt-3 text-xs text-dark-muted">
        מציג {{ filteredRows.length }} רשומות
        <span v-if="filteredRows.length !== rows.length">(מתוך {{ rows.length }} שנטענו)</span>
      </div>
    </div>

    <div v-if="loading" class="flex justify-center items-center h-32">
      <div class="animate-spin rounded-full h-10 w-10 border-b-2 border-blue-500"></div>
    </div>

    <div v-else-if="error" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-4 rounded">
      <p>{{ error }}</p>
    </div>

    <div v-else-if="filteredRows.length === 0" class="card p-6 text-center text-dark-muted">לא נמצאו רשומות התואמות את הסינון</div>

    <div v-else class="card overflow-x-auto">
      <table class="min-w-full divide-y divide-dark-border">
        <thead class="bg-dark-surface">
          <tr>
            <th class="px-4 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">זמן</th>
            <th class="px-4 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">משתמש</th>
            <th class="px-4 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">פעולה</th>
            <th class="px-4 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">ישות</th>
            <th class="px-4 py-3 text-right text-xs font-medium text-dark-muted uppercase tracking-wider">פרטים</th>
          </tr>
        </thead>
        <tbody class="bg-dark-card divide-y divide-dark-border">
          <tr v-for="entry in filteredRows" :key="entry.id" class="hover:bg-dark-surface/50 transition-colors">
            <td class="px-4 py-3 whitespace-nowrap text-sm text-dark-muted">{{ formatDate(entry.timestamp) }}</td>
            <td class="px-4 py-3 whitespace-nowrap text-sm text-dark-text">{{ entry.performed_by || '-' }}</td>
            <td class="px-4 py-3 whitespace-nowrap text-sm">
              <span :class="['action-pill', actionPillClass(entry)]">{{ actionLabel(entry) }}</span>
            </td>
            <td class="px-4 py-3 text-sm min-w-[140px]">
              <button v-if="hasEntityRoute(entry)" class="name-link font-medium text-dark-text bidi-text" @click="navigateToEntity(entry)">{{ entityDisplayName(entry) }}</button>
              <div v-else class="font-medium text-dark-text bidi-text">{{ entityDisplayName(entry) }}</div>
              <div class="text-xs text-dark-muted mt-0.5">{{ entityLabel(entry.entity_type) }}</div>
              <div v-for="(ctx, i) in parentContext(entry)" :key="i" class="text-xs text-dark-muted mt-0.5">
                <button v-if="ctx.dashboardId != null" class="name-link bidi-text" @click="navigateToPanel(ctx.dashboardId)">{{ ctx.text }}</button>
                <button v-else-if="ctx.topologyId != null" class="name-link bidi-text" @click="navigateToTopology(ctx.topologyId)">{{ ctx.text }}</button>
                <span v-else class="bidi-text">{{ ctx.text }}</span>
              </div>
            </td>
            <td class="px-4 py-3 text-sm text-dark-muted max-w-xs">
              <template v-if="describeEntry(entry).length">
                <div v-for="(line, i) in describeEntry(entry)" :key="i" class="bidi-text leading-snug" v-html="line"></div>
              </template>
              <span v-else>-</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import apiService from '../services/api'
import { formatDateTime24 } from '../utils/dateTime'
import { createRequestAbortManager, isAbortError } from '../utils/requestAbort'
import { translateApiError } from '../utils/apiErrors'

const router = useRouter()
const route = useRoute()
const rows = ref([])
const loading = ref(true)
const error = ref(null)
const dashboardNameById = ref({})
const panelMetaById = ref({})
const topologyNameById = ref({})
const topologyNodeNameById = ref({})
const requests = createRequestAbortManager()
function localDateStr(d) {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}
function localTimeStr(d) {
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}
function todayStr() {
  return localDateStr(new Date()) + 'T23:59'
}
function hoursAgoStr(n) {
  const d = new Date()
  d.setHours(d.getHours() - n)
  return `${localDateStr(d)}T${localTimeStr(d)}`
}
// datetime-local strings are local time; convert to UTC before sending to the API
// so time.Parse on the backend (which assumes UTC) filters the right records.
function toUTCParam(localStr) {
  if (!localStr) return ''
  const d = new Date(localStr) // browsers parse datetime-local as local time
  return isNaN(d.getTime()) ? '' : d.toISOString().slice(0, 16)
}

const ACTION_OPTIONS = [
  { value: 'create',  label: 'יצירה' },
  { value: 'copy',    label: 'העתקה' },
  { value: 'update',  label: 'עדכון' },
  { value: 'reorder', label: 'סידור מחדש' },
  { value: 'delete',  label: 'מחיקה' },
]
const ENTITY_OPTIONS = [
  { value: 'dashboard', label: 'לוח בקרה' },
  { value: 'panel',     label: 'פאנל' },
  { value: 'device',    label: 'התקן' },
  { value: 'topology',  label: 'טופולוגיה' },
]

// Topology nodes/edges/blocks are sub-entities of a topology; group them
// under the single "topology" filter option rather than exposing four
// separate checkboxes for what a user thinks of as one concept.
function entityGroup(entityType) {
  return entityType === 'topology_node' || entityType === 'topology_edge' || entityType === 'topology_block'
    ? 'topology'
    : entityType
}

const actionOpen = ref(false)
const entityOpen = ref(false)
const actionDropdownRef = ref(null)
const entityDropdownRef = ref(null)
const showMoreStats = ref(false)

const filters = ref({ actionTypes: [], entityTypes: [], from: hoursAgoStr(24), to: todayStr() })
// Deep-link from a dashboard's toolbar ("שינויי תצוגה אחרונים") pre-fills the
// search box with that dashboard's name via ?search=, reusing the existing
// free-text filter (searchableText already matches against dashboard name).
const searchQuery = ref(typeof route.query.search === 'string' ? route.query.search : '')

function toggleAllOptions(arr, allValues) {
  if (arr.length === allValues.length) {
    arr.splice(0)
  } else {
    arr.splice(0, arr.length, ...allValues)
  }
}

function stripHtml(html) {
  return html.replace(/<[^>]*>/g, '')
}

function searchableText(entry) {
  const parts = [
    entry.performed_by || '',
    entityLabel(entry.entity_type),
    actionLabel(entry),
    entityDisplayName(entry),
    ...parentContext(entry).map(ctx => ctx.text),
    ...describeEntry(entry).map(stripHtml),
  ]
  return parts.join(' ').toLowerCase()
}

const filteredRows = computed(() => {
  let result = rows.value

  if (filters.value.actionTypes.length)
    result = result.filter(e => filters.value.actionTypes.includes(computeDisplayAction(e)))

  if (filters.value.entityTypes.length)
    result = result.filter(e => filters.value.entityTypes.includes(entityGroup(e.entity_type)))

  const q = searchQuery.value.trim().toLowerCase()
  if (q) result = result.filter(e => searchableText(e).includes(q))

  return result
})

const counts = computed(() => {
  const c = {
    devicesAdded: 0, devicesRemoved: 0, devicesRenamed: 0, devicesIPChanged: 0, devicesCopied: 0,
    panelsAdded: 0, panelsRemoved: 0, panelsRenamed: 0, panelsCopied: 0,
    dashboardsAdded: 0, dashboardsRemoved: 0, dashboardsRenamed: 0, dashboardsCopied: 0,
    devicesCriticalAdded: 0, devicesCriticalRemoved: 0,
    devicesMuted: 0, devicesUnmuted: 0,
    topologiesAdded: 0, topologiesRemoved: 0, topologiesRenamed: 0,
    topologyItemsAdded: 0, topologyItemsRemoved: 0,
  }
  for (const entry of filteredRows.value) {
    const displayAction = computeDisplayAction(entry)
    const prev = entry.previous_value || {}
    const next = entry.new_value || {}
    if (entry.entity_type === 'device') {
      if (displayAction === 'create')  c.devicesAdded++
      else if (displayAction === 'delete') c.devicesRemoved++
      else if (displayAction === 'copy')   c.devicesCopied++
      else if (displayAction === 'update') {
        if (prev.name != null && next.name != null && prev.name !== next.name) c.devicesRenamed++
        if (prev.ip != null && next.ip != null && prev.ip !== next.ip) c.devicesIPChanged++
        if (String(prev.is_critical ?? '') !== String(next.is_critical ?? '') &&
            (prev.is_critical != null || next.is_critical != null)) {
          next.is_critical ? c.devicesCriticalAdded++ : c.devicesCriticalRemoved++
        }
        if (String(prev.notifications_muted ?? '') !== String(next.notifications_muted ?? '') &&
            (prev.notifications_muted != null || next.notifications_muted != null)) {
          next.notifications_muted ? c.devicesMuted++ : c.devicesUnmuted++
        }
      }
    } else if (entry.entity_type === 'panel') {
      if (displayAction === 'create')      c.panelsAdded++
      else if (displayAction === 'delete') c.panelsRemoved++
      else if (displayAction === 'copy')   c.panelsCopied++
      else if (displayAction === 'update' &&
               prev.name != null && next.name != null && prev.name !== next.name) c.panelsRenamed++
    } else if (entry.entity_type === 'dashboard') {
      if (displayAction === 'create')      c.dashboardsAdded++
      else if (displayAction === 'delete') c.dashboardsRemoved++
      else if (displayAction === 'copy')   c.dashboardsCopied++
      else if (displayAction === 'update' &&
               prev.name != null && next.name != null && prev.name !== next.name) c.dashboardsRenamed++
    } else if (entry.entity_type === 'topology') {
      if (displayAction === 'create')      c.topologiesAdded++
      else if (displayAction === 'delete') c.topologiesRemoved++
      else if (displayAction === 'update' &&
               prev.name != null && next.name != null && prev.name !== next.name) c.topologiesRenamed++
    } else if (entry.entity_type === 'topology_node' || entry.entity_type === 'topology_edge' || entry.entity_type === 'topology_block') {
      if (displayAction === 'create')      c.topologyItemsAdded++
      else if (displayAction === 'delete') c.topologyItemsRemoved++
    }
  }
  return c
})

// ── Device type labels ──────────────────────────────────────────────────────

const DEVICE_TYPE_LABELS = {
  'Router': 'נתב',
  'Switch': 'מתג',
  'Firewall': 'חומת אש',
  'Server': 'שרת',
  'End Device': 'התקן קצה',
}

function deviceTypeLabel(type) {
  return DEVICE_TYPE_LABELS[type] || type || '-'
}

// ── Display-action computation ──────────────────────────────────────────────

function isDeviceSortReorder(prev, next) {
  const meaningful = ['name', 'ip', 'type', 'is_critical', 'notifications_muted', 'panel_id']
  const anyChanged = meaningful.some(k => String(prev[k] ?? '') !== String(next[k] ?? ''))
  if (anyChanged) return false
  return String(prev.sort_order ?? '') !== String(next.sort_order ?? '')
}

function isDashboardPanelReorder(prev, next) {
  return prev.name === next.name &&
    JSON.stringify(prev.panel_ids) !== JSON.stringify(next.panel_ids)
}

function computeDisplayAction(entry) {
  const prev = entry.previous_value || {}
  const next = entry.new_value || {}
  if (entry.action_type === 'create' && entry.entity_type === 'panel'  && next.copied_from_panel_id     != null) return 'copy'
  if (entry.action_type === 'create' && entry.entity_type === 'device' && next.copied_from_panel_id     != null) return 'copy'
  if (entry.action_type === 'update' && entry.entity_type === 'device' && isDeviceSortReorder(prev, next))      return 'reorder'
  if (entry.action_type === 'update' && entry.entity_type === 'dashboard' && isDashboardPanelReorder(prev, next)) return 'reorder'
  return entry.action_type
}

function actionLabel(entry) {
  switch (computeDisplayAction(entry)) {
    case 'create':  return 'יצירה'
    case 'update':  return 'עדכון'
    case 'delete':  return 'מחיקה'
    case 'copy':    return 'העתקה'
    case 'reorder': return 'סידור מחדש'
    default: return entry.action_type || '-'
  }
}

function actionPillClass(entry) {
  switch (computeDisplayAction(entry)) {
    case 'create':  return 'action-pill-create'
    case 'delete':  return 'action-pill-delete'
    case 'copy':    return 'action-pill-copy'
    case 'reorder': return 'action-pill-reorder'
    default:        return 'action-pill-update'
  }
}

// ── Entity column ───────────────────────────────────────────────────────────

function entityLabel(entityType) {
  switch (entityType) {
    case 'dashboard':      return 'לוח בקרה'
    case 'panel':          return 'פאנל'
    case 'device':         return 'התקן'
    case 'topology':       return 'טופולוגיה'
    case 'topology_node':  return 'צומת בטופולוגיה'
    case 'topology_edge':  return 'חיווט בטופולוגיה'
    case 'topology_block': return 'אזור רקע בטופולוגיה'
    default: return entityType || '-'
  }
}

function topologyNodeName(id) {
  if (id == null) return '?'
  return topologyNodeNameById.value[id]?.name || `#${id}`
}

function entityDisplayName(entry) {
  const payload = entry.action_type === 'delete'
    ? (entry.previous_value || entry.new_value || {})
    : (entry.new_value || entry.previous_value || {})
  if (entry.entity_type === 'topology_block') {
    const title = typeof payload?.title === 'string' ? payload.title.trim() : ''
    return title || '-'
  }
  if (entry.entity_type === 'topology_edge') {
    return `${topologyNodeName(toInt(payload.node_a_id))} – ${topologyNodeName(toInt(payload.node_b_id))}`
  }
  const name = typeof payload?.name === 'string' ? payload.name.trim() : ''
  return name || '-'
}

// Returns {text, dashboardId} objects so the template can render them as links.
function parentContext(entry) {
  const payload = entry.action_type === 'delete'
    ? (entry.previous_value || {})
    : (entry.new_value || entry.previous_value || {})

  if (entry.entity_type === 'device') {
    const panelId = toInt(payload.panel_id)
    if (panelId != null) {
      const meta = panelMetaById.value[panelId]
      const lines = []
      if (meta?.name) lines.push({ text: `פאנל: ${meta.name}`, dashboardId: meta.dashboardId ?? null })
      if (meta?.dashboardId != null) {
        const dashName = dashboardNameById.value[meta.dashboardId]
        if (dashName) lines.push({ text: `לוח בקרה: ${dashName}`, dashboardId: meta.dashboardId })
      }
      return lines
    }
  } else if (entry.entity_type === 'panel') {
    const dashId = toInt(payload.dashboard_id)
    if (dashId != null) {
      const name = dashboardNameById.value[dashId]
      if (name) return [{ text: `לוח בקרה: ${name}`, dashboardId: dashId }]
    }
  } else if (entry.entity_type === 'topology_node' || entry.entity_type === 'topology_edge' || entry.entity_type === 'topology_block') {
    const topologyId = toInt(payload.topology_id)
    if (topologyId != null) {
      const name = topologyNameById.value[topologyId]
      if (name) return [{ text: `טופולוגיה: ${name}`, dashboardId: null, topologyId }]
    }
  }
  return []
}

// ── Changes column ──────────────────────────────────────────────────────────

function esc(v) {
  return String(v ?? '').replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
}
function b(v)  { return `<strong>${esc(v)}</strong>` }
function bq(v) { return `<strong>"${esc(v)}"</strong>` }

function describeEntry(entry) {
  const prev = entry.previous_value || {}
  const next = entry.new_value || {}
  const displayAction = computeDisplayAction(entry)
  const lines = []

  if (displayAction === 'reorder') {
    if (entry.entity_type === 'dashboard') lines.push('שינוי סדר הפאנלים')
    return lines
  }

  if (displayAction === 'copy') {
    const srcPanelId  = toInt(next.copied_from_panel_id)
    const srcDashId   = toInt(next.copied_from_dashboard_id)

    // Use names embedded in the payload (set at copy time — works for shared dashboards too).
    // Fall back to runtime lookup for older entries that predate the embedded-name change.
    const srcPanelName = (typeof next.copied_from_panel_name === 'string' && next.copied_from_panel_name)
      || (srcPanelId != null ? panelMetaById.value[srcPanelId]?.name || null : null)
    const srcDashName = (typeof next.copied_from_dashboard_name === 'string' && next.copied_from_dashboard_name)
      || (srcDashId != null ? dashboardNameById.value[srcDashId] || null : null)
    const srcOwner = (typeof next.copied_from_dashboard_owner === 'string' && next.copied_from_dashboard_owner)
      || null

    const ownerPart = srcOwner ? ` <span class="text-dark-muted">(של משתמש ${bq(srcOwner)})</span>` : ''

    if (entry.entity_type === 'panel') {
      const destDashId   = toInt(next.dashboard_id)
      const destDashName = destDashId != null ? (dashboardNameById.value[destDashId] || null) : null
      const panelPart = srcPanelName ? `פאנל ${bq(srcPanelName)} ` : ''
      const fromDash  = srcDashName  ? bq(srcDashName)  : (srcDashId  != null ? `לוח ${srcDashId}`  : '?')
      const toDash    = destDashName ? bq(destDashName) : (destDashId != null ? `לוח ${destDashId}` : '?')
      lines.push(`${panelPart}מלוח ${fromDash}${ownerPart} ללוח ${toDash}`)

    } else if (entry.entity_type === 'device') {
      const destPanelId   = toInt(next.panel_id)
      const destPanelMeta = destPanelId != null ? panelMetaById.value[destPanelId] : null
      const destPanelName = destPanelMeta?.name || null
      const destDashId    = destPanelMeta?.dashboardId != null ? destPanelMeta.dashboardId : null
      const destDashName  = destDashId != null ? (dashboardNameById.value[destDashId] || null) : null

      const fromPanel = srcPanelName  ? `פאנל ${bq(srcPanelName)}`  : (srcPanelId  != null ? `פאנל ${srcPanelId}`  : null)
      const fromDash  = srcDashName   ? `לוח ${bq(srcDashName)}`    : (srcDashId   != null ? `לוח ${srcDashId}`    : null)
      const toPanel   = destPanelName ? `פאנל ${bq(destPanelName)}` : (destPanelId != null ? `פאנל ${destPanelId}` : null)
      const toDash    = destDashName  ? `לוח ${bq(destDashName)}`   : (destDashId  != null ? `לוח ${destDashId}`   : null)

      const fromStr = [fromPanel, fromDash].filter(Boolean).join(' בתוך ')
      const toStr   = [toPanel,   toDash  ].filter(Boolean).join(' בתוך ')
      lines.push(`הועתק מ${fromStr || '?'}${ownerPart} אל ${toStr || '?'}`)
    }

    return lines
  }

  if (entry.action_type === 'create') {
    if (entry.entity_type === 'device') {
      if (next.ip)          lines.push(`כתובת: ${b(next.ip)}`)
      if (next.type)        lines.push(`סוג: ${esc(deviceTypeLabel(next.type))}`)
      if (next.is_critical) lines.push('סומן כקריטי')
    }
    return lines
  }

  if (entry.action_type === 'delete') {
    if (entry.entity_type === 'device') {
      if (prev.ip)   lines.push(`כתובת: ${b(prev.ip)}`)
      if (prev.type) lines.push(`סוג: ${esc(deviceTypeLabel(prev.type))}`)
    }
    return lines
  }

  // update — panel move
  if (entry.entity_type === 'device') {
    const prevPanelId = toInt(prev.panel_id)
    const nextPanelId = toInt(next.panel_id)
    if (prevPanelId != null && nextPanelId != null && prevPanelId !== nextPanelId) {
      const prevName = panelMetaById.value[prevPanelId]?.name || `פאנל ${prevPanelId}`
      const nextName = panelMetaById.value[nextPanelId]?.name || `פאנל ${nextPanelId}`
      lines.push(`הועבר מהפאנל ${bq(prevName)} לפאנל ${bq(nextName)}`)
    }
  }

  // update — topology edge re-wired to different nodes
  if (entry.entity_type === 'topology_edge') {
    const prevA = toInt(prev.node_a_id), prevB = toInt(prev.node_b_id)
    const nextA = toInt(next.node_a_id), nextB = toInt(next.node_b_id)
    if ((prevA != null || prevB != null) && (prevA !== nextA || prevB !== nextB)) {
      lines.push(`חיווט שונה מ ${bq(topologyNodeName(prevA))} – ${bq(topologyNodeName(prevB))} ל ${bq(topologyNodeName(nextA))} – ${bq(topologyNodeName(nextB))}`)
    }
  }

  // update — field-level diff
  if (prev.name != null && next.name != null && prev.name !== next.name) {
    lines.push(`שם שונה מ ${bq(prev.name)} ל ${bq(next.name)}`)
  }
  if (prev.title != null && next.title != null && prev.title !== next.title) {
    lines.push(`כותרת שונתה מ ${bq(prev.title)} ל ${bq(next.title)}`)
  }
  if (prev.color != null && next.color != null && prev.color !== next.color) {
    lines.push(`צבע שונה ל ${b(next.color)}`)
  }
  if (next.ip != null && String(prev.ip ?? '') !== String(next.ip)) {
    const oldIp = prev.ip ? ` מ ${b(prev.ip)}` : ''
    lines.push(`כתובת IP שונתה${oldIp} ל ${b(next.ip)}`)
  }
  if (next.type != null && String(prev.type ?? '') !== String(next.type)) {
    lines.push(`סוג שונה ל: ${esc(deviceTypeLabel(String(next.type)))}`)
  }
  if (String(prev.is_critical ?? '') !== String(next.is_critical ?? '') &&
      (prev.is_critical != null || next.is_critical != null)) {
    lines.push(next.is_critical ? 'קריטיות הופעלה' : 'קריטיות בוטלה')
  }
  if (String(prev.notifications_muted ?? '') !== String(next.notifications_muted ?? '') &&
      (prev.notifications_muted != null || next.notifications_muted != null)) {
    lines.push(next.notifications_muted ? 'התראות הושתקו' : 'התראות הופעלו')
  }
  if ('note' in prev || 'note' in next) {
    const oldNote = (prev.note ?? '').trim()
    const newNote = (next.note ?? '').trim()
    if (oldNote !== newNote) {
      if (!oldNote && newNote) lines.push(`הערה נוספה: <em>${esc(newNote)}</em>`)
      else if (oldNote && !newNote) lines.push(`הערה הוסרה (הייתה: <em>${esc(oldNote)}</em>)`)
      else lines.push(`הערה עודכנה מ <em>${esc(oldNote)}</em> ל <em>${esc(newNote)}</em>`)
    }
  }

  return lines
}

// ── Navigation ──────────────────────────────────────────────────────────────

function entryTopologyId(entry) {
  const payload = entry.action_type === 'delete'
    ? (entry.previous_value || {})
    : (entry.new_value || entry.previous_value || {})
  return toInt(payload.topology_id)
}

function hasEntityRoute(entry) {
  const id = toInt(entry.entity_id)
  if (id == null) return false
  if (entry.entity_type === 'device') return true
  if (entry.entity_type === 'dashboard') return true
  if (entry.entity_type === 'panel') return panelMetaById.value[id]?.dashboardId != null
  if (entry.entity_type === 'topology') return true
  if (entry.entity_type === 'topology_node' || entry.entity_type === 'topology_edge' || entry.entity_type === 'topology_block') {
    return entryTopologyId(entry) != null
  }
  return false
}

function navigateToEntity(entry) {
  const id = toInt(entry.entity_id)
  if (id == null) return
  if (entry.entity_type === 'device') {
    router.push('/device/' + id)
  } else if (entry.entity_type === 'dashboard') {
    router.push('/panel/' + id)
  } else if (entry.entity_type === 'panel') {
    const dashboardId = panelMetaById.value[id]?.dashboardId
    if (dashboardId != null) router.push('/panel/' + dashboardId)
  } else if (entry.entity_type === 'topology') {
    router.push('/topologies/' + id)
  } else if (entry.entity_type === 'topology_node' || entry.entity_type === 'topology_edge' || entry.entity_type === 'topology_block') {
    const topologyId = entryTopologyId(entry)
    if (topologyId != null) router.push('/topologies/' + topologyId)
  }
}

function navigateToPanel(dashboardId) {
  if (dashboardId != null) router.push('/panel/' + dashboardId)
}

function navigateToTopology(topologyId) {
  if (topologyId != null) router.push('/topologies/' + topologyId)
}

// ── Misc ────────────────────────────────────────────────────────────────────

function formatDate(value) {
  return formatDateTime24(value)
}

function toInt(value) {
  const parsed = Number(value)
  return Number.isInteger(parsed) ? parsed : null
}

// ── Data fetching ────────────────────────────────────────────────────────────

async function fetchDashboardContext(signal) {
  const nextDashboardNames = {}
  const nextPanelMeta = {}

  try {
    const response = await apiService.getDashboards({ signal })
    const dashboards = Array.isArray(response.data) ? response.data : []

    dashboards.forEach((dashboard) => {
      const id = toInt(dashboard?.id)
      if (id != null) nextDashboardNames[id] = dashboard?.name || `#${id}`
    })

    await Promise.all(dashboards.map(async (dashboard) => {
      const id = toInt(dashboard?.id)
      if (id == null) return
      try {
        const detailResponse = await apiService.getDashboard(id, { signal })
        const panels = Array.isArray(detailResponse.data?.panels) ? detailResponse.data.panels : []
        panels.forEach((panel) => {
          const panelID = toInt(panel?.id)
          if (panelID == null) return
          nextPanelMeta[panelID] = { name: panel?.name || '', dashboardId: id }
        })
      } catch (err) {
        if (isAbortError(err)) throw err
      }
    }))
  } catch (err) {
    if (isAbortError(err)) throw err
  }

  dashboardNameById.value = nextDashboardNames
  panelMetaById.value = nextPanelMeta
}

async function fetchTopologyContext(signal) {
  const nextTopologyNames = {}
  const nextNodeMeta = {}

  try {
    const response = await apiService.getTopologies({ signal })
    const topologies = Array.isArray(response.data) ? response.data : []

    topologies.forEach((topology) => {
      const id = toInt(topology?.id)
      if (id != null) nextTopologyNames[id] = topology?.name || `#${id}`
    })

    await Promise.all(topologies.map(async (topology) => {
      const id = toInt(topology?.id)
      if (id == null) return
      try {
        const detailResponse = await apiService.getTopology(id, { signal })
        const nodes = Array.isArray(detailResponse.data?.nodes) ? detailResponse.data.nodes : []
        nodes.forEach((node) => {
          const nodeId = toInt(node?.id)
          if (nodeId == null) return
          nextNodeMeta[nodeId] = { name: node?.name || '', topologyId: id }
        })
      } catch (err) {
        if (isAbortError(err)) throw err
      }
    }))
  } catch (err) {
    if (isAbortError(err)) throw err
  }

  topologyNameById.value = nextTopologyNames
  topologyNodeNameById.value = nextNodeMeta
}

async function fetchHistory() {
  const controller = requests.begin('load')
  try {
    loading.value = true
    error.value = null
    await Promise.all([fetchDashboardContext(controller.signal), fetchTopologyContext(controller.signal)])
    if (!requests.isCurrent('load', controller)) return

    const params = {}
    if (filters.value.from) params.from = toUTCParam(filters.value.from)
    if (filters.value.to)   params.to   = toUTCParam(filters.value.to)

    const response = await apiService.getChangeHistory(params, { signal: controller.signal })
    if (!requests.isCurrent('load', controller)) return
    rows.value = Array.isArray(response.data) ? response.data : []
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('load', controller)) return
    error.value = translateApiError(err, 'שגיאה בטעינת ההיסטוריה')
  } finally {
    if (requests.isCurrent('load', controller)) loading.value = false
    requests.clear('load', controller)
  }
}

function resetFilters() {
  filters.value = { actionTypes: [], entityTypes: [], from: hoursAgoStr(24), to: todayStr() }
  searchQuery.value = ''
  fetchHistory()
}

let _dateTimer = null
watch([() => filters.value.from, () => filters.value.to], () => {
  clearTimeout(_dateTimer)
  _dateTimer = setTimeout(fetchHistory, 500)
})

function onDocClick(e) {
  if (actionDropdownRef.value && !actionDropdownRef.value.contains(e.target)) actionOpen.value = false
  if (entityDropdownRef.value && !entityDropdownRef.value.contains(e.target)) entityOpen.value = false
}

onMounted(() => {
  fetchHistory()
  document.addEventListener('mousedown', onDocClick)
})
onUnmounted(() => {
  clearTimeout(_dateTimer)
  requests.abortAll()
  document.removeEventListener('mousedown', onDocClick)
})
</script>

<style scoped>
.multiselect-trigger {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.5rem;
  width: 160px;
  padding: 0.375rem 0.75rem;
  font-size: 0.875rem;
  color: #e2e8f0;
  background: #334155;
  border: 1px solid #475569;
  border-radius: 0.5rem;
  cursor: pointer;
  transition: border-color 0.15s;
  white-space: nowrap;
}
.multiselect-trigger:hover { border-color: #60a5fa; }

.multiselect-arrow {
  font-size: 0.7rem;
  color: #94a3b8;
  transition: transform 0.15s;
  flex-shrink: 0;
}
.multiselect-arrow-open { transform: rotate(180deg); }

.multiselect-dropdown {
  position: absolute;
  top: calc(100% + 4px);
  right: 0;
  min-width: 180px;
  max-height: 220px;
  overflow-y: auto;
  background: #1e293b;
  border: 1px solid #334155;
  border-radius: 0.69rem;
  box-shadow: 0 8px 28px rgba(0, 0, 0, 0.28);
  z-index: 50;
  padding: 0.25rem;
}

.multiselect-option {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.35rem 0.6rem;
  border-radius: 0.33rem;
  cursor: pointer;
  font-size: 0.82rem;
  color: #e2e8f0;
  user-select: none;
}
.multiselect-option:hover { background: rgba(96, 165, 250, 0.1); }
.multiselect-selectall {
  border-bottom: 1px solid #334155;
  margin-bottom: 0.25rem;
  padding-bottom: 0.45rem;
}

.action-pill {
  display: inline-flex;
  align-items: center;
  border-radius: 9999px;
  padding: 2px 10px;
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}

.action-pill-create {
  background: rgba(16, 185, 129, 0.15);
  color: #34d399;
}

.action-pill-update {
  background: rgba(59, 130, 246, 0.15);
  color: #60a5fa;
}

.action-pill-delete {
  background: rgba(239, 68, 68, 0.15);
  color: #f87171;
}

.action-pill-copy {
  background: rgba(139, 92, 246, 0.15);
  color: #a78bfa;
}

.action-pill-reorder {
  background: rgba(245, 158, 11, 0.15);
  color: #fbbf24;
}

.name-link {
  background: none;
  border: none;
  padding: 0;
  font: inherit;
  color: inherit;
  cursor: pointer;
  text-decoration: underline;
  text-underline-offset: 2px;
  text-decoration-color: rgba(148, 163, 184, 0.4);
}
.name-link:hover { text-decoration-color: rgba(203, 213, 225, 1); }

/* ── Counting cards ─────────────────────────────────────────────────────── */
.hist-stats-card {
  padding: 0;
  overflow: hidden;
}

.hist-stats-primary {
  display: flex;
  align-items: center;
  min-height: 90px;
}

.hist-stat-main {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 1.1rem 2rem;
}

.hist-stat-num {
  font-size: 2.75rem;
  font-weight: 800;
  line-height: 1;
  font-variant-numeric: tabular-nums;
}

.hist-stat-lbl {
  font-size: 0.875rem;
  font-weight: 600;
  color: #cbd5e1;
  margin-top: 0.35rem;
  white-space: nowrap;
  text-align: center;
  letter-spacing: 0.01em;
}

.hist-stat-sep {
  width: 1px;
  height: 52px;
  background: rgba(71, 85, 105, 0.5);
  flex-shrink: 0;
}

.hist-stat-green { color: #34d399; }
.hist-stat-red   { color: #f87171; }

.hist-more-btn {
  display: inline-flex;
  align-items: center;
  gap: 0.3rem;
  padding: 0.35rem 0.7rem;
  font-size: 0.78rem;
  font-weight: 600;
  color: #64748b;
  background: transparent;
  border: 1px solid rgba(71, 85, 105, 0.45);
  border-radius: 0.54rem;
  cursor: pointer;
  margin-inline-start: auto;
  margin-inline-end: 1rem;
  transition: color 0.15s, border-color 0.15s;
  white-space: nowrap;
}
.hist-more-btn:hover {
  color: #e2e8f0;
  border-color: #60a5fa;
}

.hist-more-arrow {
  font-size: 0.65rem;
  transition: transform 0.2s;
}
.hist-more-arrow.open { transform: rotate(180deg); }

.hist-stats-expanded {
  border-top: 1px solid rgba(71, 85, 105, 0.35);
}

.hist-group {
  display: flex;
  align-items: center;
  gap: 1rem;
  padding: 0.6rem 1.4rem;
  border-top: 1px solid rgba(71, 85, 105, 0.18);
}
.hist-group:first-child { border-top: none; }

.hist-group-title {
  font-size: 0.75rem;
  font-weight: 700;
  letter-spacing: 0.07em;
  text-transform: uppercase;
  color: #64748b;
  min-width: 80px;
  white-space: nowrap;
}

.hist-group-cards {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  flex-wrap: wrap;
}

.hist-mini-card {
  display: inline-flex;
  align-items: baseline;
  gap: 0.35rem;
  padding: 0.32rem 0.75rem;
  border-radius: 0.54rem;
  background: rgba(255, 255, 255, 0.04);
  border: 1px solid transparent;
}

.hist-mini-num {
  font-size: 1.15rem;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
  line-height: 1;
}

.hist-mini-lbl {
  font-size: 0.8rem;
  font-weight: 500;
  opacity: 0.8;
  white-space: nowrap;
}

.hist-mini-green  { color: #34d399; border-color: rgba(52, 211, 153, 0.2); }
.hist-mini-red    { color: #f87171; border-color: rgba(248, 113, 113, 0.2); }
.hist-mini-blue   { color: #60a5fa; border-color: rgba(96, 165, 250, 0.2); }
.hist-mini-cyan   { color: #22d3ee; border-color: rgba(34, 211, 238, 0.2); }
.hist-mini-purple { color: #a78bfa; border-color: rgba(167, 139, 250, 0.2); }
.hist-mini-orange { color: #fb923c; border-color: rgba(251, 146, 60, 0.2); }
.hist-mini-slate  { color: #94a3b8; border-color: rgba(148, 163, 184, 0.2); }
.hist-mini-amber  { color: #fbbf24; border-color: rgba(251, 191, 36, 0.2); }
.hist-mini-teal   { color: #2dd4bf; border-color: rgba(45, 212, 191, 0.2); }
</style>
