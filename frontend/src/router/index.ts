import { createRouter, createWebHistory } from 'vue-router'
import { useUserStore } from '@/stores/user'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    {
      path: '/login',
      name: 'Login',
      component: () => import('@/views/Login.vue'),
      meta: { title: '登录', public: true },
    },
    {
      path: '/',
      component: () => import('@/layouts/AdminLayout.vue'),
      redirect: '/dashboard',
      children: [
        {
          path: 'dashboard',
          name: 'Dashboard',
          component: () => import('@/views/Dashboard.vue'),
          meta: { title: '数据看板', icon: 'DataAnalysis' },
        },
        {
          path: 'channels',
          name: 'Channels',
          component: () => import('@/views/ChannelList.vue'),
          meta: { title: '渠道管理', icon: 'Connection' },
        },
        {
          path: 'keys',
          name: 'Keys',
          component: () => import('@/views/ApiKeyList.vue'),
          meta: { title: '密钥管理', icon: 'Key' },
        },
        {
          path: 'logs',
          name: 'Logs',
          component: () => import('@/views/LogList.vue'),
          meta: { title: '调用日志', icon: 'Document' },
        },
        {
          path: 'users',
          name: 'Users',
          component: () => import('@/views/UserList.vue'),
          meta: { title: '用户管理', icon: 'User', adminOnly: true },
        },
        {
          path: 'settings',
          name: 'Settings',
          component: () => import('@/views/Settings.vue'),
          meta: { title: '系统设置', icon: 'Setting', adminOnly: true },
        },
      ],
    },
    {
      path: '/:pathMatch(.*)*',
      name: 'NotFound',
      component: () => import('@/views/NotFound.vue'),
      meta: { title: '404', public: true },
    },
  ],
})

// 全局路由守卫
router.beforeEach(async (to, _from, next) => {
  const userStore = useUserStore()

  if (to.meta.public) {
    next()
    return
  }

  if (!userStore.isLoggedIn) {
    next({ name: 'Login', query: { redirect: to.fullPath } })
    return
  }

  // 刷新用户信息（如果还没有）
  if (!userStore.userInfo) {
    await userStore.fetchMe()
  }

  // 权限检查
  if (to.meta.adminOnly && !userStore.isAdmin) {
    next({ name: 'Dashboard' })
    return
  }

  next()
})

export default router
