<template>
  <Teleport to="body">
    <div
      v-if="isVisible"
      class="fixed bottom-4 left-4 z-50 w-[24rem] max-w-[calc(100vw-2rem)] space-y-2"
    >
      <div class="flex items-center justify-between rounded-lg border border-dark-border bg-dark-card/95 px-3 py-2 shadow-lg">
        <button
          class="flex items-center gap-2 text-xs text-dark-muted hover:text-dark-text transition-colors"
          type="button"
          @click="collapsed = !collapsed"
        >
          <svg
            :class="['w-3 h-3 transition-transform duration-200', collapsed ? 'rotate-180' : '']"
            fill="none" stroke="currentColor" stroke-width="2.5"
            viewBox="0 0 24 24"
          >
            <path stroke-linecap="round" stroke-linejoin="round" d="M19 9l-7 7-7-7" />
          </svg>
          {{ notifications.length }} שינויי סטטוס
        </button>
        <button
          class="text-xs text-dark-muted hover:text-dark-text transition-colors"
          type="button"
          @click="statusNotificationsStore.clearAll()"
        >
          סגור הכל
        </button>
      </div>

      <div v-if="!collapsed" ref="listEl" class="status-notification-list space-y-2 overflow-y-auto pr-1">
        <div
          v-for="item in notifications"
          :key="item.id"
          class="status-notification-item rounded-lg border border-dark-border bg-dark-card/95 p-3 shadow-lg"
        >
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <div class="flex items-center gap-1.5">
                <component
                  :is="item.deviceId ? 'button' : 'div'"
                  class="bidi-text truncate text-sm font-semibold text-dark-text text-right"
                  :class="item.deviceId ? 'hover:text-blue-400 transition-colors cursor-pointer' : ''"
                  @click="item.deviceId && goToDevice(item)"
                >{{ item.deviceName }}</component>
                <span v-if="item.isCritical" class="critical-badge">קריטי</span>
                <span v-if="item.id === latestId" class="latest-badge">הכי חדש</span>
              </div>
              <div v-if="item.ip" class="truncate text-xs font-mono text-dark-muted" dir="ltr">{{ item.ip }}</div>
              <div class="truncate text-xs text-dark-muted">
                <button
                  v-if="item.dashboardId"
                  type="button"
                  class="bidi-text hover:text-blue-400 transition-colors cursor-pointer"
                  @click="goDashboard(item)"
                >{{ item.dashboardName }}</button>
                <span v-else class="bidi-text">{{ item.dashboardName }}</span>
                /
                <span class="bidi-text">{{ item.panelName }}</span>
              </div>
            </div>
            <button
              class="rounded p-1 text-dark-muted hover:text-dark-text hover:bg-dark-surface transition-colors"
              type="button"
              :aria-label="$t('common.close')"
              @click="statusNotificationsStore.remove(item.id)"
            >
              ×
            </button>
          </div>

          <div v-if="item.note" class="mt-1.5 text-xs text-dark-muted/80 bidi-text line-clamp-2">{{ item.note }}</div>

          <div class="mt-2 flex items-center gap-2 text-xs flex-wrap">
            <span v-if="item.prevStatus" :class="['rounded-full px-2 py-0.5 font-semibold', statusClass(item.prevStatus)]">
              {{ statusLabel(item.prevStatus) }}
            </span>
            <span v-if="item.prevStatus" class="text-dark-muted">←</span>
            <span :class="['rounded-full px-2 py-0.5 font-semibold', statusClass(item.newStatus)]">
              {{ statusLabel(item.newStatus) }}
            </span>
          </div>

          <div class="mt-2 text-xs text-dark-muted">
            {{ formatTimestamp(item.timestamp) }}
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<script setup>
import { computed, nextTick, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useStatusNotificationsStore } from '../store/statusNotifications'
import { formatDateTime24 } from '../utils/dateTime'

const { t } = useI18n()
const router = useRouter()
const statusNotificationsStore = useStatusNotificationsStore()
statusNotificationsStore.hydrate()

const listEl = ref(null)
const collapsed = ref(false)

function goToDevice(item) {
  // Clicking a notification for the device already open (or a fast double
  // click) navigates to the current route again - vue-router rejects that
  // as a duplicated navigation. Swallow it; there's nothing to recover from.
  router.push(`/device/${item.deviceId}`).catch(() => {})
  statusNotificationsStore.remove(item.id)
}

function goDashboard(item) {
  router.push(`/panel/${item.dashboardId}`).catch(() => {})
  statusNotificationsStore.remove(item.id)
}

const notifications = computed(() => statusNotificationsStore.notifications)
const isVisible = computed(() => notifications.value.length > 0)
const latestId = computed(() => (
  notifications.value.length
    ? notifications.value.reduce((latest, item) => (item.id > latest.id ? item : latest)).id
    : null
))

// Auto-expand when a new notification arrives while collapsed
watch(() => notifications.value.length, (newLen, oldLen) => {
  if (newLen > oldLen) collapsed.value = false
  nextTick(() => {
    if (listEl.value) {
      listEl.value.scrollTop = listEl.value.scrollHeight
    }
  })
})

function statusClass(status) {
  const normalized = String(status || '').toUpperCase()
  switch (normalized) {
    case 'UP':
      return 'bg-status-up/20 text-green-300'
    case 'DOWN':
      return 'bg-status-down/20 text-red-300'
    case 'FLICKERING':
      return 'bg-status-flickering/20 text-yellow-300'
    default:
      return 'bg-gray-600/30 text-gray-200'
  }
}

function statusLabel(status) {
  const normalized = String(status || '').toLowerCase()
  if (normalized === 'up' || normalized === 'down' || normalized === 'flickering') {
    return t(`common.status.${normalized}`)
  }
  return t('common.status.unknown')
}

function formatTimestamp(value) {
  return formatDateTime24(value)
}
</script>

<style scoped>
.status-notification-list {
  max-height: calc((108px * 5) + (0.5rem * 4));
}

.status-notification-item {
  min-height: 108px;
}

.critical-badge {
  flex-shrink: 0;
  font-size: 10px;
  font-weight: 700;
  padding: 1px 5px;
  border-radius: 9999px;
  background: rgba(251, 146, 60, 0.18);
  color: #fb923c;
  border: 1px solid rgba(251, 146, 60, 0.35);
  letter-spacing: 0.02em;
}

.latest-badge {
  flex-shrink: 0;
  font-size: 10px;
  font-weight: 700;
  padding: 1px 5px;
  border-radius: 9999px;
  background: rgba(96, 165, 250, 0.18);
  color: #60a5fa;
  border: 1px solid rgba(96, 165, 250, 0.35);
  letter-spacing: 0.02em;
}
</style>
