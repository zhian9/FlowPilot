/**
 * MSW Mock 处理器（按 docs/api/openapi.yaml）。
 *
 * P0 覆盖：健康检查、认证（注册/登录/刷新/登出/微信登录暂缓）、用户资料、模型配置（CRUD + 连通性测试）。
 * 所有响应都使用统一信封 { code, message, data, requestId }（健康检查除外），错误码见 docs/api/README.md 2.1。
 * 后续阶段新增模块时在此补充处理器；后端接口上线后删除对应 Mock 并改为真实联调。
 */
import { http, HttpResponse } from 'msw'

import {
  ERROR_CODES,
  MODEL_KINDS,
  MODEL_PROVIDERS,
  type CreateModelConfigRequest,
  type LoginRequest,
  type ModelConfig,
  type ModelConfigTestResult,
  type RegisterRequest,
  type TokenPair,
  type UpdateMeRequest,
  type UpdateModelConfigRequest,
  type User,
} from '@/api/types'

import { readMockDb, writeMockDb, type MockDb, type MockModelConfigRecord, type MockUserRecord } from './db'
import { approvalHandlers } from './approvalHandlers'
import { checklistHandlers } from './checklistHandlers'
import { knowledgeHandlers } from './knowledgeHandlers'
import { runHandlers } from './runHandlers'
import { workflowHandlers } from './workflowHandlers'
import {
  fail,
  isNonEmptyString,
  issueTokenPair,
  ok,
  readJsonBody,
  requireAuth,
  simulateLatency,
  toApiModelConfig,
  toApiUser,
} from './utils'

const USERNAME_PATTERN = /^[a-zA-Z0-9_]{4,32}$/
const BASE_URL_PATTERN = /^https?:\/\//
const DEFAULT_DEEPSEEK_BASE_URL = 'https://api.deepseek.com/v1'
const DEFAULT_OPENCODE_GO_BASE_URL = 'https://opencode.ai/inference/go/openai/v1'

// ---------------------------------------------------------------------------
// 认证
// ---------------------------------------------------------------------------

function validateRegisterBody(body: Partial<RegisterRequest> | null): string | null {
  if (!body) return '请求体格式不正确'
  if (!isNonEmptyString(body.username) || !USERNAME_PATTERN.test(body.username)) {
    return '用户名需为 4～32 位字母、数字或下划线'
  }
  if (typeof body.password !== 'string' || body.password.length < 8 || body.password.length > 64) {
    return '密码长度需为 8～64 位'
  }
  if (body.nickname !== undefined) {
    if (typeof body.nickname !== 'string' || body.nickname.length < 1 || body.nickname.length > 64) {
      return '昵称长度需为 1～64 个字符'
    }
  }
  return null
}

function handleRegister() {
  return http.post('*/api/v1/auth/register', async ({ request }) => {
    await simulateLatency()
    const body = await readJsonBody<Partial<RegisterRequest>>(request)
    const validationError = validateRegisterBody(body)
    if (validationError || !body) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, validationError ?? '请求参数有误')
    }

    const db = readMockDb()
    const username = body.username as string
    if (db.users.some((user) => user.username === username)) {
      return fail(409, ERROR_CODES.CONFLICT, '用户名已存在')
    }

    const record: MockUserRecord = {
      id: db.nextId.user,
      username,
      password: body.password as string,
      nickname: body.nickname ?? username,
      avatarUrl: '',
      email: null,
      role: 'user',
      createdAt: new Date().toISOString(),
    }
    db.nextId.user += 1
    db.users.push(record)
    writeMockDb(db)

    return ok<User>(toApiUser(record), 201)
  })
}

function handleLogin() {
  return http.post('*/api/v1/auth/login', async ({ request }) => {
    await simulateLatency()
    const body = await readJsonBody<Partial<LoginRequest>>(request)
    if (!body || !isNonEmptyString(body.username) || typeof body.password !== 'string') {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '请输入用户名和密码')
    }

    const db = readMockDb()
    const user = db.users.find(
      (candidate) => candidate.username === body.username && candidate.password === body.password,
    )
    if (!user) {
      // 契约：用户名或密码错误统一 40101，不区分
      return fail(401, ERROR_CODES.UNAUTHENTICATED, '用户名或密码错误')
    }

    const pair = issueTokenPair(db, user)
    writeMockDb(db)
    return ok<TokenPair>(pair)
  })
}

