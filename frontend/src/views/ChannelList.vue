<template>
  <div class="page-container">
    <div class="page-header">
      <h2>渠道管理</h2>
      <div>
        <el-button @click="refresh">刷新</el-button>
        <el-button type="primary" :icon="Plus" @click="openDialog()">新建渠道</el-button>
      </div>
    </div>

    <div class="card-container">
      <el-table :data="channels" v-loading="loading" stripe>
        <el-table-column prop="id" label="ID" width="70" />
        <el-table-column prop="name" label="渠道名称" min-width="150" />
        <el-table-column prop="type" label="类型" width="120">
          <template #default="{ row }">
            <el-tag>{{ row.type }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="base_url" label="Base URL" min-width="200" show-overflow-tooltip />
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-switch
              v-model="row.status"
              :active-value="1"
              :inactive-value="0"
              @change="toggleStatus(row)"
            />
          </template>
        </el-table-column>
        <el-table-column prop="weight" label="权重" width="80" />
        <el-table-column prop="group" label="分组" width="100" />
        <el-table-column label="操作" width="280" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" size="small" @click="openDialog(row)">编辑</el-button>
            <el-button link type="primary" size="small" @click="manageModels(row)">模型</el-button>
            <el-button link type="success" size="small" :loading="testingId === row.id" @click="testChannel(row)">测试</el-button>
            <el-button link type="danger" size="small" @click="remove(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <!-- 新建/编辑渠道 Dialog -->
    <el-dialog v-model="dialogVisible" :title="editing ? '编辑渠道' : '新建渠道'" width="600px">
      <el-form :model="form" label-width="100px">
        <el-form-item label="渠道名称">
          <el-input v-model="form.name" placeholder="例如: OpenAI 官方" />
        </el-form-item>
        <el-form-item label="渠道类型">
          <el-select v-model="form.type" placeholder="选择类型" style="width:100%">
            <el-option v-for="t in channelTypes" :key="t.value" :label="t.label" :value="t.value" />
          </el-select>
        </el-form-item>
        <el-form-item label="API Key">
          <el-input v-model="form.api_key" type="password" show-password placeholder="sk-...（编辑时留空/保持掩码则不修改）" />
        </el-form-item>
        <el-form-item label="Base URL">
          <el-input v-model="form.base_url" placeholder="留空使用默认值" />
        </el-form-item>
        <el-form-item label="权重">
          <el-input-number v-model="form.weight" :min="1" :max="100" />
        </el-form-item>
        <el-form-item label="分组">
          <el-input v-model="form.group" placeholder="default" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="form.remark" type="textarea" :rows="2" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>

    <!-- 模型管理 Dialog -->
    <el-dialog v-model="modelDialogVisible" :title="`模型管理 - ${currentChannel?.name}`" width="700px">
      <div style="margin-bottom:16px">
        <el-button type="primary" :icon="Plus" size="small" @click="openModelDialog()">添加模型</el-button>
      </div>
      <el-table :data="models" size="small" border>
        <el-table-column prop="model_name" label="模型名称" />
        <el-table-column prop="model_type" label="类型" width="100" />
        <el-table-column label="输入价/千tokens" width="140">
          <template #default="{ row }">¥ {{ row.input_price }}</template>
        </el-table-column>
        <el-table-column label="输出价/千tokens" width="140">
          <template #default="{ row }">¥ {{ row.output_price }}</template>
        </el-table-column>
        <el-table-column label="操作" width="120">
          <template #default="{ row }">
            <el-button link size="small" @click="openModelDialog(row)">编辑</el-button>
            <el-button link type="danger" size="small" @click="removeModel(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-dialog>

    <el-dialog v-model="modelFormVisible" :title="modelEditing ? '编辑模型' : '添加模型'" width="450px">
      <el-form :model="modelForm" label-width="100px">
        <el-form-item label="模型名称">
          <el-input v-model="modelForm.model_name" />
        </el-form-item>
        <el-form-item label="类型">
          <el-select v-model="modelForm.model_type" style="width:100%">
            <el-option label="chat" value="chat" />
            <el-option label="embedding" value="embedding" />
            <el-option label="image" value="image" />
            <el-option label="audio" value="audio" />
          </el-select>
        </el-form-item>
        <el-form-item label="输入价(元)">
          <el-input-number v-model="modelForm.input_price" :min="0" :precision="4" :step="0.001" />
        </el-form-item>
        <el-form-item label="输出价(元)">
          <el-input-number v-model="modelForm.output_price" :min="0" :precision="4" :step="0.001" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="modelFormVisible = false">取消</el-button>
        <el-button type="primary" :loading="modelSaving" @click="saveModel">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted } from 'vue'
