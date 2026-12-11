<template>
  <svg
    xmlns="http://www.w3.org/2000/svg"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="1.5"
    stroke-linecap="round"
    stroke-linejoin="round"
    class="inline-block shrink-0 align-middle"
    :style="{ width: px, height: px }"
    aria-hidden="true"
  >
    <title>{{ props.type }}</title>

    <!-- Router: body + broadcast/routing signal arcs -->
    <template v-if="props.type === 'Router'">
      <rect x="3" y="13" width="18" height="8" rx="1.5" />
      <path d="M7 13v-2M12 13v-2M17 13v-2" />
      <path d="M9 8a3 3 0 016 0" />
      <path d="M7 5.5a5.5 5.5 0 0110 0" />
    </template>

    <!-- Switch: flat wide body + port legs + traffic arrows -->
    <template v-else-if="props.type === 'Switch'">
      <rect x="2.5" y="8" width="19" height="6" rx="1.2" />
      <path d="M6 14v3M10.5 14v3M15 14v3M19 14v3" />
      <path d="M8 5l2.5 -2M8 5l2.5 2M16 5l-2.5 -2M16 5l-2.5 2" />
      <path d="M8 5h8" />
    </template>

    <!-- Firewall: brick wall -->
    <template v-else-if="props.type === 'Firewall'">
      <rect x="3" y="3.5" width="18" height="17" rx="1.5" />
      <path d="M3 9h18M3 14.5h18M3 20h18" />
      <path d="M8.5 3.5v5.5M15.5 9v5.5M8.5 14.5V20" />
    </template>

    <!-- Server: rack tower with drive-bay LEDs -->
    <template v-else-if="props.type === 'Server'">
      <rect x="6" y="2" width="12" height="20" rx="1.5" />
      <path d="M6 8.5h12M6 15h12" />
      <circle cx="9" cy="5.25" r="0.9" fill="currentColor" stroke="none" />
      <circle cx="9" cy="11.75" r="0.9" fill="currentColor" stroke="none" />
      <circle cx="9" cy="18.25" r="0.9" fill="currentColor" stroke="none" />
    </template>

    <!-- End Device: monitor on a stand -->
    <template v-else>
      <rect x="3" y="3" width="18" height="13" rx="1.5" />
      <path d="M12 16v3.5M8.5 21.5h7" />
    </template>
  </svg>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  type: { type: String, required: true }, // one of DEVICE_TYPE_OPTIONS' values
  size: { type: String, default: 'sm' }, // 'sm' = 11px, 'lg' = 16px, 'xl' = 20px, 'xxl' = 30px
  sizePx: { type: Number, default: null }, // exact pixel size; overrides `size` when set
})

const SIZE_PX = { sm: '11px', lg: '16px', xl: '20px', xxl: '30px' }
const px = computed(() => (props.sizePx != null ? `${props.sizePx}px` : (SIZE_PX[props.size] || SIZE_PX.sm)))
</script>
