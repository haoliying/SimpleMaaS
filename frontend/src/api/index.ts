import request from '@/utils/request'

// ============================================================================
// 认证相关
// ============================================================================

export interface LoginRequest {
  username: string
  password: string
}

export interface LoginResponse {
  token: string
  user_id: number
  username: string
  role: string
}

export const authApi = {
  login: (data: LoginRequest) => request.post('/admin/api/auth/login', data),
  me: () => request.get('/admin/api/auth/me'),
  changePassword: (data: { old_password: string; new_password: string }) =>
    request.post('/admin/api/auth/password', data),
}

// ============================================================================
// 渠道管理
// ============================================================================

export interface Channel {
  id: number
  name: string
  type: string
  api_key: string
  base_url: string
  status: number // 1启用 0禁用 2自动
  weight: number
  group: string
  test_model: string
  remark: string
}

export interface ChannelModel {
  id?: number
  channel_id: number
  model_name: string
  model_type?: string
  input_price: number
  output_price: number
  enabled?: boolean
}

export const channelApi = {
  list: () => request.get('/admin/api/channels'),
  get: (id: number) => request.get(`/admin/api/channels/${id}`),
  create: (data: Partial<Channel>) => request.post('/admin/api/channels', data),
  update: (id: number, data: Partial<Channel>) => request.put(`/admin/api/channels/${id}`, data),
  delete: (id: number) => request.delete(`/admin/api/channels/${id}`),
  test: (id: number) => request.post(`/admin/api/channels/${id}/test`),

  listModels: (channelId: number) => request.get(`/admin/api/channels/${channelId}/models`),
  addModel: (channelId: number, data: ChannelModel) =>
    request.post(`/admin/api/channels/${channelId}/models`, data),
  updateModel: (modelId: number, data: ChannelModel) =>
    request.put(`/admin/api/channels/models/${modelId}`, data),
  deleteModel: (modelId: number) => request.delete(`/admin/api/channels/models/${modelId}`),
}

// ============================================================================
// API Key 管理
// ============================================================================

export interface ApiKey {
  id: number
  name: string
  user_id: number
  key_prefix: string
  status: number
  total_quota: number
  used_quota: number
  daily_limit: number
  daily_used: number
  models_filter: string
  ip_whitelist: string
  expired_at: string
  created_at: string
}

export const apiKeyApi = {
  list: (params?: { page?: number; page_size?: number }) =>
    request.get('/admin/api/keys', { params }),
  create: (data: any) => request.post('/admin/api/keys', data),
  update: (id: number, data: any) => request.put(`/admin/api/keys/${id}`, data),
  delete: (id: number) => request.delete(`/admin/api/keys/${id}`),
  reset: (id: number) => request.post(`/admin/api/keys/${id}/reset`),
}

// ============================================================================
// 统计 & 日志
// ============================================================================

export const usageApi = {
  quickOverview: () => request.get('/admin/api/usage/overview'),
  todaySummary: () => request.get('/admin/api/usage/today'),
  dailyStats: (days: number = 7) => request.get('/admin/api/usage/daily', { params: { days } }),
  modelStats: (days: number = 7) => request.get('/admin/api/usage/models', { params: { days } }),
  channelStats: (days: number = 7) => request.get('/admin/api/usage/channels', { params: { days } }),
  logs: (params: any) => request.get('/admin/api/logs', { params }),
}

// ============================================================================
// 用户管理
// ============================================================================

export const userApi = {
  list: (params?: { page?: number; page_size?: number }) =>
    request.get('/admin/api/users', { params }),
  create: (data: any) => request.post('/admin/api/users', data),
  update: (id: number, data: any) => request.put(`/admin/api/users/${id}`, data),
  delete: (id: number) => request.delete(`/admin/api/users/${id}`),
}

// ============================================================================
// 对外 API (给前端展示用)
// ============================================================================

export const publicApi = {
  health: () => request.get('/health'),
  models: () => request.get('/v1/models'),
}
