<template>
  <div class="w-full px-4 py-6">
    <div class="flex justify-between items-center mb-6">
      <div>
        <h1 class="text-2xl font-bold">{{ $t('dashboard.myDashboards') }}</h1>
        <p class="text-lg text-dark-muted mt-0.5">שבוע {{ currentWeekNumber }}</p>
      </div>
      <div class="flex gap-2">
        <button class="btn-secondary" @click="$router.push('/summary')">סיכום רשת</button>
        <div class="relative" @click.stop>
          <button class="btn-primary flex items-center gap-1.5" :disabled="working || importBusy" @click="showAddMenu = !showAddMenu">
            {{ $t('dashboard.addDashboard') }}
            <svg class="w-3.5 h-3.5 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M19 9l-7 7-7-7"/>
            </svg>
          </button>
          <div v-if="showAddMenu" class="add-dashboard-menu">
            <button class="add-dashboard-menu-item" :disabled="working" @click="openCreateDashboardDialog(); showAddMenu = false">לוח בקרה חדש</button>
            <button class="add-dashboard-menu-item" :disabled="importBusy" @click="handleImport(); showAddMenu = false">{{ importBusy ? 'טוען...' : 'ייבוא מהפינגווין' }}</button>
          </div>
        </div>
      </div>
    </div>

    <div v-if="!loading && dashboards.length" class="mb-4">
      <input
        v-model="searchQuery"
        class="form-input w-full text-right"
        type="text"
        placeholder="חיפוש לפי שם פאנל, שם התקן או כתובת IP..."
      >
    </div>

    <div v-if="error || actionError" class="bg-red-900/30 border-r-4 border-red-500 text-red-300 p-4 rounded mb-4">
      <p>{{ actionError || error }}</p>
    </div>

    <div v-if="!loading && dashboards.length" class="space-y-3 mb-6">
      <div class="flex items-center justify-between">
        <HostNetworkIndicators />
        <button
          type="button"
          class="mute-filter-toggle"
          :class="{ 'mute-filter-toggle-active': hideMutedFleet }"
          @click="toggleHideMutedFleet"
        >
          <span class="mute-filter-toggle-track"><span class="mute-filter-toggle-knob"></span></span>
          <span class="mute-filter-toggle-label">התעלם ממושתקים</span>
        </button>
      </div>

      <div class="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-3">
        <div class="card p-3 text-center">
          <div class="stat-lbl text-dark-muted">לוחות</div>
          <div class="stat-num text-dark-text">{{ displayStats.dashboards }}</div>
        </div>
        <div class="card p-3 text-center">
          <div class="stat-lbl text-dark-muted">פאנלים</div>
          <div class="stat-num text-dark-text">{{ displayStats.panels }}</div>
        </div>
        <div class="card p-3 text-center">
          <div class="stat-lbl text-dark-muted">סה"כ התקנים</div>
          <div class="stat-num text-dark-text cursor-pointer hover:opacity-75 transition-opacity" @click="navigateToFleetDevices()">{{ displayStats.total }}</div>
          <div v-if="displayStats.uniqueIPs !== displayStats.total" class="text-xs text-dark-muted mt-1">({{ displayStats.uniqueIPs }} כתובות)</div>
        </div>
        <div class="card p-3 text-center">
          <div class="stat-lbl text-dark-muted">פעילים</div>
          <div class="stat-num text-green-400 cursor-pointer hover:opacity-75 transition-opacity" @click="navigateToFleetDevices('UP')">{{ displayStats.up }}</div>
          <div v-if="displayStats.upBad || displayStats.upDegraded" class="flex justify-center gap-1 mt-1">
            <span v-if="displayStats.upBad" class="text-xs px-1 rounded bg-red-500/20 text-red-400 font-semibold">{{ displayStats.upBad }}</span>
            <span v-if="displayStats.upDegraded" class="text-xs px-1 rounded bg-yellow-400/20 text-yellow-400 font-semibold">{{ displayStats.upDegraded }}</span>
          </div>
          <div v-if="displayStats.uniqueUpIPs !== displayStats.up" class="text-xs text-dark-muted mt-1">({{ displayStats.uniqueUpIPs }} כתובות)</div>
        </div>
        <div class="card p-3 text-center">
          <div class="stat-lbl text-dark-muted">לא יציבים</div>
          <div class="stat-num text-yellow-400 cursor-pointer hover:opacity-75 transition-opacity" @click="navigateToFleetDevices('FLICKERING')">{{ displayStats.flickering }}</div>
          <div v-if="displayStats.flickeringBad || displayStats.flickeringDegraded" class="flex justify-center gap-1 mt-1">
            <span v-if="displayStats.flickeringBad" class="text-xs px-1 rounded bg-red-500/20 text-red-400 font-semibold">{{ displayStats.flickeringBad }}</span>
            <span v-if="displayStats.flickeringDegraded" class="text-xs px-1 rounded bg-yellow-400/20 text-yellow-400 font-semibold">{{ displayStats.flickeringDegraded }}</span>
          </div>
          <div v-if="displayStats.uniqueFlickeringIPs !== displayStats.flickering" class="text-xs text-dark-muted mt-1">({{ displayStats.uniqueFlickeringIPs }} כתובות)</div>
        </div>
        <div class="card p-3 text-center">
          <div class="stat-lbl text-dark-muted">לא פעילים</div>
          <div class="stat-num text-red-400 cursor-pointer hover:opacity-75 transition-opacity" @click="navigateToFleetDevices('DOWN')">{{ displayStats.down }}</div>
          <div v-if="displayStats.uniqueDownIPs !== displayStats.down" class="text-xs text-dark-muted mt-1">({{ displayStats.uniqueDownIPs }} כתובות)</div>
        </div>
      </div>

      <div class="grid grid-cols-2 sm:grid-cols-2 lg:grid-cols-4 gap-3">
        <div class="card p-3 text-center border-amber-500/30 bg-amber-500/5">
          <div class="stat-lbl text-amber-400/80">סה"כ קריטיים</div>
          <div class="stat-num text-orange-400 cursor-pointer hover:opacity-75 transition-opacity" @click="navigateToFleetDevices(null, true)">{{ displayStats.critical }}</div>
          <div v-if="displayStats.uniqueCriticalIPs !== displayStats.critical" class="text-xs text-dark-muted mt-1">({{ displayStats.uniqueCriticalIPs }} כתובות)</div>
        </div>
        <div class="card p-3 text-center border-amber-500/30 bg-amber-500/5">
          <div class="stat-lbl text-amber-400/80">קריטיים פעילים</div>
          <div class="stat-num text-green-400 cursor-pointer hover:opacity-75 transition-opacity" @click="navigateToFleetDevices('UP', true)">{{ displayStats.criticalUp }}</div>
          <div v-if="displayStats.criticalUpBad || displayStats.criticalUpDegraded" class="flex justify-center gap-1 mt-1">
            <span v-if="displayStats.criticalUpBad" class="text-xs px-1 rounded bg-red-500/20 text-red-400 font-semibold">{{ displayStats.criticalUpBad }}</span>
            <span v-if="displayStats.criticalUpDegraded" class="text-xs px-1 rounded bg-yellow-400/20 text-yellow-400 font-semibold">{{ displayStats.criticalUpDegraded }}</span>
          </div>
          <div v-if="displayStats.uniqueCriticalUpIPs !== displayStats.criticalUp" class="text-xs text-dark-muted mt-1">({{ displayStats.uniqueCriticalUpIPs }} כתובות)</div>
        </div>
        <div class="card p-3 text-center border-amber-500/30 bg-amber-500/5">
          <div class="stat-lbl text-amber-400/80">קריטיים לא יציבים</div>
          <div class="stat-num text-yellow-400 cursor-pointer hover:opacity-75 transition-opacity" @click="navigateToFleetDevices('FLICKERING', true)">{{ displayStats.criticalFlickering }}</div>
          <div v-if="displayStats.criticalFlickeringBad || displayStats.criticalFlickeringDegraded" class="flex justify-center gap-1 mt-1">
            <span v-if="displayStats.criticalFlickeringBad" class="text-xs px-1 rounded bg-red-500/20 text-red-400 font-semibold">{{ displayStats.criticalFlickeringBad }}</span>
            <span v-if="displayStats.criticalFlickeringDegraded" class="text-xs px-1 rounded bg-yellow-400/20 text-yellow-400 font-semibold">{{ displayStats.criticalFlickeringDegraded }}</span>
          </div>
          <div v-if="displayStats.uniqueCriticalFlickeringIPs !== displayStats.criticalFlickering" class="text-xs text-dark-muted mt-1">({{ displayStats.uniqueCriticalFlickeringIPs }} כתובות)</div>
        </div>
        <div class="card p-3 text-center border-amber-500/30 bg-amber-500/5">
          <div class="stat-lbl text-amber-400/80">קריטיים לא פעילים</div>
          <div class="stat-num text-red-400 cursor-pointer hover:opacity-75 transition-opacity" @click="navigateToFleetDevices('DOWN', true)">{{ displayStats.criticalDown }}</div>
          <div v-if="displayStats.uniqueCriticalDownIPs !== displayStats.criticalDown" class="text-xs text-dark-muted mt-1">({{ displayStats.uniqueCriticalDownIPs }} כתובות)</div>
        </div>
      </div>
    </div>

    <div v-if="loading" class="flex justify-center items-center h-64">
      <div class="animate-spin rounded-full h-12 w-12 border-b-2 border-blue-500"></div>
    </div>

    <div v-else-if="!dashboards.length" class="bg-dark-card p-6 rounded-lg text-center border border-dark-border">
      <p class="text-dark-muted mb-4">{{ $t('common.noResults') }}</p>
      <button class="btn-primary" :disabled="working" @click="openCreateDashboardDialog">{{ $t('dashboard.createFirst') }}</button>
    </div>

    <div v-else-if="!filteredDashboards.length" class="bg-dark-card p-6 rounded-lg text-center border border-dark-border">
      <p class="text-dark-muted">לא נמצאו לוחות בקרה התואמים את החיפוש</p>
    </div>

    <TransitionGroup
      v-else
      tag="div"
      class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4"
      :class="{ 'db-grid-dragging': isDragging }"
      name="db-card"
    >
      <div
        v-for="dashboard in orderedDashboards"
        :key="dashboard.id"
        class="card transition-colors duration-200 cursor-pointer relative group"
        :class="[getCardClasses(dashboard), isDragging ? '' : 'hover:border-blue-500']"
        :draggable="!searchQuery"
        @dragstart="onDragStart($event, dashboard)"
        @dragover="onDragOver($event, dashboard)"
        @dragleave="onDragLeave($event)"
        @dragend="onDragEnd"
        @click="handleCardClick(dashboard)"
        @contextmenu.prevent="handleCardContextMenu($event, dashboard)"
      >
        <div class="flex justify-between items-start mb-4">
          <h2 class="bidi-text text-xl font-semibold text-dark-text flex items-center gap-1.5">
            {{ dashboard.name }}
            <MutedIcon v-if="dashboard.notificationsMuted" size="xl" :title="dashboardMuteTooltip(dashboard)" />
            <span
              v-if="dashboard.loadFailed"
              class="text-amber-400"
              :title="$t('dashboard.loadFailed')"
              aria-hidden="true"
            >⚠</span>
          </h2>
          <div class="flex items-center gap-2" @click.stop>
            <div
              v-if="!searchQuery"
              class="drag-handle-dots select-none transition-opacity duration-200 opacity-0 group-hover:opacity-100"
              :class="{ 'opacity-100': isDragging && dragSrcId === dashboard.id }"
              aria-hidden="true"
            >
              <svg width="10" height="14" viewBox="0 0 10 14" fill="currentColor">
                <circle cx="2" cy="1.5" r="1.5"/><circle cx="8" cy="1.5" r="1.5"/>
                <circle cx="2" cy="7" r="1.5"/><circle cx="8" cy="7" r="1.5"/>
                <circle cx="2" cy="12.5" r="1.5"/><circle cx="8" cy="12.5" r="1.5"/>
              </svg>
            </div>
            <button class="text-blue-400 hover:text-blue-300 text-sm" :disabled="working" @click="openRenameDashboardDialog(dashboard)">{{ $t('common.edit') }}</button>
            <button class="text-red-400 hover:text-red-300 text-sm" :disabled="working" @click="openDeleteDashboardDialog(dashboard)">{{ $t('common.delete') }}</button>
          </div>
        </div>

        <div class="flex justify-between items-center mb-1">
          <span class="text-sm text-dark-muted">פאנלים:</span>
          <span class="font-bold">{{ dashboard.panelCount || 0 }}</span>
        </div>
        <div class="flex justify-between items-center mb-2">
          <span class="text-sm text-dark-muted">{{ $t('dashboard.totalDevices') }}:</span>
          <span class="font-bold">
            {{ dashboard.totalDevices || 0 }}
            <span v-if="dashboard.uniqueIPs !== dashboard.totalDevices" class="text-xs font-normal text-dark-muted">({{ dashboard.uniqueIPs || 0 }} כתובות)</span>
          </span>
        </div>

        <div class="space-y-2">
          <div class="flex items-center">
            <div class="w-3 h-3 rounded-full bg-status-up mr-2"></div>
            <span class="text-sm flex-grow text-dark-muted">{{ $t('common.status.up') }}</span>
            <div class="flex items-center gap-1">
              <span v-if="dashboard.upBadDevices" class="text-xs px-1 rounded bg-red-500/20 text-red-400 font-semibold">{{ dashboard.upBadDevices }}</span>
              <span v-if="dashboard.upDegradedDevices" class="text-xs px-1 rounded bg-yellow-400/20 text-yellow-400 font-semibold">{{ dashboard.upDegradedDevices }}</span>
              <span class="font-bold text-green-400">{{ dashboard.upDevices || 0 }}</span>
              <span v-if="dashboard.uniqueUpIPs !== dashboard.upDevices" class="text-xs text-dark-muted">({{ dashboard.uniqueUpIPs || 0 }} כתובות)</span>
            </div>
          </div>
          <div class="flex items-center">
            <div class="w-3 h-3 rounded-full bg-status-flickering mr-2"></div>
            <span class="text-sm flex-grow text-dark-muted">{{ $t('common.status.flickering') }}</span>
            <div class="flex items-center gap-1">
              <span v-if="dashboard.flickeringBadDevices" class="text-xs px-1 rounded bg-red-500/20 text-red-400 font-semibold">{{ dashboard.flickeringBadDevices }}</span>
              <span v-if="dashboard.flickeringDegradedDevices" class="text-xs px-1 rounded bg-yellow-400/20 text-yellow-400 font-semibold">{{ dashboard.flickeringDegradedDevices }}</span>
              <span class="font-bold text-yellow-400">{{ dashboard.flickeringDevices || 0 }}</span>
              <span v-if="dashboard.uniqueFlickeringIPs !== dashboard.flickeringDevices" class="text-xs text-dark-muted">({{ dashboard.uniqueFlickeringIPs || 0 }} כתובות)</span>
            </div>
          </div>
          <div class="flex items-center">
            <div class="w-3 h-3 rounded-full bg-status-down mr-2"></div>
            <span class="text-sm flex-grow text-dark-muted">{{ $t('common.status.down') }}</span>
            <span class="font-bold text-red-400">{{ dashboard.downDevices || 0 }}</span>
            <span v-if="dashboard.uniqueDownIPs !== dashboard.downDevices" class="text-xs text-dark-muted">({{ dashboard.uniqueDownIPs || 0 }} כתובות)</span>
          </div>
          <div class="flex items-center">
            <div class="w-3 h-3 rounded-full bg-gray-500 mr-2"></div>
            <span class="text-sm flex-grow text-dark-muted">{{ $t('common.status.unknown') }}</span>
            <div class="flex items-center gap-1">
              <span v-if="dashboard.unknownBadDevices" class="text-xs px-1 rounded bg-red-500/20 text-red-400 font-semibold">{{ dashboard.unknownBadDevices }}</span>
              <span v-if="dashboard.unknownDegradedDevices" class="text-xs px-1 rounded bg-yellow-400/20 text-yellow-400 font-semibold">{{ dashboard.unknownDegradedDevices }}</span>
              <span class="font-bold text-gray-400">{{ dashboard.unknownDevices || 0 }}</span>
              <span v-if="dashboard.uniqueUnknownIPs !== dashboard.unknownDevices" class="text-xs text-dark-muted">({{ dashboard.uniqueUnknownIPs || 0 }} כתובות)</span>
            </div>
          </div>
          <div v-if="dashboard.criticalDevices" class="flex items-center border-t border-dark-border/40 pt-2">
            <div class="w-3 h-3 rounded-full bg-amber-500 mr-2"></div>
            <span class="text-sm flex-grow text-amber-400/80">קריטיים</span>
            <span class="font-bold text-orange-400">{{ dashboard.criticalDevices }}</span>
          </div>
        </div>
        <p v-if="dashboard.note" class="mt-3 text-xs text-dark-muted border-t border-dark-border/40 pt-2 line-clamp-2 text-right bidi-text">{{ dashboard.note }}</p>
      </div>
    </TransitionGroup>
  </div>

  <div
    v-if="dashboardContextMenu.visible"
    class="dashboard-context-menu"
    :style="dashboardContextMenuStyle"
    @click.stop
    @contextmenu.prevent.stop
  >
    <button
      type="button"
      class="dashboard-context-menu-item"
      :disabled="working"
      @click="openShareDialog(dashboardContextMenu.id)"
    >
      שתף לוח בקרה
    </button>
    <button
      type="button"
      class="dashboard-context-menu-item"
      :disabled="working || dashboardContextMenu.deviceCount === 0"
      @click="toggleDashboardNotifications"
    >
      {{ dashboardContextMenu.notificationsMuted ? 'הפעל התראות' : 'כבה התראות' }}
    </button>
  </div>

  <ShareDialog
    :show="Boolean(shareDialogState)"
    :entity-type="shareDialogState?.entityType || 'dashboard'"
    :entity-id="shareDialogState?.entityId || null"
    @close="closeShareDialog"
  />

  <NotificationSnoozeDialog
    :show="Boolean(notificationPromptState)"
    :subject-name="notificationPromptState?.name || ''"
    @close="closeNotificationPrompt"
    @select="confirmDashboardNotificationSnooze"
  />

  <AppDialog
    :show="Boolean(dashboardFormState)"
    :title="dashboardFormState?.mode === 'create' ? $t('dashboard.addDashboard') : `${$t('common.edit')} ${$t('nav.dashboard')}`"
    @close="closeDashboardFormDialog"
  >
    <form class="space-y-4" @submit.prevent="submitDashboardForm">
      <div class="space-y-2">
        <label class="block text-sm font-semibold text-dark-text" for="dashboard-name-input">{{ $t('device.name') }}</label>
        <input
          id="dashboard-name-input"
          v-model="dashboardFormState.name"
          class="form-input text-right"
          type="text"
          maxlength="255"
          required
        >
      </div>

      <div class="space-y-2">
        <label class="block text-sm font-semibold text-dark-text" for="dashboard-note-input">הערה</label>
        <textarea
          id="dashboard-note-input"
          v-model="dashboardFormState.note"
          class="form-input text-right resize-none"
          rows="3"
          maxlength="1000"
          placeholder="הוסף הערה..."
        ></textarea>
      </div>

      <div v-if="actionError" class="rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">
        {{ actionError }}
      </div>
    </form>

    <template #actions>
      <button class="btn-secondary" :disabled="working" @click="closeDashboardFormDialog">{{ $t('common.cancel') }}</button>
      <button
        class="btn-primary"
        :disabled="working || !dashboardFormState?.name?.trim()"
        @click="submitDashboardForm"
      >
        {{ $t('common.save') }}
      </button>
    </template>
  </AppDialog>

  <AppDialog
    :show="Boolean(dashboardDeleteTarget)"
    :title="`${$t('common.delete')} ${$t('nav.dashboard')}`"
    @close="closeDeleteDashboardDialog"
  >
    <p class="text-sm leading-6 text-dark-muted">
      {{ $t('common.delete') }} "<span class="bidi-text text-dark-text">{{ dashboardDeleteTarget?.name }}</span>"?
    </p>

    <div v-if="actionError" class="mt-4 rounded-lg border border-red-700 bg-red-900/30 px-3 py-2 text-sm text-red-200">
      {{ actionError }}
    </div>

    <template #actions>
      <button class="btn-secondary" :disabled="working" @click="closeDeleteDashboardDialog">{{ $t('common.cancel') }}</button>
      <button class="btn-danger" :disabled="working" @click="confirmDeleteDashboard">{{ $t('common.delete') }}</button>
    </template>
  </AppDialog>
