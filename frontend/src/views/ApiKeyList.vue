<template>
  <div class="page-container">
    <div class="page-header">
      <h2>密钥管理</h2>
      <el-button type="primary" :icon="Plus" @click="openDialog()">创建 API Key</el-button>
    </div>

    <div class="card-container">
      <el-table :data="keys" v-loading="loading" stripe>
        <el-table-column prop="id" label="ID" width="70" />
        <el-table-column prop="name" label="名称" min-width="140" />
        <el-table-column prop="key_prefix" label="Key 前缀" width="180">
          <template #default="{ row }">
            <code class="key-prefix">{{ row.key_prefix }}...</code>
          </template>
        </el-table-column>
        <el-table-column prop="status" label="状态" width="80">
          <template #default="{ row }">
            <el-tag :type="row.status === 1 ? 'success' : 'info'">{{ row.status === 1 ? '启用' : '禁用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="额度(元)" width="200">
          <template #default="{ row }">
            <span :class="{ 'text-danger': row.used_quota > row.total_quota * 0.8 }">
              {{ row.used_quota.toFixed(2) }}
            </span>
            <span class="text-muted"> / {{ row.total_quota > 0 ? row.total_quota : '∞' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="日限额(元)" width="120">
          <template #default="{ row }">
            {{ row.daily_limit > 0 ? row.daily_limit : '无' }}
          </template>
        </el-table-column>
        <el-table-column prop="expired_at" label="过期时间" width="170">
          <template #default="{ row }">
            {{ row.expired_at ? formatTime(row.expired_at) : '永不过期' }}
          </template>
        </el-table-column>
        <el-table-column prop="created_at" label="创建时间" width="170">
          <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="280" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" size="small" @click="openDialog(row)">编辑</el-button>
            <el-button link type="primary" size="small" @click="resetKey(row)">重置</el-button>
            <el-button link type="primary" size="small" @click="toggleStatus(row)">
              {{ row.status === 1 ? '禁用' : '启用' }}
            </el-button>
            <el-button link type="danger" size="small" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- 创建/编辑 Key Dialog -->
    <el-dialog v-model="dialogVisible" :title="editing ? '编辑 API Key' : '创建 API Key'" width="550px">
      <el-form :model="form" label-width="120px">
        <el-form-item label="名称">
          <el-input v-model="form.name" placeholder="给 Key 起个名字" />
        </el-form-item>
        <el-form-item label="总额度(元)">
          <el-input-number v-model="form.total_quota" :min="0" :step="100" />
          <span class="hint">0 = 无限制</span>
        </el-form-item>
        <el-form-item label="日限额(元)">
          <el-input-number v-model="form.daily_limit" :min="0" :step="10" />
          <span class="hint">0 = 无限制</span>
        </el-form-item>
        <el-form-item label="QPM 限流">
          <el-input-number v-model="form.qpm" :min="0" :step="10" />
          <span class="hint">每分钟请求数，0 = 不限制</span>
        </el-form-item>
        <el-form-item label="TPM 限流">
          <el-input-number v-model="form.tpm" :min="0" :step="1000" />
          <span class="hint">每分钟 Token 数，0 = 不限制</span>
        </el-form-item>
        <el-form-item label="有效期(天)">
          <el-input-number v-model="form.expired_days" :min="0" :max="3650" />
          <span class="hint">0 = 永不过期</span>
        </el-form-item>
        <el-form-item label="IP 白名单">
          <el-input v-model="form.ip_whitelist" placeholder="多个 IP 用逗号分隔，空=全部" />
        </el-form-item>
        <el-form-item label="模型白名单">
          <el-input v-model="form.models_filter" type="textarea" :rows="2" placeholder='JSON 数组: ["gpt-4","deepseek-chat"]  空=全部' />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>

    <!-- 显示新生成的 Key -->
    <el-dialog v-model="newKeyVisible" title="新 API Key 已生成" width="500px" :close-on-click-modal="false">
      <el-alert type="warning" :closable="false" show-icon>
        请立即复制保存此 Key！关闭后将无法再次查看。
      </el-alert>
      <div class="new-key-box">
        <code>{{ newKey }}</code>
        <el-button :icon="DocumentCopy" @click="copyKey">复制</el-button>
      </div>
      <template #footer>
        <el-button type="primary" @click="newKeyVisible = false">我已保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted } from 'vue'
import { Plus, DocumentCopy } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import dayjs from 'dayjs'
import { apiKeyApi, type ApiKey } from '@/api'

const loading = ref(false)
const keys = ref<any[]>([])
const dialogVisible = ref(false)
const editing = ref<ApiKey | null>(null)
const saving = ref(false)
const form = reactive<any>({})

const newKeyVisible = ref(false)
const newKey = ref('')

function openDialog(row?: ApiKey) {
  if (row) {
    editing.value = row
    Object.assign(form, row)
  } else {
    editing.value = null
    Object.assign(form, { name: '', total_quota: 0, daily_limit: 0, qpm: 0, tpm: 0, expired_days: 0, ip_whitelist: '', models_filter: '' })
  }
  dialogVisible.value = true
}

async function save() {
  saving.value = true
  try {
    if (editing.value) {
      await apiKeyApi.update(editing.value.id, form)
      ElMessage.success('更新成功')
    } else {
      const res: any = await apiKeyApi.create(form)
      dialogVisible.value = false
      newKey.value = res.key
      newKeyVisible.value = true
      ElMessage.success('创建成功')
    }
    await refresh()
  } finally {
    saving.value = false
    if (editing.value) dialogVisible.value = false
  }
}

async function refresh() {
  loading.value = true
  try {
    const data: any = await apiKeyApi.list({ page: 1, page_size: 100 })
    keys.value = data.items || data || []
  } finally {
    loading.value = false
  }
}

async function toggleStatus(row: ApiKey) {
  const newStatus = row.status === 1 ? 0 : 1
  await apiKeyApi.update(row.id, { status: newStatus })
  ElMessage.success(newStatus === 1 ? '已启用' : '已禁用')
  await refresh()
}

async function resetKey(row: ApiKey) {
  await ElMessageBox.confirm('重置后旧 Key 将立即失效，确定继续？')
  const res: any = await apiKeyApi.reset(row.id)
  newKey.value = res.key
  newKeyVisible.value = true
  ElMessage.success('Key 已重置')
}

async function remove(row: ApiKey) {
  await ElMessageBox.confirm(`确定删除 Key "${row.name}" ？`)
  await apiKeyApi.delete(row.id)
  ElMessage.success('删除成功')
  await refresh()
}

function copyKey() {
  navigator.clipboard.writeText(newKey.value)
  ElMessage.success('已复制到剪贴板')
}

function formatTime(t: string) {
  return dayjs(t).format('YYYY-MM-DD HH:mm')
}

onMounted(refresh)
</script>

<style lang="scss" scoped>
.key-prefix {
  background: #f5f7fa;
  padding: 2px 8px;
  border-radius: 4px;
  font-family: monospace;
}

.text-danger { color: #f56c6c; font-weight: bold; }
.text-muted { color: #909399; }
.hint { color: #909399; font-size: 12px; margin-left: 8px; }

.new-key-box {
  margin-top: 16px;
  display: flex;
  gap: 8px;
  background: #f5f7fa;
  padding: 12px;
  border-radius: 4px;

  code {
    flex: 1;
    font-family: monospace;
    color: #303133;
    word-break: break-all;
  }
}
</style>
