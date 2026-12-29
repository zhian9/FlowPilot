import { ERROR_CODES } from './types'

/** 客户端内部错误码：网络不可达（非契约业务错误码，仅用于 UI 提示）。 */
export const CLIENT_ERROR_NETWORK = -1
/** 客户端内部错误码：响应不符合信封格式。 */
export const CLIENT_ERROR_INVALID_RESPONSE = -2
/** 客户端内部错误码：未知错误。 */
export const CLIENT_ERROR_UNKNOWN = -3

export interface ApiErrorInit {
  code: number
  message: string
  data?: unknown
  requestId?: string
  httpStatus?: number
}

/**
 * 统一的 API 错误：code/message/data 来自后端信封，或为客户端内部错误码。
 * UI 直接展示 message（后端 message 已保证可直接展示）。
 */
export class ApiError extends Error {
  readonly code: number
  readonly data: unknown
  readonly requestId?: string
  readonly httpStatus?: number

  constructor(init: ApiErrorInit) {
    super(init.message)
    this.name = 'ApiError'
    this.code = init.code
    this.data = init.data ?? null
    this.requestId = init.requestId
    this.httpStatus = init.httpStatus
  }
}

export function isApiError(error: unknown): error is ApiError {
  return error instanceof ApiError
}

/** 从任意错误中提取可展示的消息。 */
export function getErrorMessage(error: unknown, fallback = '操作失败，请稍后重试'): string {
  if (isApiError(error)) {
    return error.message || fallback
  }
  if (error instanceof Error && error.message) {
    return error.message
  }
  return fallback
}

export function isAuthExpiredError(error: unknown): boolean {
  return (
    isApiError(error) &&
    (error.code === ERROR_CODES.UNAUTHENTICATED || error.code === ERROR_CODES.TOKEN_EXPIRED)
  )
}

/** 请求是否因 AbortController.abort() 被取消（取消不是错误，调用方应静默忽略）。 */
export function isRequestCanceled(error: unknown): boolean {
  if (typeof error !== 'object' || error === null) return false
  const candidate = error as { code?: unknown; name?: unknown; __CANCEL__?: unknown }
  return (
    candidate.code === 'ERR_CANCELED' ||
    candidate.name === 'CanceledError' ||
    candidate.__CANCEL__ === true
  )
}