function handleRefresh() {
  return http.post('*/api/v1/auth/refresh', async ({ request }) => {
    await simulateLatency()
    const body = await readJsonBody<{ refreshToken?: unknown }>(request)
    if (!body || !isNonEmptyString(body.refreshToken)) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '缺少 refreshToken')
    }

    const db = readMockDb()
    const now = Date.now()
    const record = db.refreshTokens.find((item) => item.token === body.refreshToken)
    if (!record || record.expiresAt <= now) {
      db.refreshTokens = db.refreshTokens.filter((item) => item.expiresAt > now)
      writeMockDb(db)
      return fail(401, ERROR_CODES.UNAUTHENTICATED, '登录已失效，请重新登录')
    }

    const user = db.users.find((item) => item.id === record.userId)
    // 轮换：旧 refreshToken 立即失效
    db.refreshTokens = db.refreshTokens.filter((item) => item.token !== record.token)
    if (!user) {
      writeMockDb(db)
      return fail(401, ERROR_CODES.UNAUTHENTICATED, '登录已失效，请重新登录')
    }

    const pair = issueTokenPair(db, user)
    writeMockDb(db)
    return ok<TokenPair>(pair)
  })
}

function handleLogout() {
  return http.post('*/api/v1/auth/logout', async ({ request }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const body = await readJsonBody<{ refreshToken?: unknown }>(request)
    if (!body || !isNonEmptyString(body.refreshToken)) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '缺少 refreshToken')
    }

    const db = readMockDb()
    db.refreshTokens = db.refreshTokens.filter(
      (item) => !(item.token === body.refreshToken && item.userId === auth.userId),
    )
    writeMockDb(db)
    return ok<null>(null)
  })
}

function handleWechatLogin() {
  // 小程序暂缓：契约保留，固定返回 50301（docs/api/README.md 4.1）
  return http.post('*/api/v1/auth/wechat/login', async () => {
    await simulateLatency()
    return fail(503, ERROR_CODES.DEPENDENCY_UNAVAILABLE, '微信小程序登录暂缓/未配置，请使用账号密码登录')
  })
}

// ---------------------------------------------------------------------------
// 用户资料
// ---------------------------------------------------------------------------

function handleGetMe() {
  return http.get('*/api/v1/users/me', async ({ request }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const user = db.users.find((item) => item.id === auth.userId)
    if (!user) {
      return fail(404, ERROR_CODES.NOT_FOUND, '用户不存在')
    }
    return ok<User>(toApiUser(user))
  })
}

function handleUpdateMe() {
  return http.patch('*/api/v1/users/me', async ({ request }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const body = await readJsonBody<UpdateMeRequest>(request)
    if (!body) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求参数有误')
    }
    if (body.nickname !== undefined) {
      if (typeof body.nickname !== 'string' || body.nickname.length < 1 || body.nickname.length > 64) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, '昵称长度需为 1～64 个字符')
      }
    }
    if (body.avatarUrl !== undefined) {
      if (typeof body.avatarUrl !== 'string' || body.avatarUrl.length > 512) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, '头像地址不能超过 512 个字符')
      }
    }

    const db = readMockDb()
    const user = db.users.find((item) => item.id === auth.userId)
    if (!user) {
      return fail(404, ERROR_CODES.NOT_FOUND, '用户不存在')
    }
    if (body.nickname !== undefined) user.nickname = body.nickname
    if (body.avatarUrl !== undefined) user.avatarUrl = body.avatarUrl
    writeMockDb(db)
    return ok<User>(toApiUser(user))
  })
}

// ---------------------------------------------------------------------------
// 模型配置
// ---------------------------------------------------------------------------

