<template>
  <div class="bar-trend-chart" :style="{ height: height + 'px' }">
    <Bar :data="chartData" :options="chartOptions" />
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { Bar } from 'vue-chartjs'
import {
  Chart as ChartJS,
  BarElement,
  BarController,
  CategoryScale,
  LinearScale,
  Tooltip,
  Legend,
} from 'chart.js'

ChartJS.register(BarElement, BarController, CategoryScale, LinearScale, Tooltip, Legend)

const props = defineProps({
  labels: { type: Array, required: true },
  values: { type: Array, default: () => [] },
  color: { type: String, default: '#60a5fa' },
  valueSuffix: { type: String, default: '' },
  horizontal: { type: Boolean, default: false },
  height: { type: Number, default: 240 },
  // Optional grouped-bar mode: array of { label, values, color }. When set,
  // `values`/`color` above are ignored and one dataset is rendered per
  // series, grouped side by side per label (chart.js's default behavior for
  // multiple datasets sharing one category axis).
  series: { type: Array, default: null },
})

const chartData = computed(() => {
  if (props.series) {
    return {
      labels: props.labels,
      datasets: props.series.map(s => ({
        label: s.label,
        data: s.values,
        backgroundColor: s.color,
        borderRadius: 4,
        maxBarThickness: 34,
      })),
    }
  }
  return {
    labels: props.labels,
    datasets: [
      {
        data: props.values,
        backgroundColor: props.color,
        borderRadius: 4,
        maxBarThickness: 34,
      },
    ],
  }
})

const chartOptions = computed(() => ({
  indexAxis: props.horizontal ? 'y' : 'x',
  responsive: true,
  maintainAspectRatio: false,
  plugins: {
    legend: props.series
      ? {
          display: true,
          rtl: true,
          labels: { color: '#cbd5e1', font: { size: 13 }, usePointStyle: true, pointStyle: 'circle' },
        }
      : { display: false },
    tooltip: {
      rtl: true,
      bodyFont: { size: 13 },
      titleFont: { size: 13 },
      callbacks: {
        label: (ctx) => {
          const prefix = props.series ? `${ctx.dataset.label}: ` : ''
          return `${prefix}${ctx.formattedValue}${props.valueSuffix}`
        },
      },
    },
  },
  scales: {
    x: {
      beginAtZero: props.horizontal,
      grid: props.horizontal ? { color: 'rgba(148, 163, 184, 0.12)' } : { display: false },
      ticks: { color: '#cbd5e1', font: { size: 12 }, maxRotation: 0, autoSkip: true },
    },
    y: {
      beginAtZero: !props.horizontal,
      grid: props.horizontal ? { display: false } : { color: 'rgba(148, 163, 184, 0.12)' },
      ticks: { color: '#cbd5e1', font: { size: 12 } },
    },
  },
}))
</script>

<style scoped>
.bar-trend-chart {
  position: relative;
  width: 100%;
}
</style>
