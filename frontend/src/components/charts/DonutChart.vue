<template>
  <div class="donut-chart">
    <div class="donut-chart-canvas">
      <Doughnut :data="chartData" :options="chartOptions" />
      <div v-if="centerValue !== null" class="donut-chart-center">
        <span class="donut-chart-center-value">{{ centerValue }}</span>
        <span v-if="centerLabel" class="donut-chart-center-label">{{ centerLabel }}</span>
      </div>
    </div>
    <div class="donut-chart-legend">
      <span v-for="(label, i) in labels" :key="label" class="donut-chart-legend-item">
        <span class="donut-chart-legend-dot" :style="{ background: colors[i] }"></span>
        {{ label }}: {{ values[i] }}
      </span>
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { Doughnut } from 'vue-chartjs'
import { Chart as ChartJS, ArcElement, DoughnutController, Tooltip } from 'chart.js'

ChartJS.register(ArcElement, DoughnutController, Tooltip)

const props = defineProps({
  labels: { type: Array, required: true },
  values: { type: Array, required: true },
  colors: { type: Array, required: true },
  centerValue: { type: [String, Number], default: null },
  centerLabel: { type: String, default: '' },
})

const chartData = computed(() => ({
  labels: props.labels,
  datasets: [
    {
      data: props.values,
      backgroundColor: props.colors,
      borderWidth: 0,
      hoverOffset: 4,
    },
  ],
}))

const chartOptions = {
  responsive: true,
  maintainAspectRatio: false,
  cutout: '70%',
  plugins: {
    legend: { display: false },
    tooltip: { rtl: true },
  },
}
</script>

<style scoped>
.donut-chart {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 0.75rem;
}

.donut-chart-canvas {
  position: relative;
  width: 100%;
  height: 200px;
}

.donut-chart-center {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  pointer-events: none;
}

.donut-chart-center-value {
  font-size: 1.9rem;
  font-weight: 700;
  color: #e2e8f0;
  line-height: 1.2;
}

.donut-chart-center-label {
  font-size: 0.85rem;
  color: #94a3b8;
  margin-top: 0.15rem;
}

.donut-chart-legend {
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 0.5rem 0.9rem;
  font-size: 0.95rem;
  color: #cbd5e1;
}

.donut-chart-legend-item {
  display: inline-flex;
  align-items: center;
  gap: 0.35rem;
}

.donut-chart-legend-dot {
  width: 0.65rem;
  height: 0.65rem;
  border-radius: 9999px;
  flex-shrink: 0;
}
</style>