</template>

<script setup>
import { computed, inject, reactive, ref, onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useDashboardStore } from '../store/dashboard'
import { useAuthStore } from '../store/auth'
import { storeToRefs } from 'pinia'
import websocketService from '../services/websocket'
import apiService from '../services/api'
import { createRequestAbortManager, isAbortError } from '../utils/requestAbort'
import { formatDateTime24 } from '../utils/dateTime'
import AppDialog from '../components/AppDialog.vue'
import NotificationSnoozeDialog from '../components/NotificationSnoozeDialog.vue'
import ShareDialog from '../components/ShareDialog.vue'
import MutedIcon from '../components/MutedIcon.vue'
import HostNetworkIndicators from '../components/HostNetworkIndicators.vue'
import { buildNotificationMutePayload } from '../utils/notificationMute'
import { currentReportingSunday, reportingWeekNumber } from '../utils/reportingWeek'

const { t } = useI18n()
const router = useRouter()
const dashboardStore = useDashboardStore()
const authStore = useAuthStore()
const { dashboards, loading, error, fleetStats } = storeToRefs(dashboardStore)

// Sunday-based week-of-year (Israel's calendar convention), Asia/Jerusalem-
// locked via reportingWeek.js - the same canonical helper reports/xlsx use,
// rather than a separate browser-local-time reimplementation.
const currentWeekNumber = computed(() => reportingWeekNumber(currentReportingSunday()))

