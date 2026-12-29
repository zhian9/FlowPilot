import { create } from 'zustand'

import {
  authApi,
  isApiError,
  tokenStorage,
  usersApi,
  type LoginRequest,
  type RegisterRequest,
  type UpdateMeRequest,
  type User,
} from '@/api'

export type AuthStatus = 'idle' | 'loading' | 'authenticated' | 'unauthenticated'

interface AuthState {
  status: AuthStatus
  user: User | null
  /** 应用启动时恢复登录态：有 Token 则拉取 /users/me；Token 过期由 api/client 自动刷新重放。 */
  bootstrap: () => Promise<void>
  login: (input: LoginRequest) => Promise<User>
  /** 注册成功后自动登录（注册接口只返回 User，不返回 TokenPair）。 */
  register: (input: RegisterRequest) => Promise<User>
  logout: () => Promise<void>
  updateProfile: (patch: UpdateMeRequest) => Promise<User>
}

let bootstrapPromise: Promise<void> | null = null

export const useAuthStore = create<AuthState>((set, get) => ({
  status: 'idle',
  user: null,

  bootstrap: () => {
    if (bootstrapPromise) {
      return bootstrapPromise
    }
    bootstrapPromise = (async () => {
      if (!tokenStorage.getAccessToken() && !tokenStorage.getRefreshToken()) {
        set({ status: 'unauthenticated', user: null })
        return
      }
      set({ status: 'loading' })
      try {
        const user = await usersApi.getMe()
        set({ status: 'authenticated', user })
      } catch {
        tokenStorage.clear()
        set({ status: 'unauthenticated', user: null })
      }
    })().finally(() => {
      bootstrapPromise = null
    })
    return bootstrapPromise
  },

  login: async (input) => {
    const pair = await authApi.login(input)
    tokenStorage.setTokens({ accessToken: pair.accessToken, refreshToken: pair.refreshToken })
    set({ status: 'authenticated', user: pair.user })
    return pair.user
  },

  register: async (input) => {
    await authApi.register(input)
    return get().login({ username: input.username, password: input.password })
  },

  logout: async () => {
    const refreshToken = tokenStorage.getRefreshToken()
    if (refreshToken) {
      try {
        await authApi.logout({ refreshToken })
      } catch {
        // 登出接口失败（Token 已失效、网络异常等）不阻塞本地清理
      }
    }
    tokenStorage.clear()
    set({ status: 'unauthenticated', user: null })
  },

  updateProfile: async (patch) => {
    const user = await usersApi.updateMe(patch)
    set({ user })
    return user
  },
}))

// Token 被清除（刷新失败 / 40101 / 其他标签页登出）时，同步为未登录状态。
tokenStorage.subscribe((tokens) => {
  const { status, bootstrap } = useAuthStore.getState()
  const hasTokens = Boolean(tokens.accessToken || tokens.refreshToken)
  if (!hasTokens) {
    if (status !== 'unauthenticated') {
      useAuthStore.setState({ status: 'unauthenticated', user: null })
    }
    return
  }
  // 其他标签页登录后同步登录态
  if (status === 'unauthenticated') {
    void bootstrap()
  }
})

/** 从错误对象中提取是否为登录失效（供页面判断是否需要额外处理）。 */
export function isUnauthenticatedError(error: unknown): boolean {
  return (
    isApiError(error) &&
    (error.code === 40101 || error.code === 40102)
  )
}
