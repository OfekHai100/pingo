<template>
  <Teleport to="body">
    <div v-if="show" class="fixed inset-0 z-50 overflow-y-auto" aria-labelledby="modal-title" role="dialog" aria-modal="true">
      <div class="flex items-end justify-center min-h-screen pt-4 px-4 pb-20 text-center sm:block sm:p-0">
        <!-- Background overlay -->
        <div class="fixed inset-0 bg-black bg-opacity-60 transition-opacity" aria-hidden="true"></div>

        <!-- Modal panel -->
        <div class="inline-block align-bottom bg-dark-card rounded-lg text-right overflow-hidden shadow-xl transform transition-all sm:my-8 sm:align-middle sm:max-w-lg sm:w-full border border-dark-border">
          <div class="bg-dark-card px-4 pt-5 pb-4 sm:p-4 sm:pb-4">
            <div class="sm:flex sm:items-start">
              <!-- Alert Icon -->
              <div :class="['mx-auto flex-shrink-0 flex items-center justify-center h-12 w-12 rounded-full sm:mx-0 sm:h-10 sm:w-10', iconClass]">
                <svg class="h-6 w-6 text-white" xmlns="http://www.w3.org/2000/svg" fill="none" viewBox="0 0 24 24" stroke="currentColor" aria-hidden="true">
                  <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v2m0 4h.01m-6.938 4h13.856c1.54 0 2.502-1.667 1.732-3L13.732 4c-.77-1.333-2.694-1.333-3.464 0L3.34 16c-.77 1.333.192 3 1.732 3z" />
                </svg>
              </div>

              <!-- Alert Content -->
              <div class="mt-3 text-center sm:mt-0 sm:mr-4 sm:text-right flex-1 min-w-0">
                <h3 class="text-lg leading-6 font-bold bidi-text" id="modal-title">
                  <button
                    v-if="alert.deviceId"
                    type="button"
                    class="text-dark-text hover:text-blue-400 transition-colors cursor-pointer"
                    @click="goToDevice"
                  >{{ alert.deviceName || 'התראה' }}</button>
                  <span v-else class="text-dark-text">{{ alert.deviceName || 'התראה' }}</span>
                </h3>
                <div v-if="alert.ip" class="mt-0.5 text-xs font-mono text-dark-muted" dir="ltr">{{ alert.ip }}</div>
                <div v-if="alert.dashboardName || alert.panelName" class="mt-0.5 text-xs text-dark-muted">
                  <button
                    v-if="alert.dashboardId"
                    type="button"
                    class="bidi-text hover:text-blue-400 transition-colors cursor-pointer"
                    @click="goToDashboard"
                  >{{ alert.dashboardName }}</button>
                  <span v-else class="bidi-text">{{ alert.dashboardName }}</span>
                  <span v-if="alert.dashboardName && alert.panelName"> / </span>
                  <span class="bidi-text">{{ alert.panelName }}</span>
                </div>
                <div v-if="alert.newStatus" class="mt-3 flex items-center gap-2 flex-wrap justify-end">
                  <span :class="['rounded-full px-2.5 py-0.5 text-xs font-semibold', statusClass(alert.prevStatus)]">
                    {{ statusLabel(alert.prevStatus) }}
                  </span>
                  <span class="text-dark-muted text-xs">←</span>
                  <span :class="['rounded-full px-2.5 py-0.5 text-xs font-semibold', statusClass(alert.newStatus)]">
                    {{ statusLabel(alert.newStatus) }}
                  </span>
                </div>
                <div v-else class="mt-2">
                  <p class="text-sm text-dark-muted">{{ alert.message }}</p>
                </div>
                <div v-if="alert.note" class="mt-2 text-sm text-dark-muted/90 bidi-text">{{ alert.note }}</div>
                <p v-if="alert.timestamp" class="mt-2 text-xs text-dark-muted/70">
                  {{ formatDate(alert.timestamp) }}
                </p>
              </div>
            </div>
          </div>

          <!-- Modal Actions -->
          <div class="bg-dark-surface px-4 py-3 sm:px-6 sm:flex sm:flex-row-reverse border-t border-dark-border">
            <button
              type="button"
              @click="acknowledgeAlert"
              class="w-full inline-flex justify-center rounded-md border border-transparent shadow-sm px-4 py-2 bg-blue-600 text-base font-medium text-white hover:bg-blue-700 focus:outline-none focus:ring-2 focus:ring-offset-2 focus:ring-blue-500 sm:ml-3 sm:w-auto sm:text-sm transition-colors"
            >
              {{ $t('common.confirm') }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<script setup>
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAlertStore } from '../store/alerts'
import { formatDateTime24 } from '../utils/dateTime'

const props = defineProps({
  show: { type: Boolean, required: true },
  alert: { type: Object, default: null }
})

const emit = defineEmits(['close'])
const { t } = useI18n()
const router = useRouter()
const alertStore = useAlertStore()

function goToDevice() {
  router.push(`/device/${props.alert.deviceId}`)
  closeModal()
}

function goToDashboard() {
  router.push(`/panel/${props.alert.dashboardId}`)
  closeModal()
}

const iconClass = computed(() => {
  const s = String(props.alert.newStatus || '').toUpperCase()
  if (s === 'DOWN') return 'bg-red-600'
  if (s === 'FLICKERING') return 'bg-yellow-400'
  if (s === 'UP') return 'bg-green-600'
  return props.alert.isCritical ? 'bg-red-600' : 'bg-yellow-600'
})

function statusClass(status) {
  switch (String(status || '').toUpperCase()) {
    case 'UP':         return 'bg-green-500/20 text-green-300 border border-green-500/30'
    case 'DOWN':       return 'bg-red-500/20 text-red-300 border border-red-500/30'
    case 'FLICKERING': return 'bg-yellow-400/20 text-yellow-300 border border-yellow-400/30'
    default:           return 'bg-gray-600/20 text-gray-400 border border-gray-500/30'
  }
}

function statusLabel(status) {
  const key = String(status || '').toLowerCase()
  if (key === 'up' || key === 'down' || key === 'flickering') return t(`common.status.${key}`)
  return t('common.status.unknown')
}

function closeModal() { emit('close') }

async function acknowledgeAlert() {
  await alertStore.acknowledgeAlert(props.alert)
  closeModal()
}

function formatDate(timestamp) { return formatDateTime24(timestamp) }
</script>
