<template>
  <div class="page-container">
    <div class="page-header">
      <h2>用户管理</h2>
      <el-button type="primary" :icon="Plus" @click="openDialog()">创建用户</el-button>
    </div>

    <div class="card-container">
      <el-table :data="users" v-loading="loading" stripe>
        <el-table-column prop="id" label="ID" width="70" />
        <el-table-column prop="username" label="用户名" min-width="150" />
        <el-table-column prop="role" label="角色" width="100">
          <template #default="{ row }">
            <el-tag :type="row.role === 'admin' ? 'danger' : 'info'">{{ row.role }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="配额" width="200">
          <template #default="{ row }">
            {{ row.used_quota?.toFixed(2) || 0 }}
            <span class="muted"> / {{ row.quota || '∞' }}</span>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag :type="row.status === 1 ? 'success' : 'danger'">{{ row.status === 1 ? '启用' : '禁用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="created_at" label="创建时间" width="170">
          <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column label="操作" width="200" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" size="small" @click="openDialog(row)">编辑</el-button>
            <el-button link type="danger" size="small" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="pagination-bar">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :total="total"
          :page-sizes="[20, 50]"
          layout="total, sizes, prev, pager, next"
          @size-change="refresh"
          @current-change="refresh"
        />
      </div>
    </div>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑用户' : '创建用户'" width="450px">
      <el-form :model="form" label-width="100px">
        <el-form-item label="用户名">
          <el-input v-model="form.username" :disabled="!!editing" />
        </el-form-item>
        <el-form-item v-if="!editing" label="密码">
          <el-input v-model="form.password" type="password" show-password />
        </el-form-item>
        <el-form-item v-if="editing" label="新密码">
          <el-input v-model="form.password" type="password" show-password placeholder="留空不修改" />
        </el-form-item>
        <el-form-item label="角色">
          <el-select v-model="form.role" style="width:100%">
            <el-option label="普通用户" value="user" />
            <el-option label="管理员" value="admin" />
          </el-select>
        </el-form-item>
        <el-form-item label="总配额(元)">
          <el-input-number v-model="form.quota" :min="0" :step="100" />
          <span class="hint">0 = 无限制</span>
        </el-form-item>
        <el-form-item v-if="editing" label="状态">
          <el-switch v-model="form.status" :active-value="1" :inactive-value="0" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted } from 'vue'
import { Plus } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import dayjs from 'dayjs'
import { userApi } from '@/api'

const loading = ref(false)
const users = ref<any[]>([])
const total = ref(0)
const page = ref(1)
const pageSize = ref(20)

const dialogVisible = ref(false)
const editing = ref<any>(null)
const saving = ref(false)
const form = reactive<any>({})

function openDialog(row?: any) {
  if (row) {
    editing.value = row
    Object.assign(form, row)
  } else {
    editing.value = null
    Object.assign(form, { username: '', password: '', role: 'user', quota: 0, status: 1 })
  }
  dialogVisible.value = true
}

async function save() {
  saving.value = true
  try {
    if (editing.value) {
      await userApi.update(editing.value.id, form)
    } else {
      await userApi.create(form)
    }
    dialogVisible.value = false
    ElMessage.success('保存成功')
    await refresh()
  } finally {
    saving.value = false
  }
}

async function refresh() {
  loading.value = true
  try {
    const data: any = await userApi.list({ page: page.value, page_size: pageSize.value })
    users.value = data.items || []
    total.value = data.total || 0
  } finally {
    loading.value = false
  }
}

async function remove(row: any) {
  await ElMessageBox.confirm(`确定删除用户 "${row.username}" ？`)
  await userApi.delete(row.id)
  ElMessage.success('删除成功')
  await refresh()
}

function formatTime(t: string) {
  return dayjs(t).format('YYYY-MM-DD HH:mm')
}

onMounted(refresh)
</script>

<style lang="scss" scoped>
.pagination-bar {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
.muted { color: #909399; }
.hint { color: #909399; font-size: 12px; margin-left: 8px; }
</style>
