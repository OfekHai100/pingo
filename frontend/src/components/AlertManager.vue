<template>
  <div>
    <AlertModal
      :show="showCriticalAlert"
      :alert="currentCriticalAlert"
      @close="closeCriticalAlert"
    />

    <div class="fixed z-50 top-4 left-4 space-y-2">
      <AlertToast
        v-for="(toast, index) in toasts"
        :key="toast.id"
        :show="true"
        :message="toast.message"
        :type="toast.type"
        :duration="toast.duration"
        :auto-close="false"
        @close="removeToastById(toast.id)"
      />
    </div>

  </div>
</template>

<script setup>
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { useAlertStore } from '../store/alerts'
import { storeToRefs } from 'pinia'
import AlertModal from './AlertModal.vue'
import AlertToast from './AlertToast.vue'

const alertStore = useAlertStore()
const { criticalAlerts: storeCriticalAlerts, nonCriticalAlerts: storeNonCriticalAlerts } = storeToRefs(alertStore)

const showCriticalAlert = ref(false)
const currentCriticalAlert = ref(null)
const toasts = ref([])
const toastIdCounter = ref(0)
let criticalAlertTimerId = null
const toastedAlertKeys = new Set()

const criticalAlerts = computed(() => {
  return storeCriticalAlerts.value ? storeCriticalAlerts.value.filter(alert => !alert.acknowledged) : []
})

function showNextCriticalAlert() {
  if (criticalAlerts.value.length > 0) {
    currentCriticalAlert.value = criticalAlerts.value[0]
    showCriticalAlert.value = true
  }
}

function closeCriticalAlert() {
  if (currentCriticalAlert.value) {
    alertStore.dismissAlert(currentCriticalAlert.value)
  }
  showCriticalAlert.value = false
  currentCriticalAlert.value = null
  clearTimeout(criticalAlertTimerId)
  criticalAlertTimerId = setTimeout(() => {
    showNextCriticalAlert()
  }, 250)
}

function addToast(message, type = 'info', duration = 5000) {
  const id = toastIdCounter.value++
  const toast = { id, message, type, duration, timerId: null }
  toasts.value.push(toast)
  if (duration > 0) {
    toast.timerId = setTimeout(() => {
      removeToastById(id)
    }, duration)
  }
}

function removeToast(index) {
  const toast = toasts.value[index]
  if (toast?.timerId) {
    clearTimeout(toast.timerId)
    toast.timerId = null
  }
  toasts.value.splice(index, 1)
}

function removeToastById(id) {
  const index = toasts.value.findIndex(toast => toast.id === id)
  if (index !== -1) {
    removeToast(index)
  }
}

function alertKey(alert) {
  return alert?.key || (alert?.id != null ? `id:${alert.id}` : null)
}

watch(() => criticalAlerts.value.length, (count) => {
  if (count > 0 && !showCriticalAlert.value) {
    showNextCriticalAlert()
  }
})

watch(() => storeNonCriticalAlerts.value.length, () => {
  storeNonCriticalAlerts.value.forEach(alert => {
    const key = alertKey(alert)
    if (!key || alert.acknowledged || toastedAlertKeys.has(key)) return

    toastedAlertKeys.add(key)
    const toastMsg = alert.note ? `${alert.message} • ${alert.note}` : alert.message
    addToast(toastMsg, 'warning')
  })
})

defineExpose({
  addToast
})

onMounted(async () => {
  await alertStore.fetchAlerts()
  if (criticalAlerts.value.length > 0) {
    showNextCriticalAlert()
  }
})

onUnmounted(() => {
  clearTimeout(criticalAlertTimerId)
  criticalAlertTimerId = null
  toasts.value.forEach(toast => {
    if (toast.timerId) {
      clearTimeout(toast.timerId)
      toast.timerId = null
    }
  })
})
</script>
