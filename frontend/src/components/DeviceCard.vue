<template>
  <div
    :class="['device-card', statusClass]"
    @click="$emit('click', device.id)"
    @mouseenter="showNote = true"
    @mouseleave="showNote = false"
  >
    <!-- Device Name -->
    <h3 class="bidi-text text-lg font-bold mb-1 text-dark-text">{{ device.name }}</h3>

    <!-- Device Info -->
    <div class="flex justify-between text-sm text-dark-muted">
      <span>{{ device.ip }}</span>
      <span>{{ $t(`device.types.${device.type.toLowerCase()}`) }}</span>
    </div>

    <!-- Expandable Note (on hover) -->
    <div
      v-if="showNote && note"
      class="mt-2 p-2 bg-dark-surface rounded text-sm text-dark-text animate-fade-in"
    >
      {{ note }}
    </div>

    <!-- Add Note Input (on hover) -->
    <div v-if="showNote && !note" class="mt-2">
      <input
        type="text"
        v-model="noteInput"
        class="form-input w-full text-sm p-1"
        :placeholder="$t('panel.addNote')"
        @click.stop
        @keyup.enter="saveNote"
      />
    </div>
  </div>
</template>

<script setup>
import { ref, computed } from 'vue'

const props = defineProps({
  device: {
    type: Object,
    required: true
  }
})

const emit = defineEmits(['click'])

// Local state
const showNote = ref(false)
const note = ref('')
const noteInput = ref('')

// Computed status class based on device status
const statusClass = computed(() => {
  switch (props.device.status) {
    case 'UP':
      return 'device-card-up'
    case 'DOWN':
      return 'device-card-down'
    case 'FLICKERING':
      return 'device-card-flickering'
    default:
      return 'device-card-unknown'
  }
})

// Save note (not persisted as per requirements)
function saveNote() {
  note.value = noteInput.value
  noteInput.value = ''
}
</script>

<style scoped>
.animate-fade-in {
  animation: fadeIn 0.2s ease-in-out;
}

@keyframes fadeIn {
  from { opacity: 0; }
  to { opacity: 1; }
}
</style>
