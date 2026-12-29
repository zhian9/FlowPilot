/**
 * 唯一 HTTP 出口（Web）。
 *
 * 职责：
 * - 注入 Authorization、X-Client: web、X-Request-ID
 * - 解析统一信封 { code, message, data, requestId }，成功返回 data
 * - 业务错误统一抛出 ApiError { code, message, data, requestId, httpStatus }
 * - 收到 40102（TOKEN_EXPIRED）时用 refreshToken 刷新一次并重放原请求（并发请求共享同一次刷新）
 * - 刷新失败 / 40101：清除本地 Token（authStore 订阅 token 变化后把用户置为未登录，受保护路由跳转登录页）
 *
 * 约定：组件与 feature 代码不得直接使用 fetch/axios，只能调用 src/api/ 下导出的函数。
 */
import axios, { AxiosError, type AxiosRequestConfig, type InternalAxiosRequestConfig } from 'axios'

import {
  ApiError,
  CLIENT_ERROR_INVALID_RESPONSE,
  CLIENT_ERROR_NETWORK,
  CLIENT_ERROR_UNKNOWN,
} from './errors'
import { tokenStorage } from './tokens'
import { ERROR_CODES, type Envelope, type ErrorEnvelope, type TokenPair } from './types'

declare module 'axios' {
  export interface AxiosRequestConfig {
    /** 不附加 Authorization（注册/登录/刷新等公开接口） */
    skipAuth?: boolean
    /** 收到 40102 时不尝试刷新（认证类接口自身） */
    skipAuthRefresh?: boolean
    /** 收到 40101/40102 时不走"会话失效 → 清 Token"逻辑（认证类接口自身） */
    skipAuthRedirect?: boolean
    /** 内部标记：本请求已经因 40102 刷新重放过一次 */
    _retried?: boolean
  }
}

function normalizeBaseUrl(raw: string | undefined): string {
  const value = (raw ?? '').trim()
  const base = value === '' ? '/api/v1' : value
  return base.replace(/\/+$/, '')
}

/** 后端 API 基地址，默认 /api/v1（开发期由 Vite 代理 /api → http://localhost:8080）。 */
export const API_BASE_URL = normalizeBaseUrl(import.meta.env.VITE_API_BASE_URL)

const REQUEST_TIMEOUT_MS = 30_000

const http = axios.create({
  baseURL: API_BASE_URL,
  timeout: REQUEST_TIMEOUT_MS,
})

function createRequestId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `req_${crypto.randomUUID().replace(/-/g, '')}`
  }
  return `req_${Date.now().toString(36)}${Math.random().toString(36).slice(2, 10)}`
}

http.interceptors.request.use((config: InternalAxiosRequestConfig) => {
  config.headers.set('X-Client', 'web')
  if (!config.headers.has('X-Request-ID')) {
    config.headers.set('X-Request-ID', createRequestId())
  }
  if (!config.skipAuth) {
    const accessToken = tokenStorage.getAccessToken()
    if (accessToken) {
      config.headers.set('Authorization', `Bearer ${accessToken}`)
    } else {
      config.headers.delete('Authorization')
    }
  }
  return config
})

function fallbackMessageForStatus(status: number | undefined): string {
  switch (status) {
    case 400:
      return '请求参数有误'
    case 401:
      return '登录已失效，请重新登录'
    case 403:
      return '没有权限执行该操作'
    case 404:
      return '资源不存在或已被删除'
    case 409:
      return '操作冲突，请刷新后重试'
    case 429:
      return '请求过于频繁，请稍后再试'
    case 500:
    case 502:
    case 503:
    case 504:
      return '服务暂时不可用，请稍后重试'
    default:
      return '请求失败，请稍后重试'
  }
}

function isErrorEnvelope(value: unknown): value is ErrorEnvelope {
  return (
    typeof value === 'object' &&
    value !== null &&
    typeof (value as { code?: unknown }).code === 'number' &&
    typeof (value as { message?: unknown }).message === 'string'
  )
}

function toApiErrorFromResponse(error: AxiosError): ApiError {
  const response = error.response
  const status = response?.status
  const payload: unknown = response?.data
  if (isErrorEnvelope(payload)) {
    const headerRequestId = response?.headers?.['x-request-id']
    const requestId =
      typeof payload.requestId === 'string'
        ? payload.requestId
        : typeof headerRequestId === 'string'
          ? headerRequestId
          : undefined
    return new ApiError({
      code: payload.code,
      message: payload.message || fallbackMessageForStatus(status),
      data: payload.data,
      requestId,
      httpStatus: status,
    })
  }
  return new ApiError({
    code: status === 401 ? ERROR_CODES.UNAUTHENTICATED : CLIENT_ERROR_UNKNOWN,
    message: fallbackMessageForStatus(status),
    data: null,
    httpStatus: status,
  })
}

// ---------------------------------------------------------------------------
// Token 刷新（单飞）与重放
// ---------------------------------------------------------------------------

let refreshPromise: Promise<TokenPair> | null = null