interface NormalizedModelConfigInput {
  name: string
  kind: MockModelConfigRecord['kind']
  provider: MockModelConfigRecord['provider']
  baseUrl: string
  model: string
  apiKey: string
  dimensions: number | null
  isDefault: boolean
}

type ConfigValidationResult =
  | { ok: true; value: NormalizedModelConfigInput }
  | { ok: false; message: string }

function isValidBaseUrl(value: string): boolean {
  return value.length <= 255 && BASE_URL_PATTERN.test(value)
}

function normalizeCreateModelConfig(body: Partial<CreateModelConfigRequest>): ConfigValidationResult {
  if (!isNonEmptyString(body.name) || body.name.length > 64) {
    return { ok: false, message: '名称需为 1～64 个字符' }
  }
  if (!MODEL_KINDS.includes(body.kind as never)) {
    return { ok: false, message: 'kind 只能为 chat 或 embedding' }
  }
  const kind = body.kind as MockModelConfigRecord['kind']
  if (!MODEL_PROVIDERS.includes(body.provider as never)) {
    return { ok: false, message: 'provider 只能为 deepseek、openai_compatible 或 opencode_go' }
  }
  const provider = body.provider as MockModelConfigRecord['provider']
  if (kind === 'embedding' && provider !== 'openai_compatible' && provider !== 'opencode_go') {
    return { ok: false, message: 'embedding 类型仅支持 openai_compatible 或 opencode_go' }
  }

  let baseUrl = typeof body.baseUrl === 'string' ? body.baseUrl.trim() : ''
  if (baseUrl === '') {
    if (provider === 'deepseek') {
      baseUrl = DEFAULT_DEEPSEEK_BASE_URL
    } else if (provider === 'opencode_go') {
      baseUrl = DEFAULT_OPENCODE_GO_BASE_URL
    } else {
      return { ok: false, message: '请填写 baseUrl' }
    }
  } else if (!isValidBaseUrl(baseUrl)) {
    return { ok: false, message: 'baseUrl 需以 http:// 或 https:// 开头且不超过 255 个字符' }
  }

  if (!isNonEmptyString(body.model) || body.model.length > 128) {
    return { ok: false, message: 'model 需为 1～128 个字符' }
  }
  if (!isNonEmptyString(body.apiKey) || body.apiKey.length > 512) {
    return { ok: false, message: 'apiKey 需为 1～512 个字符' }
  }

  let dimensions: number | null = null
  if (kind === 'embedding') {
    if (
      typeof body.dimensions !== 'number' ||
      !Number.isInteger(body.dimensions) ||
      body.dimensions < 1 ||
      body.dimensions > 8192
    ) {
      return { ok: false, message: 'embedding 类型必须填写 dimensions（1～8192 的整数）' }
    }
    dimensions = body.dimensions
  } else if (body.dimensions !== undefined && body.dimensions !== null) {
    return { ok: false, message: 'chat 类型的 dimensions 必须为 null' }
  }

  return {
    ok: true,
    value: {
      name: body.name,
      kind,
      provider,
      baseUrl,
      model: body.model,
      apiKey: body.apiKey,
      dimensions,
      isDefault: body.isDefault === true,
    },
  }
}

function clearOtherDefaults(
  db: MockDb,
  userId: number,
  kind: MockModelConfigRecord['kind'],
  exceptId: number | null,
): void {
  db.modelConfigs.forEach((config) => {
    if (config.userId === userId && config.kind === kind && config.id !== exceptId) {
      config.isDefault = false
    }
  })
}

function handleListModelConfigs() {
  return http.get('*/api/v1/model-configs', async ({ request }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const url = new URL(request.url)
    const kindParam = url.searchParams.get('kind')
    if (kindParam !== null && kindParam !== 'chat' && kindParam !== 'embedding') {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'kind 只能为 chat 或 embedding')
    }

    const db = readMockDb()
    const items = db.modelConfigs
      .filter((config) => config.userId === auth.userId)
      .filter((config) => (kindParam ? config.kind === kindParam : true))
      .sort((a, b) => a.createdAt.localeCompare(b.createdAt) || a.id - b.id)
      .map(toApiModelConfig)

    return ok<ModelConfig[]>(items)
  })
}

