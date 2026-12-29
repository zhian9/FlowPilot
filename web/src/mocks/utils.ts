/**
 * MSW Mock 通用工具：信封构造、Token 签发/校验、鉴权辅助、资源序列化。
 * 返回结构严格遵循 docs/api/openapi.yaml 与 docs/api/README.md 2.1。
 */
import { HttpResponse, delay } from 'msw'

import { ERROR_CODES } from '@/api/types'
import type {
  ModelConfig,
  TokenPair,
  User,
} from '@/api/types'

import type { MockDb, MockModelConfigRecord, MockUserRecord } from './db'

/** 模拟网络延迟（毫秒） */
export const MOCK_DELAY_MS = 120

export function simulateLatency(): Promise<void> {
  return delay(MOCK_DELAY_MS)
}

export function createMockRequestId(): string {
  return `req_mock_${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10)}`
}

/** 成功信封（HTTP 2xx，code=0）。 */
export function ok<T>(data: T, status: number = 200): Response {
  return HttpResponse.json(
    { code: 0, message: 'ok', data, requestId: createMockRequestId() },
    { status },
  )
}

/** 失败信封（HTTP 4xx/5xx，code 为业务错误码）。 */
export function fail(
  status: number,
  code: number,
  message: string,
  data?: unknown,
): Response {
  return HttpResponse.json(
    {
      code,
      message,
      data: data ?? null,
      requestId: createMockRequestId(),
    },
    { status },
  )
}

export async function readJsonBody<T = Record<string, unknown>>(request: Request): Promise<T | null> {
  try {
    const body: unknown = await request.json()
    if (typeof body !== 'object' || body === null || Array.isArray(body)) {
      return null
    }
    return body as T
  } catch {
    return null
  }
}

export function isNonEmptyString(value: unknown): value is string {
  return typeof value === 'string' && value.length > 0
}

// ---------------------------------------------------------------------------
// Mock Access Token（格式 mock.<base64url(payload)>.<sig>；仅 Mock 使用，不是真实 JWT）
// ---------------------------------------------------------------------------

const ACCESS_TOKEN_TTL_SECONDS = 1800
const REFRESH_TOKEN_TTL_MS = 14 * 24 * 60 * 60 * 1000

interface AccessTokenPayload {
  sub: number
  iat: number
  exp: number
  jti: string
}

function base64UrlEncode(text: string): string {
  const bytes = new TextEncoder().encode(text)
  let binary = ''
  bytes.forEach((byte) => {
    binary += String.fromCharCode(byte)
  })
  return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '')
}

function base64UrlDecode(text: string): string {
  const padded = text.replace(/-/g, '+').replace(/_/g, '/') + '='.repeat((4 - (text.length % 4)) % 4)
  const binary = atob(padded)
  const bytes = Uint8Array.from(binary, (char) => char.charCodeAt(0))
  return new TextDecoder().decode(bytes)
}

export function issueAccessToken(userId: number, nowMs: number = Date.now()): string {
  const nowSec = Math.floor(nowMs / 1000)
  const payload: AccessTokenPayload = {
    sub: userId,
    iat: nowSec,
    exp: nowSec + ACCESS_TOKEN_TTL_SECONDS,
    jti: Math.random().toString(36).slice(2, 10),
  }
  return `mock.${base64UrlEncode(JSON.stringify(payload))}.mocksig`
}

export type AccessTokenCheck =
  | { ok: true; userId: number }
  | { ok: false; reason: 'invalid' | 'expired' }

