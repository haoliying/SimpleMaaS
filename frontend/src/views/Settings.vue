<template>
  <div class="page-container">
    <div class="page-header">
      <h2>系统设置</h2>
    </div>

    <div class="card-container">
      <h3>修改密码</h3>
      <el-form :model="passwordForm" label-width="120px" style="max-width:400px;margin-top:20px">
        <el-form-item label="原密码">
          <el-input v-model="passwordForm.old_password" type="password" show-password />
        </el-form-item>
        <el-form-item label="新密码">
          <el-input v-model="passwordForm.new_password" type="password" show-password />
        </el-form-item>
        <el-form-item>
          <el-button type="primary" @click="changePassword">确认修改</el-button>
        </el-form-item>
      </el-form>
    </div>

    <div class="card-container">
      <h3>系统信息</h3>
      <el-descriptions :column="2" border style="margin-top:20px">
        <el-descriptions-item label="版本">v1.0.0</el-descriptions-item>
        <el-descriptions-item label="技术栈">Go + Gin + PostgreSQL + Redis</el-descriptions-item>
        <el-descriptions-item label="前端">Vue 3 + Element Plus + ECharts</el-descriptions-item>
        <el-descriptions-item label="部署方式">Docker Compose</el-descriptions-item>
      </el-descriptions>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive } from 'vue'
import { ElMessage } from 'element-plus'
import { authApi } from '@/api'

const passwordForm = reactive({
  old_password: '',
  new_password: '',
})

async function changePassword() {
  if (!passwordForm.old_password || !passwordForm.new_password) {
    ElMessage.warning('请填写完整')
    return
  }
  await authApi.changePassword(passwordForm)
  ElMessage.success('密码修改成功')
  passwordForm.old_password = ''
  passwordForm.new_password = ''
}
</script>
