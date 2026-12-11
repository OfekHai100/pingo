<template>
  <AppDialog
    :show="show"
    :title="title"
    @close="handleClose"
  >
    <div class="space-y-4">
      <p class="text-sm leading-6 text-dark-muted">
        האם לכבות התראות עבור
        "<span class="bidi-text text-dark-text">{{ subjectName }}</span>"?
      </p>

      <div class="notification-snooze-options">
        <button
          v-for="option in presetOptions"
          :key="option.value"
          type="button"
          class="notification-snooze-option"
          :class="{ 'notification-snooze-option-active': pickingCustomDate }"
          @click="selectPreset(option.value)"
        >
          {{ option.label }}
        </button>

        <button
          type="button"
          class="notification-snooze-option"
          :class="{ 'notification-snooze-option-active': pickingCustomDate }"
          @click="pickingCustomDate = true"
        >
          עד תאריך מותאם אישית...
        </button>
      </div>

      <div v-if="pickingCustomDate" class="space-y-2">
        <label class="block text-sm font-medium text-dark-muted">כבוי עד:</label>
        <input
          v-model="customDateValue"
          type="datetime-local"
          class="form-input text-right"
          :min="minDateTime"
          dir="ltr"
        />
        <p v-if="customDateError" class="text-xs text-red-400">{{ customDateError }}</p>
      </div>
    </div>

    <template #actions>
      <button class="btn-secondary" @click="handleClose">{{ cancelLabel }}</button>
      <button
        v-if="pickingCustomDate"
        class="btn-primary"
        :disabled="!customDateValue"
        @click="confirmCustomDate"
      >
        אשר
      </button>
    </template>
  </AppDialog>
</template>

<script setup>
import { ref, computed, watch } from 'vue'
import AppDialog from './AppDialog.vue'

const props = defineProps({
  show: {
    type: Boolean,
    required: true,
  },
  title: {
    type: String,
    default: 'כיבוי התראות',
  },
  subjectName: {
    type: String,
    default: '',
  },
  cancelLabel: {
    type: String,
    default: 'ביטול',
  },
})

const emit = defineEmits(['close', 'select'])

const pickingCustomDate = ref(false)
const customDateValue = ref('')
const customDateError = ref('')

const presetOptions = [
  { value: '24h', label: '24 שעות' },
  { value: '7d', label: '7 ימים' },
  { value: '30d', label: '30 ימים' },
  { value: 'always', label: 'תמיד' },
]

const minDateTime = computed(() => {
  const now = new Date(Date.now() + 60_000) // at least 1 minute ahead
  return now.toISOString().slice(0, 16)
})

watch(() => props.show, (visible) => {
  if (!visible) reset()
})

function reset() {
  pickingCustomDate.value = false
  customDateValue.value = ''
  customDateError.value = ''
}

function handleClose() {
  emit('close')
}

function selectPreset(value) {
  pickingCustomDate.value = false
  emit('select', value)
}

function confirmCustomDate() {
  customDateError.value = ''
  if (!customDateValue.value) return

  const until = new Date(customDateValue.value)
  if (!Number.isFinite(until.getTime()) || until <= new Date()) {
    customDateError.value = 'יש לבחור תאריך עתידי'
    return
  }

  emit('select', `custom:${until.toISOString()}`)
}
</script>

<style scoped>
.notification-snooze-options {
  display: grid;
  gap: 0.75rem;
}

.notification-snooze-option {
  width: 100%;
  padding: 0.8rem 1rem;
  border-radius: 1.14rem;
  border: 1px solid rgba(96, 165, 250, 0.2);
  background: rgba(30, 41, 59, 0.92);
  color: #f8fafc;
  font-size: 0.95rem;
  font-weight: 700;
  text-align: right;
  transition: background-color 0.15s ease, border-color 0.15s ease, transform 0.15s ease;
}

.notification-snooze-option:hover {
  background: rgba(37, 99, 235, 0.18);
  border-color: rgba(96, 165, 250, 0.45);
  transform: translateY(-1px);
}

.notification-snooze-option-active {
  opacity: 0.5;
}
</style>