function handleCreateModelConfig() {
  return http.post('*/api/v1/model-configs', async ({ request }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const body = await readJsonBody<Partial<CreateModelConfigRequest>>(request)
    const normalized = normalizeCreateModelConfig(body ?? {})
    if (!normalized.ok) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, normalized.message)
    }

    const db = readMockDb()
    const input = normalized.value
    if (db.modelConfigs.some((config) => config.userId === auth.userId && config.name === input.name)) {
      return fail(409, ERROR_CODES.CONFLICT, '模型配置名称已存在')
    }

    const now = new Date().toISOString()
    const record: MockModelConfigRecord = {
      id: db.nextId.modelConfig,
      userId: auth.userId,
      ...input,
      createdAt: now,
      updatedAt: now,
    }
    db.nextId.modelConfig += 1
    db.modelConfigs.push(record)
    if (record.isDefault) {
      clearOtherDefaults(db, auth.userId, record.kind, record.id)
    }
    writeMockDb(db)

    return ok<ModelConfig>(toApiModelConfig(record), 201)
  })
}

function handleGetModelConfig() {
  return http.get('*/api/v1/model-configs/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const id = Number(params.id)
    const db = readMockDb()
    const record = db.modelConfigs.find((config) => config.id === id && config.userId === auth.userId)
    if (!record) {
      return fail(404, ERROR_CODES.NOT_FOUND, '模型配置不存在')
    }
    return ok<ModelConfig>(toApiModelConfig(record))
  })
}

function handleUpdateModelConfig() {
  return http.patch('*/api/v1/model-configs/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const id = Number(params.id)
    const body = await readJsonBody<UpdateModelConfigRequest>(request)
    if (!body) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求参数有误')
    }

    const db = readMockDb()
    const record = db.modelConfigs.find((config) => config.id === id && config.userId === auth.userId)
    if (!record) {
      return fail(404, ERROR_CODES.NOT_FOUND, '模型配置不存在')
    }

    // 先完整校验，再写入，避免部分更新
    const next: MockModelConfigRecord = { ...record }

    if (body.name !== undefined) {
      if (!isNonEmptyString(body.name) || body.name.length > 64) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, '名称需为 1～64 个字符')
      }
      const duplicated = db.modelConfigs.some(
        (config) => config.userId === auth.userId && config.id !== record.id && config.name === body.name,
      )
      if (duplicated) {
        return fail(409, ERROR_CODES.CONFLICT, '模型配置名称已存在')
      }
      next.name = body.name
    }

    if (body.provider !== undefined) {
      if (!MODEL_PROVIDERS.includes(body.provider as never)) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, 'provider 只能为 deepseek、openai_compatible 或 opencode_go')
      }
      if (
        record.kind === 'embedding' &&
        body.provider !== 'openai_compatible' &&
        body.provider !== 'opencode_go'
      ) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, 'embedding 类型仅支持 openai_compatible 或 opencode_go')
      }
      next.provider = body.provider
    }

    if (body.baseUrl !== undefined) {
      if (typeof body.baseUrl !== 'string') {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, 'baseUrl 格式不正确')
      }
      const trimmed = body.baseUrl.trim()
      if (trimmed === '') {
        if (next.provider === 'deepseek') {
          next.baseUrl = DEFAULT_DEEPSEEK_BASE_URL
        } else if (next.provider === 'opencode_go') {
          next.baseUrl = DEFAULT_OPENCODE_GO_BASE_URL
        } else {
          return fail(400, ERROR_CODES.VALIDATION_FAILED, '请填写 baseUrl')
        }
      } else if (!isValidBaseUrl(trimmed)) {
        return fail(
          400,
          ERROR_CODES.VALIDATION_FAILED,
          'baseUrl 需以 http:// 或 https:// 开头且不超过 255 个字符',
        )
      } else {
        next.baseUrl = trimmed
      }
    }

    if (body.model !== undefined) {
      if (!isNonEmptyString(body.model) || body.model.length > 128) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, 'model 需为 1～128 个字符')
      }
      next.model = body.model
    }

    if (body.apiKey !== undefined && body.apiKey !== null) {
      if (!isNonEmptyString(body.apiKey) || body.apiKey.length > 512) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, 'apiKey 需为 1～512 个字符')
      }
      next.apiKey = body.apiKey
    }

    if (body.dimensions !== undefined) {
      if (record.kind === 'chat') {
        if (body.dimensions !== null) {
          return fail(400, ERROR_CODES.VALIDATION_FAILED, 'chat 类型的 dimensions 必须为 null')
        }
      } else if (
        typeof body.dimensions !== 'number' ||
        !Number.isInteger(body.dimensions) ||
        body.dimensions < 1 ||
        body.dimensions > 8192
      ) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, 'dimensions 需为 1～8192 的整数')
      }
      next.dimensions = body.dimensions
    }

    if (body.isDefault !== undefined) {
      if (typeof body.isDefault !== 'boolean') {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, 'isDefault 必须为布尔值')
      }
      next.isDefault = body.isDefault
    }

    next.updatedAt = new Date().toISOString()
    Object.assign(record, next)
    if (record.isDefault) {
      clearOtherDefaults(db, auth.userId, record.kind, record.id)
    }
    writeMockDb(db)

    return ok<ModelConfig>(toApiModelConfig(record))
  })
}