const searchQuery = ref('')

// ── Drag-and-drop order ──────────────────────────────────────────────────────
const ORDER_KEY = 'pingo-dashboard-order'

function loadSavedOrder() {
  try { return JSON.parse(localStorage.getItem(ORDER_KEY) || '[]') } catch { return [] }
}

const savedOrder = ref(loadSavedOrder())
const isDragging = ref(false)
const dragSrcId = ref(null)
const dragOverId = ref(null)
const liveOrder = ref([])
const justDroppedId = ref(null)
const dragGhost = ref(null)

function initLiveOrder() {
  const all = (dashboards.value || []).map(d => d.id)
  const saved = savedOrder.value
  const inOrder = saved.filter(id => all.includes(id))
  const newOnes = all.filter(id => !saved.includes(id))
  liveOrder.value = [...inOrder, ...newOnes]
}

function onDragStart(event, dashboard) {
  if (searchQuery.value) return
  dragSrcId.value = dashboard.id
  isDragging.value = true
  justDroppedId.value = null
  initLiveOrder()

  event.dataTransfer.effectAllowed = 'move'
  event.dataTransfer.setData('text/plain', String(dashboard.id))

  const el = event.currentTarget
  const ghost = el.cloneNode(true)
  Object.assign(ghost.style, {
    width: `${el.offsetWidth}px`,
    position: 'fixed',
    top: '-9999px',
    left: '-9999px',
    opacity: '0.88',
    transform: 'rotate(2deg) scale(1.04)',
    borderRadius: '0.75rem',
    border: '1.5px solid rgba(59,130,246,0.8)',
    boxShadow: '0 30px 60px rgba(0,0,0,0.55), 0 0 0 2px rgba(59,130,246,0.25)',
    background: 'rgb(15,23,42)',
    pointerEvents: 'none',
  })
  document.body.appendChild(ghost)
  dragGhost.value = ghost
  event.dataTransfer.setDragImage(ghost, el.offsetWidth / 2, 40)
}

