<template>
  <div class="correlated-outage-item rounded-lg border border-orange-500/40 bg-dark-card/95 p-3 shadow-lg">
    <div class="flex items-start justify-between gap-3">
      <div class="min-w-0">
        <div class="flex items-center gap-1.5">
          <span class="correlated-badge">תקלה משותפת</span>
          <span class="bidi-text text-sm font-semibold text-dark-text">{{ targets.length }} יעדים מושפעים</span>
        </div>
        <div class="mt-1 flex flex-wrap items-baseline gap-x-1 text-xs text-dark-muted">
          <span>ייתכן שהכשל משותף בקפיצת ניתוב</span>
          <span class="font-mono text-dark-text" dir="ltr">{{ hop }}</span>
          <span v-if="hopDevices && hopDevices.length" class="bidi-text inline-flex flex-wrap items-baseline gap-x-1">
            <span>(</span>
            <template v-for="(dev, idx) in hopDevices" :key="dev.device_id">
              <button
                type="button"
                class="text-dark-text hover:text-blue-400 transition-colors cursor-pointer"
                @click="$emit('go-to-device', dev.device_id)"
              >{{ dev.device_name }}</button><span v-if="idx < hopDevices.length - 1">,&nbsp;</span>
            </template>
            <span>)</span>
          </span>
        </div>
      </div>
      <div class="flex items-center gap-1 shrink-0">
        <button
          type="button"
          class="topology-link-btn"
          :disabled="creatingTopology"
          :title="'הצג את הטופולוגיה של האירוע'"
          @click="openTopology"
        >{{ creatingTopology ? 'יוצר…' : 'טופולוגיה' }}</button>
        <button
          v-if="dismissible"
          class="rounded p-1 text-dark-muted hover:text-dark-text hover:bg-dark-surface transition-colors"
          type="button"
          :aria-label="$t('common.close')"
          @click="$emit('dismiss')"
        >
          ×
        </button>
      </div>
    </div>

    <div class="mt-2 space-y-1.5 max-h-40 overflow-y-auto pr-1">
      <div
        v-for="target in targets"
        :key="target.ip"
        class="rounded px-1.5 py-1 text-xs"
      >
        <div class="flex items-center justify-between gap-2">
          <span class="font-mono text-dark-text" dir="ltr">{{ target.ip }}</span>
          <span :class="['rounded-full px-2 py-0.5 font-semibold shrink-0', statusClass(target.new_status)]">
            {{ statusLabel(target.new_status) }}
          </span>
        </div>
        <div class="bidi-text mt-0.5 flex flex-wrap items-baseline gap-x-1 text-dark-muted" dir="rtl">
          <span>(</span>
          <template v-for="(dev, idx) in target.devices" :key="dev.device_id">
            <button
              type="button"
              class="text-dark-text hover:text-blue-400 transition-colors cursor-pointer"
              @click="$emit('go-to-device', dev.device_id)"
            >{{ dev.device_name }}</button><span v-if="idx < target.devices.length - 1">,&nbsp;</span>
          </template>
          <span>)</span>
        </div>
      </div>
    </div>

    <div class="mt-2 text-xs text-dark-muted">
      {{ formatTimestamp(timestamp) }}
    </div>
    <div v-if="topologyError" class="mt-1 text-xs text-red-400">{{ topologyError }}</div>
  </div>
</template>

<script setup>
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { formatDateTime24 } from '../utils/dateTime'
import apiService from '../services/api'
import { translateApiError } from '../utils/apiErrors'

const { t } = useI18n()
const router = useRouter()

const props = defineProps({
  hop: { type: String, required: true },
  hopDevices: { type: Array, default: () => [] },
  targets: { type: Array, required: true },
  timestamp: { type: [String, Date], required: true },
  // Shows the dismiss (X) button and emits 'dismiss' on click — used by the
  // live notification stack, not by the historical events list.
  dismissible: { type: Boolean, default: false }
})
defineEmits(['dismiss', 'go-to-device'])

const creatingTopology = ref(false)
const topologyError = ref(null)

// Auto-generates (or reuses, on a repeat click) a topology graph for this
// specific event - the shared hop plus every device it took down - then
// opens it in the standard topology editor.
async function openTopology() {
  if (creatingTopology.value) return
  creatingTopology.value = true
  topologyError.value = null
  try {
    const timestamp = props.timestamp instanceof Date ? props.timestamp.toISOString() : String(props.timestamp)
    const response = await apiService.createOutageTopology({
      hop: props.hop,
      hop_devices: props.hopDevices,
      targets: props.targets,
      timestamp
    })
    router.push(`/topologies/${response.data.id}`)
  } catch (err) {
    topologyError.value = translateApiError(err, 'שגיאה ביצירת הטופולוגיה')
  } finally {
    creatingTopology.value = false
  }
}

function statusClass(status) {
  const normalized = String(status || '').toUpperCase()
  switch (normalized) {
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
  if (normalized === 'down' || normalized === 'flickering') {
    return t(`common.status.${normalized}`)
  }
  return t('common.status.unknown')
}

function formatTimestamp(value) {
  return formatDateTime24(value)
}
</script>

<style scoped>
.correlated-outage-item {
  min-height: 84px;
}

.correlated-badge {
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

.topology-link-btn {
  flex-shrink: 0;
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: 9999px;
  background: rgba(96, 165, 250, 0.12);
  color: #60a5fa;
  border: 1px solid rgba(96, 165, 250, 0.35);
  white-space: nowrap;
  transition: background-color 0.15s, color 0.15s;
}
.topology-link-btn:hover:not(:disabled) {
  background: rgba(96, 165, 250, 0.22);
  color: #93c5fd;
}
.topology-link-btn:disabled {
  opacity: 0.6;
  cursor: default;
}
</style>