async function performRefresh(): Promise<TokenPair> {
  const refreshToken = tokenStorage.getRefreshToken()
  if (!refreshToken) {
    throw new ApiError({
      code: ERROR_CODES.UNAUTHENTICATED,
      message: '登录已失效，请重新登录',
      httpStatus: 401,
    })
  }

  try {
    // 使用独立的 axios 调用，避免经过拦截器造成递归刷新
    const response = await axios.post<Envelope<TokenPair>>(
      `${API_BASE_URL}/auth/refresh`,
      { refreshToken },
      {
        timeout: REQUEST_TIMEOUT_MS,
        headers: { 'X-Client': 'web', 'X-Request-ID': createRequestId() },
      },
    )
    const body = response.data
    if (!body || body.code !== 0 || !body.data?.accessToken || !body.data?.refreshToken) {
      throw new ApiError({
        code: CLIENT_ERROR_INVALID_RESPONSE,
        message: '刷新登录状态失败，请重新登录',
        httpStatus: response.status,
      })
    }
    tokenStorage.setTokens({
      accessToken: body.data.accessToken,
      refreshToken: body.data.refreshToken,
    })
    return body.data
  } catch (error) {
    if (error instanceof ApiError) {
      throw error
    }
    if (axios.isAxiosError(error)) {
      if (!error.response) {
        throw new ApiError({
          code: CLIENT_ERROR_NETWORK,
          message: '网络异常，请检查网络连接后重试',
        })
      }
      const normalized = toApiErrorFromResponse(error)
      const sessionRejected =
        error.response.status === 401 ||
        normalized.code === ERROR_CODES.UNAUTHENTICATED ||
        normalized.code === ERROR_CODES.TOKEN_EXPIRED
      if (sessionRejected) {
        // 刷新接口返回 401 / 40101 / 40102：登录已失效
        throw new ApiError({
          code: ERROR_CODES.UNAUTHENTICATED,
          message: normalized.message || '登录已失效，请重新登录',
          data: normalized.data,
          httpStatus: normalized.httpStatus ?? 401,
        })
      }
      // 5xx / 50301 等：服务端暂时不可用，保留登录态，交由调用方提示重试
      throw normalized
    }
    throw new ApiError({
      code: CLIENT_ERROR_UNKNOWN,
      message: '刷新登录状态失败，请稍后重试',
    })
  }
}

/**
 * 刷新 Token 对（刷新时轮换 refreshToken）。并发调用共享同一次刷新请求。
 * 失败时清除本地 Token；调用方通常会收到 40101。
 */
export function refreshTokens(): Promise<TokenPair> {
  if (!refreshPromise) {
    refreshPromise = performRefresh().finally(() => {
      refreshPromise = null
    })
  }
  return refreshPromise
}

function handleSessionExpired(): void {
  tokenStorage.clear()
}

// ---------------------------------------------------------------------------
// 请求入口
// ---------------------------------------------------------------------------

export type RequestConfig = AxiosRequestConfig

/**
 * 发起请求并解包信封，返回 data。
 * 失败抛出 ApiError；请求被取消时抛出 axios 的 CanceledError（可用 axios.isCancel 判断）。
 */
export async function request<T>(config: RequestConfig): Promise<T> {
  try {
    const response = await http.request<Envelope<T>>(config)
    const body: unknown = response.data
    if (!isErrorEnvelope(body)) {
      throw new ApiError({
        code: CLIENT_ERROR_INVALID_RESPONSE,
        message: '服务返回数据格式异常，请稍后重试',
        httpStatus: response.status,
      })
    }
    if (body.code !== 0) {
      throw new ApiError({
        code: body.code,
        message: body.message || '请求失败，请稍后重试',
        data: body.data,
        requestId: body.requestId,
        httpStatus: response.status,
      })
    }
    return body.data as T
  } catch (error) {
    if (error instanceof ApiError) {
      throw error
    }
    if (axios.isCancel(error)) {
      throw error
    }
    if (axios.isAxiosError(error)) {
      if (!error.response) {
        throw new ApiError({
          code: CLIENT_ERROR_NETWORK,
          message: '网络异常，请检查网络连接后重试',
        })
      }

      const apiError = toApiErrorFromResponse(error)

      if (apiError.code === ERROR_CODES.TOKEN_EXPIRED && !config._retried && !config.skipAuthRefresh) {
        try {
          await refreshTokens()
          return await request<T>({ ...config, _retried: true })
        } catch (refreshError) {
          const sessionInvalid =
            refreshError instanceof ApiError &&
            (refreshError.code === ERROR_CODES.UNAUTHENTICATED ||
              refreshError.code === ERROR_CODES.TOKEN_EXPIRED)
          if (sessionInvalid) {
            handleSessionExpired()
          }
          if (refreshError instanceof ApiError) {
            throw refreshError
          }
          throw new ApiError({
            code: ERROR_CODES.UNAUTHENTICATED,
            message: '登录已失效，请重新登录',
            httpStatus: 401,
          })
        }
      }

      if (
        (apiError.code === ERROR_CODES.TOKEN_EXPIRED ||
          apiError.code === ERROR_CODES.UNAUTHENTICATED) &&
        !config.skipAuthRedirect
      ) {
        handleSessionExpired()
      }

      throw apiError
    }

    throw new ApiError({
      code: CLIENT_ERROR_UNKNOWN,
      message: '发生未知错误，请稍后重试',
    })
  }
}

export function get<T>(url: string, config?: RequestConfig): Promise<T> {
  return request<T>({ ...config, method: 'GET', url })
}

export function post<T>(url: string, data?: unknown, config?: RequestConfig): Promise<T> {
  return request<T>({ ...config, method: 'POST', url, data })
}

export function put<T>(url: string, data?: unknown, config?: RequestConfig): Promise<T> {
  return request<T>({ ...config, method: 'PUT', url, data })
}

export function patch<T>(url: string, data?: unknown, config?: RequestConfig): Promise<T> {
  return request<T>({ ...config, method: 'PATCH', url, data })
}

export function del<T>(url: string, config?: RequestConfig): Promise<T> {
  return request<T>({ ...config, method: 'DELETE', url })
}