function onDragOver(event, dashboard) {
  event.preventDefault()
  if (!isDragging.value || dashboard.id === dragSrcId.value) return
  dragOverId.value = dashboard.id
  const order = [...liveOrder.value]
  const srcIdx = order.indexOf(dragSrcId.value)
  const tgtIdx = order.indexOf(dashboard.id)
  if (srcIdx === -1 || tgtIdx === -1 || srcIdx === tgtIdx) return
  order.splice(srcIdx, 1)
  order.splice(tgtIdx, 0, dragSrcId.value)
  liveOrder.value = order
}

function onDragLeave(event) {
  if (!event.currentTarget.contains(event.relatedTarget)) {
    dragOverId.value = null
  }
}

function onDragEnd() {
  if (isDragging.value && liveOrder.value.length) {
    savedOrder.value = [...liveOrder.value]
    localStorage.setItem(ORDER_KEY, JSON.stringify(savedOrder.value))
    justDroppedId.value = dragSrcId.value
    setTimeout(() => { justDroppedId.value = null }, 550)
  }
  isDragging.value = false
  dragSrcId.value = null
  dragOverId.value = null
  liveOrder.value = []
  if (dragGhost.value) {
    try { document.body.removeChild(dragGhost.value) } catch {}
    dragGhost.value = null
  }
}

