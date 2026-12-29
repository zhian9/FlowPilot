/**
 * Token 存储：localStorage 持久化 + 同标签页订阅 + 跨标签页 storage 事件同步。
 *
 * 注意：仅保存 accessToken / refreshToken（契约规定的双 Token），不保存密码、API Key 等敏感信息。
 */

const ACCESS_TOKEN_KEY = 'flowpilot.accessToken'
const REFRESH_TOKEN_KEY = 'flowpilot.refreshToken'

export interface StoredTokens {
  accessToken: string | null
  refreshToken: string | null
}

type Listener = (tokens: StoredTokens) => void

const listeners = new Set<Listener>()

function safeGet(key: string): string | null {
  try {
    return window.localStorage.getItem(key)
  } catch {
    return null
  }
}

function safeSet(key: string, value: string): void {
  try {
    window.localStorage.setItem(key, value)
  } catch {
    // 存储不可用（隐私模式等）时仅保留内存语义的降级：忽略写入失败
  }
}

function safeRemove(key: string): void {
  try {
    window.localStorage.removeItem(key)
  } catch {
    // ignore
  }
}

function current(): StoredTokens {
  return {
    accessToken: safeGet(ACCESS_TOKEN_KEY),
    refreshToken: safeGet(REFRESH_TOKEN_KEY),
  }
}

function notify(): void {
  const tokens = current()
  listeners.forEach((listener) => listener(tokens))
}

if (typeof window !== 'undefined') {
  window.addEventListener('storage', (event) => {
    if (event.key === null || event.key === ACCESS_TOKEN_KEY || event.key === REFRESH_TOKEN_KEY) {
      notify()
    }
  })
}

export const tokenStorage = {
  getAccessToken(): string | null {
    return safeGet(ACCESS_TOKEN_KEY)
  },

  getRefreshToken(): string | null {
    return safeGet(REFRESH_TOKEN_KEY)
  },

  getTokens(): StoredTokens {
    return current()
  },

  hasRefreshToken(): boolean {
    return Boolean(safeGet(REFRESH_TOKEN_KEY))
  },

  setTokens(tokens: { accessToken: string; refreshToken: string }): void {
    safeSet(ACCESS_TOKEN_KEY, tokens.accessToken)
    safeSet(REFRESH_TOKEN_KEY, tokens.refreshToken)
    notify()
  },

  clear(): void {
    safeRemove(ACCESS_TOKEN_KEY)
    safeRemove(REFRESH_TOKEN_KEY)
    notify()
  },

  /** 订阅 token 变化（登录、刷新、清除、其他标签页变更）。返回取消订阅函数。 */
  subscribe(listener: Listener): () => void {
    listeners.add(listener)
    return () => {
      listeners.delete(listener)
    }
  },
}
