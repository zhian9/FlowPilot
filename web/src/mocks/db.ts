/**
 * MSW Mock 的内存数据库（持久化到 localStorage，刷新页面不丢数据）。
 *
 * 仅用于后端接口尚未就绪时的前端开发与演示：
 * - 数据结构参照 docs/api/openapi.yaml，仅包含 Mock 所需的最小子集；
 * - 该存储与后端数据库无关，不代表真实表结构；
 * - 存储中的 apiKey / password 为明文，仅存在于浏览器本地 Mock，不得用于任何真实凭据。
 */
import type { ModelKind, ModelProvider, UserRole } from '@/api/types'
import { MOCK_DEMO_ACCOUNT } from '@/lib/env'

export interface MockUserRecord {
  id: number
  username: string
  password: string
  nickname: string
  avatarUrl: string
  email: string | null
  role: UserRole
  createdAt: string
}

export interface MockRefreshTokenRecord {
  token: string
  userId: number
  /** 毫秒时间戳 */
  expiresAt: number
}

export interface MockModelConfigRecord {
  id: number
  userId: number
  name: string
  kind: ModelKind
  provider: ModelProvider
  baseUrl: string
  model: string
  /** 明文 API Key（仅 Mock 使用） */
  apiKey: string
  dimensions: number | null
  isDefault: boolean
  createdAt: string
  updatedAt: string
}

export interface MockDb {
  nextId: {
    user: number
    modelConfig: number
  }
  users: MockUserRecord[]
  refreshTokens: MockRefreshTokenRecord[]
  modelConfigs: MockModelConfigRecord[]
}

const STORAGE_KEY = 'flowpilot.mock.db.v1'

let memoryFallback: MockDb | null = null

function createSeedDb(): MockDb {
  const now = new Date().toISOString()
  return {
    nextId: { user: 2, modelConfig: 1 },
    users: [
      {
        id: 1,
        username: MOCK_DEMO_ACCOUNT.username,
        password: MOCK_DEMO_ACCOUNT.password,
        nickname: MOCK_DEMO_ACCOUNT.nickname,
        avatarUrl: '',
        email: null,
        role: 'user',
        createdAt: now,
      },
    ],
    refreshTokens: [],
    modelConfigs: [],
  }
}

function isMockDb(value: unknown): value is MockDb {
  if (typeof value !== 'object' || value === null) return false
  const db = value as Partial<MockDb>
  return (
    typeof db.nextId === 'object' &&
    db.nextId !== null &&
    Array.isArray(db.users) &&
    Array.isArray(db.refreshTokens) &&
    Array.isArray(db.modelConfigs)
  )
}

export function readMockDb(): MockDb {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY)
    if (raw) {
      const parsed: unknown = JSON.parse(raw)
      if (isMockDb(parsed)) {
        return parsed
      }
    }
  } catch {
    // 解析失败则重建
  }
  if (memoryFallback) {
    return memoryFallback
  }
  const seeded = createSeedDb()
  writeMockDb(seeded)
  return seeded
}

export function writeMockDb(db: MockDb): void {
  memoryFallback = db
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(db))
  } catch {
    // localStorage 不可用时仅保留内存态
  }
}

/** 清空 Mock 数据并恢复预置账号（可用于开发调试）。 */
export function resetMockDb(): void {
  memoryFallback = null
  try {
    window.localStorage.removeItem(STORAGE_KEY)
  } catch {
    // ignore
  }
}
