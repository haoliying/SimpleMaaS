import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { authApi, LoginResponse } from '@/api'

export interface UserInfo {
  id: number
  username: string
  role: string
}

export const useUserStore = defineStore('user', () => {
  const token = ref<string>('')
  const userInfo = ref<UserInfo | null>(null)

  const isLoggedIn = computed(() => !!token.value)
  const isAdmin = computed(() => userInfo.value?.role === 'admin')

  async function login(username: string, password: string) {
    const data = (await authApi.login({ username, password })) as LoginResponse
    token.value = data.token
    userInfo.value = { id: data.user_id, username: data.username, role: data.role }
    return data
  }

  async function fetchMe() {
    try {
      const data = await authApi.me()
      userInfo.value = data as UserInfo
    } catch {
      logout()
    }
  }

  function logout() {
    token.value = ''
    userInfo.value = null
  }

  return { token, userInfo, isLoggedIn, isAdmin, login, fetchMe, logout }
}, {
  persist: {
    paths: ['token', 'userInfo'],
  },
})
