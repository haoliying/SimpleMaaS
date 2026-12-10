<template>
  <div class="page-container">
    <div class="page-header">
      <h2>数据看板</h2>
      <el-button :icon="Refresh" @click="loadData" :loading="loading">刷新</el-button>
    </div>

    <!-- 今日汇总卡片 -->
    <el-row :gutter="16" class="stats-row">
      <el-col :span="6">
        <div class="stat-card success">
          <div class="stat-label">今日请求数</div>
          <div class="stat-value">{{ overview.today?.request_count || 0 }}</div>
        </div>
      </el-col>
      <el-col :span="6">
        <div class="stat-card info">
          <div class="stat-label">成功率</div>
          <div class="stat-value">
            {{ calcSuccessRate(overview.today) }}%
          </div>
        </div>
      </el-col>
      <el-col :span="6">
        <div class="stat-card warning">
          <div class="stat-label">今日 Token 总量</div>
          <div class="stat-value">{{ formatNumber(overview.today?.total_tokens) }}</div>
        </div>
      </el-col>
      <el-col :span="6">
        <div class="stat-card danger">
          <div class="stat-label">今日费用 (元)</div>
          <div class="stat-value">{{ formatCost(overview.today?.cost) }}</div>
        </div>
      </el-col>
    </el-row>

    <!-- 图表区域 -->
    <el-row :gutter="16">
      <el-col :span="16">
        <div class="card-container">
          <div class="card-title">近 7 天用量趋势</div>
          <div ref="dailyChartRef" class="chart-container"></div>
        </div>
      </el-col>
      <el-col :span="8">
        <div class="card-container">
          <div class="card-title">模型调用占比</div>
          <div ref="modelChartRef" class="chart-container"></div>
        </div>
      </el-col>
    </el-row>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted, onUnmounted, nextTick } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import * as echarts from 'echarts'
import { usageApi } from '@/api'

const loading = ref(false)
const overview = ref<any>({})

const dailyChartRef = ref<HTMLElement>()
const modelChartRef = ref<HTMLElement>()
let dailyChart: echarts.ECharts | null = null
let modelChart: echarts.ECharts | null = null

async function loadData() {
  loading.value = true
  try {
    const data = await usageApi.quickOverview() as any
    overview.value = data
    await nextTick()
    renderDailyChart(data.last_7_days || [])
    renderModelChart(data.models || [])
  } catch (e) {
    console.error(e)
  } finally {
    loading.value = false
  }
}

function renderDailyChart(stats: any[]) {
  if (!dailyChartRef.value) return
  if (!dailyChart) dailyChart = echarts.init(dailyChartRef.value)

  const dates = stats.map((s: any) => s.date?.slice(5))
  const tokens = stats.map((s: any) => s.total_tokens || 0)
  const costs = stats.map((s: any) => parseFloat(s.cost || 0).toFixed(2))

  dailyChart.setOption({
    tooltip: { trigger: 'axis' },
    legend: { data: ['Token 用量', '费用 (元)'] },
    grid: { left: '3%', right: '4%', bottom: '3%', containLabel: true },
    xAxis: { type: 'category', data: dates, boundaryGap: false },
    yAxis: [
      { type: 'value', name: 'Tokens' },
      { type: 'value', name: '费用 (元)' },
    ],
    series: [
      {
        name: 'Token 用量',
        type: 'line',
        smooth: true,
        areaStyle: { opacity: 0.15 },
        data: tokens,
        itemStyle: { color: '#409eff' },
      },
      {
        name: '费用 (元)',
        type: 'bar',
        yAxisIndex: 1,
        data: costs,
        itemStyle: { color: '#67c23a' },
      },
    ],
  })
}

function renderModelChart(models: any[]) {
  if (!modelChartRef.value) return
  if (!modelChart) modelChart = echarts.init(modelChartRef.value)

  const data = models.slice(0, 8).map((m: any) => ({
    name: m.model_name,
    value: m.request_count,
  }))

  modelChart.setOption({
    tooltip: { trigger: 'item', formatter: '{b}: {c} ({d}%)' },
    legend: { orient: 'vertical', right: '5%', top: 'center', type: 'scroll' },
    series: [
      {
        type: 'pie',
        radius: ['40%', '70%'],
        center: ['35%', '50%'],
        avoidLabelOverlap: false,
        itemStyle: { borderRadius: 4, borderColor: '#fff', borderWidth: 2 },
        label: { show: false },
        data,
      },
    ],
  })
}

function calcSuccessRate(today: any) {
  if (!today?.request_count) return 0
  return ((today.success_count / today.request_count) * 100).toFixed(1)
}

function formatNumber(n: any) {
  const num = Number(n || 0)
  if (num >= 1e6) return (num / 1e6).toFixed(2) + 'M'
  if (num >= 1e3) return (num / 1e3).toFixed(1) + 'K'
  return num
}

function formatCost(n: any) {
  return parseFloat(n || 0).toFixed(2)
}

function handleResize() {
  dailyChart?.resize()
  modelChart?.resize()
}

onMounted(() => {
  loadData()
  window.addEventListener('resize', handleResize)
})

onUnmounted(() => {
  window.removeEventListener('resize', handleResize)
  dailyChart?.dispose()
  modelChart?.dispose()
})
</script>

<style lang="scss" scoped>
.stats-row {
  margin-bottom: 16px;
}

.card-container {
  background: #fff;
  border-radius: 8px;
  padding: 20px;
  box-shadow: 0 1px 4px rgba(0, 21, 41, 0.08);
  margin-bottom: 16px;

  .card-title {
    font-size: 16px;
    font-weight: 600;
    color: #303133;
    margin-bottom: 16px;
  }
}

.chart-container {
  height: 320px;
  width: 100%;
}
</style>
