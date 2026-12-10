<template>
  <div class="page-container">
    <div class="page-header">
      <h2>调用日志</h2>
      <el-button :icon="Refresh" @click="loadData">刷新</el-button>
    </div>

    <!-- 筛选区域 -->
    <div class="card-container filter-bar">
      <el-form :inline="true" :model="filters">
        <el-form-item label="模型">
          <el-input v-model="filters.model_name" placeholder="模型名" clearable style="width:140px" />
        </el-form-item>
        <el-form-item label="状态">
          <el-select v-model="filters.status" placeholder="全部" clearable style="width:100px">
            <el-option label="成功 (200)" :value="200" />
            <el-option label="失败" :value="-1" />
          </el-select>
        </el-form-item>
        <el-form-item label="时间">
          <el-date-picker
            v-model="filters.time_range"
            type="datetimerange"
            range-separator="至"
            start-placeholder="开始"
            end-placeholder="结束"
            value-format="YYYY-MM-DDTHH:mm:ss"
            style="width:340px"
          />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" @click="loadData">查询</el-button>
          <el-button @click="resetFilters">重置</el-button>
        </el-form-item>
      </el-form>
    </div>

    <div class="card-container">
      <el-table :data="logs" v-loading="loading" stripe height="calc(100vh - 280px)">
        <el-table-column prop="id" label="ID" width="70" fixed />
        <el-table-column prop="created_at" label="时间" width="170" fixed>
          <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column prop="channel_name" label="渠道" width="140" show-overflow-tooltip />
        <el-table-column prop="model_name" label="模型" width="180" show-overflow-tooltip />
        <el-table-column prop="prompt_tokens" label="Input" width="90" align="right" />
        <el-table-column prop="completion_tokens" label="Output" width="90" align="right" />
        <el-table-column prop="total_tokens" label="Total" width="90" align="right" />
        <el-table-column prop="total_time" label="耗时(ms)" width="100" align="right" />
        <el-table-column label="费用(元)" width="110" align="right">
          <template #default="{ row }">¥ {{ parseFloat(row.cost || 0).toFixed(4) }}</template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag v-if="row.status === 200" type="success" size="small">成功</el-tag>
            <el-tag v-else type="danger" size="small">{{ row.status }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="error_message" label="错误信息" min-width="200" show-overflow-tooltip />
      </el-table>

      <!-- 分页 -->
      <div class="pagination-bar">
        <el-pagination
          v-model:current-page="filters.page"
          v-model:page-size="filters.page_size"
          :total="total"
          :page-sizes="[20, 50, 100]"
          layout="total, sizes, prev, pager, next, jumper"
          @size-change="loadData"
          @current-change="loadData"
        />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import dayjs from 'dayjs'
import { usageApi } from '@/api'

const loading = ref(false)
const logs = ref<any[]>([])
const total = ref(0)

const filters = reactive<any>({
  page: 1,
  page_size: 20,
  model_name: '',
  status: null,
  time_range: null,
  start_time: '',
  end_time: '',
})

async function loadData() {
  loading.value = true
  try {
    const params: any = {
      page: filters.page,
      page_size: filters.page_size,
    }
    if (filters.model_name) params.model_name = filters.model_name
    if (filters.time_range && filters.time_range.length === 2) {
      params.start_time = filters.time_range[0]
      params.end_time = filters.time_range[1]
    }
    const data: any = await usageApi.logs(params)
    logs.value = data.items || []
    total.value = data.total || 0
  } finally {
    loading.value = false
  }
}

function resetFilters() {
  filters.model_name = ''
  filters.time_range = null
  filters.page = 1
  loadData()
}

function formatTime(t: string) {
  return dayjs(t).format('YYYY-MM-DD HH:mm:ss')
}

onMounted(loadData)
</script>

<style lang="scss" scoped>
.filter-bar {
  margin-bottom: 16px;
}

.pagination-bar {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