function remainingDurationUntil(ts) {
  if (!ts) return ''
  const ms = new Date(ts).getTime()
  if (!Number.isFinite(ms)) return ''

  const totalSeconds = Math.max(0, Math.round((ms - Date.now()) / 1000))
  if (totalSeconds < 60) return `${totalSeconds} שנ׳`

  const days = Math.floor(totalSeconds / 86400)
  const hours = Math.floor((totalSeconds % 86400) / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const parts = []
  if (days) parts.push(`${days} ימים`)
  if (hours) parts.push(`${hours} ש׳`)
  if (minutes) parts.push(`${minutes} דק׳`)
  return parts.slice(0, 2).join(' ')
}

function dashboardMuteTooltip(dashboard) {
  if (!dashboard?.notificationsMuted) return ''
  if (dashboard.notificationsMutedAlways || !dashboard.notificationsMutedUntil) return 'מושתק לתמיד'
  const remaining = remainingDurationUntil(dashboard.notificationsMutedUntil)
  const untilText = formatDateTime24(dashboard.notificationsMutedUntil, '')
  return remaining ? `מושתק עד ${untilText} (עוד ${remaining})` : `מושתק עד ${untilText}`
}

function getCardClasses(dashboard) {
  if (isDragging.value) {
    if (dragSrcId.value === dashboard.id) return ['db-card-dragging']
    if (dragOverId.value === dashboard.id) return ['db-card-over']
    return []
  }
  if (justDroppedId.value === dashboard.id) return ['db-card-dropped']
  return []
}

function handleCardClick(dashboard) {
  if (isDragging.value) return
  navigateToDashboard(dashboard.id)
}

function handleCardContextMenu(event, dashboard) {
  if (isDragging.value) return
  openDashboardContextMenu(event, dashboard)
}
// ────────────────────────────────────────────────────────────────────────────

const filteredDashboards = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return dashboards.value
  return (dashboards.value || []).filter(dashboard => {
    for (const panel of (dashboard.panels || [])) {
      if (panel.name?.toLowerCase().includes(q)) return true
      for (const device of (panel.devices || [])) {
        if (device.name?.toLowerCase().includes(q)) return true
        if (device.ip?.toLowerCase().includes(q)) return true
      }
    }
    return false
  })
})

const orderedDashboards = computed(() => {
  const list = filteredDashboards.value
  const order = isDragging.value ? liveOrder.value : savedOrder.value
  if (!order.length) return list
  return [...list].sort((a, b) => {
    const ai = order.indexOf(a.id)
    const bi = order.indexOf(b.id)
    if (ai === -1 && bi === -1) return 0
    if (ai === -1) return 1
    if (bi === -1) return -1
    return ai - bi
  })
})

const triggerImportFn = inject('triggerImport', null)
const importBusy = ref(false)
const showAddMenu = ref(false)

function handleImport() {
  if (triggerImportFn) triggerImportFn()
}

// Zeroed shape used only before the first fetchDashboards completes (matches
// what this computed used to return for an empty dashboards list).
const ZERO_STATS = {
  dashboards: 0, panels: 0, total: 0, up: 0, flickering: 0, down: 0,
  uniqueIPs: 0, uniqueUpIPs: 0, uniqueFlickeringIPs: 0, uniqueDownIPs: 0,
  critical: 0, criticalUp: 0, criticalFlickering: 0, criticalDown: 0,
  uniqueCriticalIPs: 0, uniqueCriticalUpIPs: 0, uniqueCriticalFlickeringIPs: 0, uniqueCriticalDownIPs: 0,
  upDegraded: 0, upBad: 0, flickeringDegraded: 0, flickeringBad: 0,
  criticalUpDegraded: 0, criticalUpBad: 0, criticalFlickeringDegraded: 0, criticalFlickeringBad: 0,
}

// fleetStats is maintained incrementally by the store (updateDeviceStatus)
// instead of being re-derived here on every WebSocket message — this used to
// be a computed that rescanned every dashboard/panel/device on every single
// device status change, since it depended on the whole `dashboards` array.
const stats = computed(() => fleetStats.value || ZERO_STATS)

// ── "Ignore muted" toggle for the top counters ───────────────────────────────
// Opt-in only, so it deliberately skips the store's incremental fleetStats
// machinery and just rescans dashboards.value on demand — fine since it only
// runs while the toggle is on.
function normalizeStatsStatus(status) {
  const value = String(status || 'UNKNOWN').toUpperCase()
  return value === 'UP' || value === 'DOWN' || value === 'FLICKERING' ? value : 'UNKNOWN'
}