function handleDeleteModelConfig() {
  return http.delete('*/api/v1/model-configs/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const id = Number(params.id)
    const db = readMockDb()
    const index = db.modelConfigs.findIndex(
      (config) => config.id === id && config.userId === auth.userId,
    )
    if (index < 0) {
      return fail(404, ERROR_CODES.NOT_FOUND, '模型配置不存在')
    }
    const referencedByKb = db.knowledgeBases.some(
      (kb) => kb.userId === auth.userId && kb.embeddingModelId === id,
    )
    if (referencedByKb) {
      return fail(409, ERROR_CODES.CONFLICT, '模型配置正被知识库引用，无法删除')
    }
    db.modelConfigs.splice(index, 1)
    writeMockDb(db)
    return ok<null>(null)
  })
}

function handleTestModelConfig() {
  return http.post('*/api/v1/model-configs/:id/test', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const id = Number(params.id)
    const db = readMockDb()
    const record = db.modelConfigs.find((config) => config.id === id && config.userId === auth.userId)
    if (!record) {
      return fail(404, ERROR_CODES.NOT_FOUND, '模型配置不存在')
    }

    // Mock 约定：apiKey 含 "invalid" 时模拟连通性失败（用于验证 ok=false 的展示分支）
    const result: ModelConfigTestResult = record.apiKey.toLowerCase().includes('invalid')
      ? {
          ok: false,
          latencyMs: 48,
          model: record.model,
          error: '认证失败（401）：API Key 无效',
        }
      : {
          ok: true,
          latencyMs: 180 + (record.id % 5) * 20,
          model: record.model,
        }
    return ok<ModelConfigTestResult>(result)
  })
}

export const handlers = [
  // 健康检查（不套信封）
  http.get('*/healthz', () => HttpResponse.json({ status: 'ok' })),
  http.get('*/readyz', () =>
    HttpResponse.json({
      status: 'ok',
      checks: { mysql: 'ok', redis: 'ok', qdrant: 'ok', minio: 'ok' },
    }),
  ),

  // 认证
  handleRegister(),
  handleLogin(),
  handleRefresh(),
  handleLogout(),
  handleWechatLogin(),

  // 用户
  handleGetMe(),
  handleUpdateMe(),

  // 模型配置
  handleListModelConfigs(),
  handleCreateModelConfig(),
  handleGetModelConfig(),
  handleUpdateModelConfig(),
  handleDeleteModelConfig(),
  handleTestModelConfig(),

  // 工作流
  ...workflowHandlers,

  // 运行、已发布工作流
  ...runHandlers,

  // 人工审批
  ...approvalHandlers,

  // 运行结果任务清单
  ...checklistHandlers,

  // 知识库、文档、检索
  ...knowledgeHandlers,
]
