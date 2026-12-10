import axios from 'axios'
import { ElMessage } from 'element-plus'
import { useUserStore } from '@/stores/user'

const request = axios.create({
  baseURL: import.meta.env.VITE_API_BASE || '',
  timeout: 30000,
})

// 请求拦截器
request.interceptors.request.use(
  (config) => {
    const userStore = useUserStore()
    if (userStore.token) {
      config.headers.Authorization = `Bearer ${userStore.token}`
    }
    return config
  },
  (error) => {
    return Promise.reject(error)
  }
)

// 响应拦截器
request.interceptors.response.use(
  (response) => {
    const data = response.data

    // OpenAI 格式错误直接返回（给前端处理）
    if (data && data.error && typeof data.error === 'object' && data.error.message) {
      ElMessage.error(data.error.message)
      return Promise.reject(data.error)
    }

    // 后端统一响应格式 { code, message, data }
    if (data && typeof data.code === 'number' && typeof data.message === 'string') {
      if (data.code === 0) {
        return data.data
      }
      // 业务错误
      if (response.status === 401) {
        const userStore = useUserStore()
        userStore.logout()
        window.location.href = '/login'
      }
      ElMessage.error(data.message || '请求失败')
      return Promise.reject(data)
    }

    // 直接返回原始响应体
    return data
  },
  (error) => {
    if (error.response?.status === 401) {
      const userStore = useUserStore()
      userStore.logout()
      window.location.href = '/login'
    }
    ElMessage.error(error.response?.data?.message || error.message || '网络错误')
    return Promise.reject(error)
  }
)

export default request
