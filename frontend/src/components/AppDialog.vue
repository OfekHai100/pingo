<template>
  <Teleport to="body">
    <div
      v-if="show"
      class="app-dialog-overlay"
      @click.self="emit('close')"
    >
      <div
        class="app-dialog"
        :dir="dir"
        :style="{ width }"
        role="dialog"
        aria-modal="true"
        :aria-labelledby="titleId"
      >
        <div class="app-dialog-header">
          <div>
            <h2 :id="titleId" class="app-dialog-title">{{ title }}</h2>
            <p v-if="description" class="app-dialog-description">{{ description }}</p>
          </div>
          <button
            type="button"
            class="app-dialog-close"
            @click="emit('close')"
          >
            ×
          </button>
        </div>

        <div class="app-dialog-body">
          <slot />
        </div>

        <div v-if="$slots.actions" class="app-dialog-actions">
          <slot name="actions" />
        </div>
      </div>
    </div>
  </Teleport>
</template>

<script setup>
import { computed, onUnmounted, watch } from 'vue'

const props = defineProps({
  show: {
    type: Boolean,
    required: true,
  },
  title: {
    type: String,
    required: true,
  },
  description: {
    type: String,
    default: '',
  },
  dir: {
    type: String,
    default: 'rtl',
  },
  width: {
    type: String,
    default: 'min(460px, calc(100vw - 2rem))',
  },
})

const emit = defineEmits(['close'])

const titleId = computed(() => `app-dialog-title-${props.title.replace(/\s+/g, '-').toLowerCase()}`)

function handleKeydown(event) {
  if (event.key === 'Escape' && props.show) {
    emit('close')
  }
}

watch(
  () => props.show,
  show => {
    if (typeof window === 'undefined') return
    if (show) {
      window.addEventListener('keydown', handleKeydown)
      return
    }
    window.removeEventListener('keydown', handleKeydown)
  },
  { immediate: true }
)

onUnmounted(() => {
  if (typeof window === 'undefined') return
  window.removeEventListener('keydown', handleKeydown)
})
</script>

<style scoped>
.app-dialog-overlay {
  position: fixed;
  inset: 0;
  z-index: 90;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 1rem;
  background: rgba(15, 23, 42, 0.76);
}

.app-dialog {
  max-height: calc(100vh - 2rem);
  overflow: auto;
  background: #16213e;
  border: 1px solid #334155;
  border-radius: 1.25rem;
  box-shadow: 0 24px 56px rgba(0, 0, 0, 0.32);
}

.app-dialog-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 0.75rem;
  padding: 1rem 1rem 0.75rem;
}

.app-dialog-title {
  margin: 0;
  font-size: 1.05rem;
  font-weight: 800;
  color: #f8fafc;
}

.app-dialog-description {
  margin-top: 0.35rem;
  font-size: 0.92rem;
  line-height: 1.5;
  color: #cbd5e1;
}

.app-dialog-close {
  flex-shrink: 0;
  width: 2rem;
  height: 2rem;
  border-radius: 9999px;
  border: 1px solid rgba(148, 163, 184, 0.2);
  background: rgba(15, 23, 42, 0.4);
  color: #cbd5e1;
  font-size: 1.2rem;
  line-height: 1;
}

.app-dialog-close:hover {
  background: rgba(51, 65, 85, 0.85);
}

.app-dialog-body {
  padding: 0 1rem 1rem;
}

.app-dialog-actions {
  display: flex;
  justify-content: flex-start;
  gap: 0.65rem;
  padding: 0 1rem 1rem;
}
</style>