function normalizeStatsQuality(quality) {
  const value = String(quality || 'UNKNOWN').toUpperCase()
  return value === 'GOOD' || value === 'DEGRADED' || value === 'BAD' ? value : 'UNKNOWN'
}

function computeStatsExcludingMuted(dashboardsList) {
  let total = 0, up = 0, flickering = 0, down = 0
  let critical = 0, criticalUp = 0, criticalFlickering = 0, criticalDown = 0
  let upDegraded = 0, upBad = 0, flickeringDegraded = 0, flickeringBad = 0
  let criticalUpDegraded = 0, criticalUpBad = 0, criticalFlickeringDegraded = 0, criticalFlickeringBad = 0
  const allIPs = new Set(), upIPs = new Set(), flickeringIPs = new Set(), downIPs = new Set()
  const criticalIPs = new Set(), criticalUpIPs = new Set(), criticalFlickeringIPs = new Set(), criticalDownIPs = new Set()

  for (const dashboard of (dashboardsList || [])) {
    for (const panel of (dashboard.panels || [])) {
      for (const device of (panel.devices || [])) {
        if (device.notifications_muted === true) continue
        total++
        const st = normalizeStatsStatus(device.status)
        const q = normalizeStatsQuality(device.quality)
        if (device.ip) allIPs.add(device.ip)
        if (st === 'UP') {
          up++
          if (device.ip) upIPs.add(device.ip)
          if (q === 'DEGRADED') upDegraded++
          else if (q === 'BAD') upBad++
        } else if (st === 'FLICKERING') {
          flickering++
          if (device.ip) flickeringIPs.add(device.ip)
          if (q === 'DEGRADED') flickeringDegraded++
          else if (q === 'BAD') flickeringBad++
        } else if (st === 'DOWN') {
          down++
          if (device.ip) downIPs.add(device.ip)
        }
        if (device.is_critical) {
          critical++
          if (device.ip) criticalIPs.add(device.ip)
          if (st === 'UP') {
            criticalUp++
            if (device.ip) criticalUpIPs.add(device.ip)
            if (q === 'DEGRADED') criticalUpDegraded++
            else if (q === 'BAD') criticalUpBad++
          } else if (st === 'FLICKERING') {
            criticalFlickering++
            if (device.ip) criticalFlickeringIPs.add(device.ip)
            if (q === 'DEGRADED') criticalFlickeringDegraded++
            else if (q === 'BAD') criticalFlickeringBad++
          } else if (st === 'DOWN') {
            criticalDown++
            if (device.ip) criticalDownIPs.add(device.ip)
          }
        }
      }
    }
  }

  return {
    total, up, flickering, down,
    uniqueIPs: allIPs.size, uniqueUpIPs: upIPs.size, uniqueFlickeringIPs: flickeringIPs.size, uniqueDownIPs: downIPs.size,
    critical, criticalUp, criticalFlickering, criticalDown,
    uniqueCriticalIPs: criticalIPs.size, uniqueCriticalUpIPs: criticalUpIPs.size, uniqueCriticalFlickeringIPs: criticalFlickeringIPs.size, uniqueCriticalDownIPs: criticalDownIPs.size,
    upDegraded, upBad, flickeringDegraded, flickeringBad,
    criticalUpDegraded, criticalUpBad, criticalFlickeringDegraded, criticalFlickeringBad,
  }
}

function hideMutedFleetStorageKey() {
  return `pingo:v2:hide-muted-fleet:${authStore.user?.id ?? 'anonymous'}`
}

const hideMutedFleet = ref(false)

function loadHideMutedFleetState() {
  if (typeof window === 'undefined') return
  hideMutedFleet.value = window.localStorage.getItem(hideMutedFleetStorageKey()) === '1'
}

function toggleHideMutedFleet() {
  hideMutedFleet.value = !hideMutedFleet.value
  if (typeof window === 'undefined') return
  window.localStorage.setItem(hideMutedFleetStorageKey(), hideMutedFleet.value ? '1' : '0')
}

const displayStats = computed(() => {
  if (!hideMutedFleet.value) return stats.value
  return { ...stats.value, ...computeStatsExcludingMuted(dashboards.value) }
})

// Navigates to the fleet-wide device-list drill-down behind a stat card,
// matching exactly what that card is counting (status + critical-only).
function navigateToFleetDevices(status = null, critical = false) {
  const query = {}
  if (status) query.status = status
  if (critical) query.critical = 'true'
  router.push({ name: 'FleetDevices', query })
}

const working = ref(false)
const actionError = ref(null)
const requests = createRequestAbortManager()
const dashboardFormState = ref(null)
const dashboardDeleteTarget = ref(null)
const notificationPromptState = ref(null)
const shareDialogState = ref(null) // { entityType, entityId }

// ── Auto-refresh ─────────────────────────────────────────────────────────────
const AUTO_REFRESH_MS = 5_000
let _autoRefreshTimer = null
let _silentRefreshing = false

async function silentRefresh() {
  // Skip only while the user is dragging (would corrupt liveOrder) or while a
  // previous fetch is still in flight. No AbortController — passing a signal to
  // fetchDashboards causes throwIfAborted() checkpoints to cancel the fetch and
  // leaves this.dashboards unset, which is worse than running slightly long.
  if (isDragging.value || _silentRefreshing) return
  _silentRefreshing = true
  try {
    await dashboardStore.fetchDashboards({ silent: true })
    syncSubscriptions()
  } catch {
    // ignore
  } finally {
    _silentRefreshing = false
  }
}

function openShareDialog(id) {
  closeDashboardContextMenu()
  shareDialogState.value = { entityType: 'dashboard', entityId: id }
}

function closeShareDialog() {
  shareDialogState.value = null
}

const dashboardContextMenu = reactive({
  visible: false,
  id: null,
  name: '',
  notificationsMuted: false,
  deviceCount: 0,
  x: 0,
  y: 0,
})

