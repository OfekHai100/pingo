<template>
  <svg
    xmlns="http://www.w3.org/2000/svg"
    viewBox="0 0 16 16"
    fill="none"
    stroke="currentColor"
    stroke-width="2"
    stroke-linecap="round"
    stroke-linejoin="round"
    class="inline-block shrink-0 align-middle opacity-60"
    :style="{ width: px, height: px }"
    aria-label="מושתק"
  >
    <title>{{ props.title }}</title>
    <path d="M3 6.5A5 5 0 0113 6.5V9l1 2H2l1-2V6.5z" />
    <path d="M6.5 13a1.5 1.5 0 003 0" />
    <line x1="2" y1="2" x2="14" y2="14" />
  </svg>
</template>

<script setup>
import { computed } from 'vue'

const props = defineProps({
  size: { type: String, default: 'sm' }, // 'sm' = 11px (device rows), 'lg' = 16px (titles)
  title: { type: String, default: 'התראות מושתקות' },
})

const px = computed(() => props.size === 'xl' ? '20px' : props.size === 'lg' ? '16px' : '11px')
</script>