import { Plus } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { channelApi, type Channel, type ChannelModel } from '@/api'

const loading = ref(false)
const channels = ref<Channel[]>([])
const testingId = ref<number | null>(null)

const channelTypes = [
  { value: 'openai', label: 'OpenAI 官方' },
  { value: 'azure', label: 'Azure OpenAI' },
  { value: 'claude', label: 'Anthropic Claude' },
  { value: 'gemini', label: 'Google Gemini' },
  { value: 'bedrock', label: 'AWS Bedrock' },
  { value: 'qwen', label: '阿里通义' },
  { value: 'deepseek', label: 'DeepSeek' },
  { value: 'kimi', label: 'Moonshot Kimi' },
  { value: 'doubao', label: '豆包' },
  { value: 'ernie', label: '文心一言' },
  { value: 'glm', label: '智谱 GLM' },
  { value: 'groq', label: 'Groq' },
  { value: 'mistral', label: 'Mistral' },
  { value: 'custom', label: '自定义 (OpenAI 兼容)' },
]

// 渠道 Dialog
const dialogVisible = ref(false)
const editing = ref<Channel | null>(null)
const saving = ref(false)
const form = reactive<Partial<Channel>>({})

function openDialog(row?: Channel) {
  if (row) {
    editing.value = row
    Object.assign(form, row)
  } else {
    editing.value = null
    Object.assign(form, { name: '', type: 'openai', api_key: '', base_url: '', weight: 1, group: 'default', remark: '' })
  }
  dialogVisible.value = true
}

async function save() {
  saving.value = true
  try {
    if (editing.value) {
      await channelApi.update(editing.value.id, form)
      ElMessage.success('更新成功')
    } else {
      await channelApi.create(form)
      ElMessage.success('创建成功')
    }
    dialogVisible.value = false
    await refresh()
  } finally {
    saving.value = false
  }
}

async function refresh() {
  loading.value = true
  try {
    channels.value = (await channelApi.list()) as Channel[]
  } finally {
    loading.value = false
  }
}

async function toggleStatus(row: Channel) {
  try {
    await channelApi.update(row.id, { status: row.status })
  } catch {
    row.status = row.status === 1 ? 0 : 1 // revert
  }
}

async function testChannel(row: Channel) {
  testingId.value = row.id
  try {
    await channelApi.test(row.id)
    ElMessage.success('渠道连接成功')
  } catch {
    // error 已在拦截器处理
  } finally {
    testingId.value = null
  }
}

async function remove(row: Channel) {
  await ElMessageBox.confirm(`确定删除渠道 "${row.name}" ？`)
  await channelApi.delete(row.id)
  ElMessage.success('删除成功')
  await refresh()
}

// 模型管理
const modelDialogVisible = ref(false)
const modelFormVisible = ref(false)
const modelSaving = ref(false)
const modelEditing = ref<ChannelModel | null>(null)
const currentChannel = ref<Channel | null>(null)
const models = ref<ChannelModel[]>([])
const modelForm = reactive<Partial<ChannelModel>>({})

async function manageModels(row: Channel) {
  currentChannel.value = row
  modelDialogVisible.value = true
  models.value = (await channelApi.listModels(row.id)) as ChannelModel[]
}

function openModelDialog(row?: ChannelModel) {
  if (row) {
    modelEditing.value = row
    Object.assign(modelForm, row)
  } else {
    modelEditing.value = null
    Object.assign(modelForm, { model_name: '', model_type: 'chat', input_price: 0, output_price: 0, enabled: true })
  }
  modelFormVisible.value = true
}

async function saveModel() {
  if (!currentChannel.value) return
  modelSaving.value = true
  try {
    if (modelEditing.value) {
      await channelApi.updateModel(modelEditing.value.id!, modelForm as any)
    } else {
      await channelApi.addModel(currentChannel.value.id, modelForm as any)
    }
    modelFormVisible.value = false
    models.value = (await channelApi.listModels(currentChannel.value.id)) as ChannelModel[]
    ElMessage.success('保存成功')
  } finally {
    modelSaving.value = false
  }
}

async function removeModel(row: ChannelModel) {
  await ElMessageBox.confirm(`确定删除模型 "${row.model_name}" ？`)
  await channelApi.deleteModel(row.id!)
  ElMessage.success('删除成功')
  if (currentChannel.value) {
    models.value = (await channelApi.listModels(currentChannel.value.id)) as ChannelModel[]
  }
}

onMounted(refresh)
</script>