const dashboardContextMenuStyle = computed(() => ({
  left: `${dashboardContextMenu.x}px`,
  top: `${dashboardContextMenu.y}px`,
}))

function extractError(err, fallback) {
  return err?.response?.data?.error || err?.response?.data?.message || fallback
}

function syncSubscriptions() {
  const ids = (dashboards.value || []).map(d => d.id)
  websocketService.subscribedDashboards.forEach(id => {
    if (!ids.includes(id)) websocketService.unsubscribeFromDashboard(id)
  })
  ids.forEach(id => websocketService.subscribeToDashboard(id))
}

function closeDashboardContextMenu() {
  dashboardContextMenu.visible = false
  dashboardContextMenu.id = null
  dashboardContextMenu.name = ''
  dashboardContextMenu.notificationsMuted = false
  dashboardContextMenu.deviceCount = 0
  showAddMenu.value = false
}

function openDashboardContextMenu(event, dashboard) {
  if (!dashboard) return
  if (event.target?.closest?.('button, input, textarea, select, a')) return
  const menuWidth = 188
  const menuHeight = 96
  const margin = 8
  const maxX = window.innerWidth - menuWidth - margin
  const maxY = window.innerHeight - menuHeight - margin

  dashboardContextMenu.id = dashboard.id
  dashboardContextMenu.name = dashboard.name
  dashboardContextMenu.notificationsMuted = dashboard.notificationsMuted === true
  dashboardContextMenu.deviceCount = Number(dashboard.totalDevices || 0)
  dashboardContextMenu.x = Math.min(Math.max(event.clientX, margin), maxX)
  dashboardContextMenu.y = Math.min(Math.max(event.clientY, margin), maxY)
  dashboardContextMenu.visible = true
}

function closeNotificationPrompt() {
  if (working.value) return
  notificationPromptState.value = null
}

async function refreshDashboards() {
  const controller = requests.begin('load')
  try {
    await dashboardStore.fetchDashboards({ signal: controller.signal })
    if (!requests.isCurrent('load', controller)) return
    syncSubscriptions()
  } finally {
    requests.clear('load', controller)
  }
}

function openCreateDashboardDialog() {
  actionError.value = null
  dashboardFormState.value = {
    mode: 'create',
    name: '',
    note: '',
  }
}

function openRenameDashboardDialog(dashboard) {
  actionError.value = null
  dashboardFormState.value = {
    mode: 'edit',
    id: dashboard.id,
    originalName: dashboard.name,
    name: dashboard.name,
    originalNote: dashboard.note || '',
    note: dashboard.note || '',
  }
}

function closeDashboardFormDialog() {
  if (working.value) return
  actionError.value = null
  dashboardFormState.value = null
}

async function submitDashboardForm() {
  const state = dashboardFormState.value
  if (!state) return
  const trimmedName = state.name?.trim()
  if (!trimmedName) return
  const trimmedNote = state.note ?? ''
  const nameChanged = state.mode === 'create' || trimmedName !== state.originalName
  const noteChanged = state.mode === 'edit' && trimmedNote !== state.originalNote

  if (state.mode === 'edit' && !nameChanged && !noteChanged) {
    dashboardFormState.value = null
    return
  }

  const controller = requests.begin('action')
  try {
    working.value = true
    actionError.value = null
    if (state.mode === 'create') {
      await apiService.createDashboard({ name: trimmedName }, { signal: controller.signal })
    } else {
      if (nameChanged) {
        await apiService.updateDashboard(state.id, { name: trimmedName }, { signal: controller.signal })
      }
      if (noteChanged) {
        await apiService.updateDashboardNote(state.id, { note: trimmedNote }, { signal: controller.signal })
      }
    }
    if (!requests.isCurrent('action', controller)) return
    dashboardFormState.value = null
    await refreshDashboards()
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('action', controller)) return
    actionError.value = extractError(err, t('common.error'))
  } finally {
    if (requests.isCurrent('action', controller)) {
      working.value = false
    }
    requests.clear('action', controller)
  }
}

function openDeleteDashboardDialog(dashboard) {
  actionError.value = null
  dashboardDeleteTarget.value = {
    id: dashboard.id,
    name: dashboard.name,
  }
}

function closeDeleteDashboardDialog() {
  if (working.value) return
  actionError.value = null
  dashboardDeleteTarget.value = null
}

async function confirmDeleteDashboard() {
  const dashboard = dashboardDeleteTarget.value
  if (!dashboard) return
  const controller = requests.begin('action')
  try {
    working.value = true
    actionError.value = null
    await apiService.deleteDashboard(dashboard.id, { signal: controller.signal })
    if (!requests.isCurrent('action', controller)) return
    dashboardDeleteTarget.value = null
    await refreshDashboards()
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('action', controller)) return
    actionError.value = extractError(err, t('common.error'))
  } finally {
    if (requests.isCurrent('action', controller)) {
      working.value = false
    }
    requests.clear('action', controller)
  }
}

async function toggleDashboardNotifications() {
  if (!dashboardContextMenu.id || dashboardContextMenu.deviceCount === 0) return

  const dashboardID = dashboardContextMenu.id
  const dashboardName = dashboardContextMenu.name
  const isMuted = dashboardContextMenu.notificationsMuted
  closeDashboardContextMenu()

  if (!isMuted) {
    notificationPromptState.value = {
      id: dashboardID,
      name: dashboardName,
    }
    return
  }

  const controller = requests.begin('action')
  try {
    working.value = true
    actionError.value = null
    await apiService.updateDashboardNotifications(
      dashboardID,
      { notifications_muted: false },
      { signal: controller.signal }
    )
    if (!requests.isCurrent('action', controller)) return
    await refreshDashboards()
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('action', controller)) return
    actionError.value = extractError(err, t('common.error'))
  } finally {
    if (requests.isCurrent('action', controller)) {
      working.value = false
    }
    requests.clear('action', controller)
  }
}