export function verifyAccessToken(token: string | null, nowMs: number = Date.now()): AccessTokenCheck {
  if (!token) return { ok: false, reason: 'invalid' }
  const parts = token.split('.')
  if (parts.length !== 3 || parts[0] !== 'mock' || parts[2] !== 'mocksig') {
    return { ok: false, reason: 'invalid' }
  }
  try {
    const payload = JSON.parse(base64UrlDecode(parts[1] ?? '')) as Partial<AccessTokenPayload>
    if (typeof payload.sub !== 'number' || typeof payload.exp !== 'number') {
      return { ok: false, reason: 'invalid' }
    }
    if (payload.exp * 1000 <= nowMs) {
      return { ok: false, reason: 'expired' }
    }
    return { ok: true, userId: payload.sub }
  } catch {
    return { ok: false, reason: 'invalid' }
  }
}

export function getBearerToken(request: Request): string | null {
  const header = request.headers.get('Authorization')
  if (!header) return null
  const match = /^Bearer\s+(.+)$/i.exec(header)
  return match?.[1]?.trim() || null
}

export type AuthResult = { ok: true; userId: number } | { ok: false; response: Response }

/**
 * 校验 Authorization：缺少或无效 → 40101；过期 → 40102。
 * 与契约一致（docs/api/README.md 2.1、4.1）。
 */
export function requireAuth(request: Request): AuthResult {
  const token = getBearerToken(request)
  const check = verifyAccessToken(token)
  if (check.ok) {
    return { ok: true, userId: check.userId }
  }
  if (check.reason === 'expired') {
    return {
      ok: false,
      response: fail(401, ERROR_CODES.TOKEN_EXPIRED, '登录已过期，请刷新令牌'),
    }
  }
  return {
    ok: false,
    response: fail(401, ERROR_CODES.UNAUTHENTICATED, '未认证或登录凭证无效'),
  }
}

// ---------------------------------------------------------------------------
// 资源序列化
// ---------------------------------------------------------------------------

export function toApiUser(record: MockUserRecord): User {
  return {
    id: record.id,
    username: record.username,
    email: record.email,
    nickname: record.nickname,
    avatarUrl: record.avatarUrl,
    role: record.role,
    createdAt: record.createdAt,
  }
}

function createRefreshToken(): string {
  let random = ''
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    const bytes = new Uint8Array(24)
    crypto.getRandomValues(bytes)
    bytes.forEach((byte) => {
      random += byte.toString(16).padStart(2, '0')
    })
  } else {
    random = `${Math.random().toString(36).slice(2)}${Date.now().toString(36)}`
  }
  return `mockrt_${random}`
}

/** 为指定用户签发 TokenPair，并把 refreshToken 写入 Mock DB（调用方负责 writeMockDb）。 */
export function issueTokenPair(db: MockDb, user: MockUserRecord): TokenPair {
  const now = Date.now()
  const refreshToken = createRefreshToken()
  db.refreshTokens = db.refreshTokens.filter((record) => record.expiresAt > now)
  db.refreshTokens.push({
    token: refreshToken,
    userId: user.id,
    expiresAt: now + REFRESH_TOKEN_TTL_MS,
  })
  return {
    accessToken: issueAccessToken(user.id, now),
    refreshToken,
    tokenType: 'Bearer',
    expiresIn: ACCESS_TOKEN_TTL_SECONDS,
    user: toApiUser(user),
  }
}

export function maskApiKey(apiKey: string): { apiKeyMasked: string; apiKeyLast4: string } {
  const last4 = apiKey.slice(-4)
  const prefix = apiKey.length >= 8 ? `${apiKey.slice(0, 3)}****${last4}` : `****${last4}`
  return { apiKeyMasked: prefix, apiKeyLast4: last4 }
}

export function toApiModelConfig(record: MockModelConfigRecord): ModelConfig {
  const { apiKeyMasked, apiKeyLast4 } = maskApiKey(record.apiKey)
  return {
    id: record.id,
    name: record.name,
    kind: record.kind,
    provider: record.provider,
    baseUrl: record.baseUrl,
    model: record.model,
    apiKeyMasked,
    apiKeyLast4,
    dimensions: record.dimensions,
    isDefault: record.isDefault,
    createdAt: record.createdAt,
    updatedAt: record.updatedAt,
  }
}
