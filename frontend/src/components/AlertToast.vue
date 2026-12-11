<template>
  <div
    v-if="show"
    :class="['fixed z-50 p-4 rounded-lg shadow-lg transform transition-all duration-300 ease-in-out', positionClass, typeClass]"
    role="alert"
  >
    <div class="flex items-center">
      <!-- Icon -->
      <div class="flex-shrink-0">
        <svg v-if="type === 'success'" class="h-5 w-5 text-green-400" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
          <path fill-rule="evenodd" d="M10 18a8 8 0 100-16 8 8 0 000 16zm3.707-9.293a1 1 0 00-1.414-1.414L9 10.586 7.707 9.293a1 1 0 00-1.414 1.414l2 2a1 1 0 001.414 0l4-4z" clip-rule="evenodd" />
        </svg>
        <svg v-else-if="type === 'error'" class="h-5 w-5 text-red-400" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
          <path fill-rule="evenodd" d="M10 18a8 8 0 100-16 8 8 0 000 16zM8.707 7.293a1 1 0 00-1.414 1.414L8.586 10l-1.293 1.293a1 1 0 101.414 1.414L10 11.414l1.293 1.293a1 1 0 001.414-1.414L11.414 10l1.293-1.293a1 1 0 00-1.414-1.414L10 8.586 8.707 7.293z" clip-rule="evenodd" />
        </svg>
        <svg v-else-if="type === 'warning'" class="h-5 w-5 text-yellow-400" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
          <path fill-rule="evenodd" d="M8.257 3.099c.765-1.36 2.722-1.36 3.486 0l5.58 9.92c.75 1.334-.213 2.98-1.742 2.98H4.42c-1.53 0-2.493-1.646-1.743-2.98l5.58-9.92zM11 13a1 1 0 11-2 0 1 1 0 012 0zm-1-8a1 1 0 00-1 1v3a1 1 0 002 0V6a1 1 0 00-1-1z" clip-rule="evenodd" />
        </svg>
        <svg v-else class="h-5 w-5 text-blue-400" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
          <path fill-rule="evenodd" d="M18 10a8 8 0 11-16 0 8 8 0 0116 0zm-7-4a1 1 0 11-2 0 1 1 0 012 0zM9 9a1 1 0 000 2v3a1 1 0 001 1h1a1 1 0 100-2v-3a1 1 0 00-1-1H9z" clip-rule="evenodd" />
        </svg>
      </div>

      <!-- Content -->
      <div class="mr-3 text-sm font-medium">
        {{ message }}
      </div>

      <!-- Close Button -->
      <div class="mr-auto">
        <button
          @click="closeToast"
          type="button"
          class="inline-flex rounded-md p-1.5 text-dark-muted hover:text-dark-text focus:outline-none focus:ring-2 focus:ring-offset-2 focus:ring-blue-500 transition-colors"
        >
          <span class="sr-only">{{ $t('common.close') }}</span>
          <svg class="h-5 w-5" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true">
            <path fill-rule="evenodd" d="M4.293 4.293a1 1 0 011.414 0L10 8.586l4.293-4.293a1 1 0 111.414 1.414L11.414 10l4.293 4.293a1 1 0 01-1.414 1.414L10 11.414l-4.293 4.293a1 1 0 01-1.414-1.414L8.586 10 4.293 5.707a1 1 0 010-1.414z" clip-rule="evenodd" />
          </svg>
        </button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'

const props = defineProps({
  show: {
    type: Boolean,
    default: false
  },
  message: {
    type: String,
    required: true
  },
  type: {
    type: String,
    default: 'info',
    validator: (value) => ['info', 'success', 'warning', 'error'].includes(value)
  },
  position: {
    type: String,
    default: 'top-right',
    validator: (value) => ['top-right', 'top-left', 'bottom-right', 'bottom-left'].includes(value)
  },
  duration: {
    type: Number,
    default: 5000 // 5 seconds
  },
  autoClose: {
    type: Boolean,
    default: true
  }
})

const emit = defineEmits(['close'])

// Auto-close timer
const timer = ref(null)

// Computed properties
const positionClass = computed(() => {
  switch (props.position) {
    case 'top-right':
      return 'top-4 left-4'
    case 'top-left':
      return 'top-4 right-4'
    case 'bottom-right':
      return 'bottom-4 left-4'
    case 'bottom-left':
      return 'bottom-4 right-4'
    default:
      return 'top-4 left-4'
  }
})

const typeClass = computed(() => {
  switch (props.type) {
    case 'success':
      return 'bg-green-900/60 text-green-200 border border-green-700'
    case 'error':
      return 'bg-red-900/60 text-red-200 border border-red-700'
    case 'warning':
      return 'bg-yellow-900/60 text-yellow-200 border border-yellow-700'
    case 'info':
    default:
      return 'bg-blue-900/60 text-blue-200 border border-blue-700'
  }
})

// Methods
function closeToast() {
  clearAutoCloseTimer()
  emit('close')
}

function clearAutoCloseTimer() {
  if (timer.value) {
    clearTimeout(timer.value)
    timer.value = null
  }
}

function scheduleAutoCloseTimer() {
  clearAutoCloseTimer()
  if (props.show && props.autoClose && props.duration > 0) {
    timer.value = setTimeout(() => {
      closeToast()
    }, props.duration)
  }
}

// Lifecycle hooks
onMounted(() => {
  scheduleAutoCloseTimer()
})

watch(
  () => [props.duration, props.autoClose, props.show],
  () => {
    scheduleAutoCloseTimer()
  }
)

onUnmounted(() => {
  clearAutoCloseTimer()
})
</script>