async function confirmDashboardNotificationSnooze(mode) {
  const prompt = notificationPromptState.value
  if (!prompt) return

  const controller = requests.begin('action')
  try {
    working.value = true
    actionError.value = null
    await apiService.updateDashboardNotifications(
      prompt.id,
      buildNotificationMutePayload(mode),
      { signal: controller.signal }
    )
    if (!requests.isCurrent('action', controller)) return
    notificationPromptState.value = null
    await refreshDashboards()
  } catch (err) {
    if (isAbortError(err) || !requests.isCurrent('action', controller)) return
    actionError.value = extractError(err, t('common.error'))
  } finally {
    if (requests.isCurrent('action', controller)) {
      working.value = false
    }
    requests.clear('action', controller)
  }
}

function navigateToDashboard(id) {
  router.push(`/panel/${id}`)
}

onMounted(() => {
  loadHideMutedFleetState()
  refreshDashboards()
  window.addEventListener('click', closeDashboardContextMenu)
  _autoRefreshTimer = setInterval(silentRefresh, AUTO_REFRESH_MS)
})

onUnmounted(() => {
  clearInterval(_autoRefreshTimer)
  requests.abortAll()
  window.removeEventListener('click', closeDashboardContextMenu)
  ;(dashboards.value || []).forEach(dashboard => {
    websocketService.unsubscribeFromDashboard(dashboard.id)
  })
})
</script>

<style scoped>
.add-dashboard-menu {
  position: absolute;
  top: calc(100% + 4px);
  left: 0;
  z-index: 200;
  min-width: 160px;
  padding: 0.35rem 0;
  background: rgba(15, 23, 42, 0.96);
  border: 1px solid rgba(71, 85, 105, 0.85);
  border-radius: 0.75rem;
  box-shadow: 0 12px 36px rgba(0, 0, 0, 0.35);
  backdrop-filter: blur(10px);
  direction: rtl;
}

.add-dashboard-menu-item {
  width: 100%;
  padding: 0.6rem 0.9rem;
  text-align: right;
  font-size: 0.9rem;
  font-weight: 700;
  color: #e2e8f0;
}

.add-dashboard-menu-item:hover:enabled {
  background: rgba(96, 165, 250, 0.14);
  color: #f8fafc;
}

.add-dashboard-menu-item:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.dashboard-context-menu {
  position: fixed;
  z-index: 90;
  width: 188px;
  padding: 0.35rem 0;
  border-radius: 0.75rem;
  border: 1px solid rgba(71, 85, 105, 0.85);
  background: rgba(15, 23, 42, 0.96);
  box-shadow: 0 24px 56px rgba(0, 0, 0, 0.3);
  backdrop-filter: blur(10px);
}

.dashboard-context-menu-item {
  width: 100%;
  padding: 0.6rem 0.9rem;
  text-align: right;
  font-size: 0.9rem;
  font-weight: 700;
  color: #e2e8f0;
}

.dashboard-context-menu-item:hover:enabled {
  background: rgba(96, 165, 250, 0.14);
  color: #f8fafc;
}

.dashboard-context-menu-item:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

/* ── Drag-and-drop animations ─────────────────────────────────────────────── */

/* FLIP: cards glide to their new grid positions */
.db-card-move {
  transition: transform 0.23s cubic-bezier(0.25, 0.46, 0.45, 0.94);
}

/* Source card while being dragged — "emptied" slot */
.db-card-dragging {
  opacity: 0.28 !important;
  transform: scale(0.94) rotate(1.5deg) !important;
  border-color: rgba(59, 130, 246, 0.65) !important;
  box-shadow: 0 20px 50px rgba(0, 0, 0, 0.45) !important;
  transition: opacity 0.1s, transform 0.1s, box-shadow 0.1s !important;
}

/* Card the ghost is hovering over — previews the drop position */
.db-card-over {
  transform: scale(1.03) translateY(-2px) !important;
  border-color: rgba(59, 130, 246, 0.55) !important;
  box-shadow: 0 0 0 2px rgba(59, 130, 246, 0.22), 0 18px 40px rgba(0, 0, 0, 0.28) !important;
  transition: transform 0.2s cubic-bezier(0.34, 1.56, 0.64, 1), box-shadow 0.2s ease !important;
}

/* Spring-back bounce when the card is released */
@keyframes db-card-bounce {
  0%   { transform: scale(0.95) rotate(0.8deg); }
  40%  { transform: scale(1.04) rotate(-0.3deg); }
  70%  { transform: scale(0.99) rotate(0.1deg); }
  100% { transform: scale(1)    rotate(0deg);   }
}

.db-card-dropped {
  animation: db-card-bounce 0.48s cubic-bezier(0.34, 1.56, 0.64, 1);
}

/* Grab cursor across the whole grid while a drag is active */
.db-grid-dragging {
  cursor: grabbing !important;
  user-select: none;
}

.db-grid-dragging .card {
  cursor: grabbing !important;
}

/* Drag handle (6-dot grip icon) */
.drag-handle-dots {
  cursor: grab;
  color: rgba(148, 163, 184, 0.45);
  line-height: 0;
  padding: 3px 4px;
  border-radius: 3px;
  transition: color 0.1s ease, background 0.1s ease;
}

.drag-handle-dots:hover {
  color: rgba(148, 163, 184, 0.9);
  background: rgba(148, 163, 184, 0.08);
}

.db-grid-dragging .drag-handle-dots {
  cursor: grabbing !important;
}

.stat-num {
  font-size: 2rem;
  font-weight: 800;
  line-height: 1;
  font-variant-numeric: tabular-nums;
}
.stat-lbl {
  font-size: 0.85rem;
  font-weight: 500;
  text-align: center;
  margin-bottom: 0.25rem;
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
  border-radius: 0.26rem;
  cursor: pointer;
  white-space: nowrap;
  transition: border-color 0.1s, color 0.1s;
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
  transition: background 0.1s;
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
  transition: transform 0.1s;
}

.mute-filter-toggle-active .mute-filter-toggle-knob {
  transform: translateX(12px);
}
</style>
