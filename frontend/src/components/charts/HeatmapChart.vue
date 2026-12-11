<template>
  <div ref="chartEl" class="heatmap-chart"></div>
</template>

<script setup>
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import * as echarts from 'echarts/core'
import { HeatmapChart as EChartsHeatmap } from 'echarts/charts'
import { GridComponent, TooltipComponent, VisualMapComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'

echarts.use([EChartsHeatmap, GridComponent, TooltipComponent, VisualMapComponent, CanvasRenderer])

const props = defineProps({
  xLabels: { type: Array, required: true },
  yLabels: { type: Array, required: true },
  // cells: array of [xIndex, yIndex, value]
  cells: { type: Array, required: true },
  valueSuffix: { type: String, default: '' },
})

const chartEl = ref(null)
let chart = null
let resizeObserver = null

function render() {
  if (!chart) return
  const maxValue = props.cells.reduce((m, c) => Math.max(m, c[2]), 0)
  chart.setOption({
    grid: { left: 42, right: 8, top: 8, bottom: 28 },
    tooltip: {
      position: 'top',
      textStyle: { fontSize: 13 },
      formatter: (p) => `${props.yLabels[p.data[1]]} · ${props.xLabels[p.data[0]]}<br/>${p.data[2]}${props.valueSuffix}`,
    },
    xAxis: {
      type: 'category',
      data: props.xLabels,
      splitArea: { show: true },
      axisLabel: { color: '#cbd5e1', fontSize: 11, interval: 2 },
      axisLine: { lineStyle: { color: '#475569' } },
      axisTick: { show: false },
    },
    yAxis: {
      type: 'category',
      data: props.yLabels,
      splitArea: { show: true },
      axisLabel: { color: '#cbd5e1', fontSize: 12 },
      axisLine: { lineStyle: { color: '#475569' } },
      axisTick: { show: false },
    },
    visualMap: {
      min: 0,
      max: maxValue || 1,
      show: false,
      inRange: { color: ['#1e293b', '#facc15', '#ef4444'] },
    },
    series: [
      {
        type: 'heatmap',
        data: props.cells,
        itemStyle: { borderColor: '#0f172a', borderWidth: 1 },
      },
    ],
  })
}

onMounted(() => {
  chart = echarts.init(chartEl.value)
  render()
  resizeObserver = new ResizeObserver(() => chart && chart.resize())
  resizeObserver.observe(chartEl.value)
})

watch(() => props.cells, render)

onBeforeUnmount(() => {
  resizeObserver?.disconnect()
  chart?.dispose()
  chart = null
})
</script>

<style scoped>
.heatmap-chart {
  width: 100%;
  height: 260px;
}
</style>
