/**
 * 运行事件流（SSE）客户端。
 *
 * - 浏览器 EventSource 无法携带 Authorization，因此使用 fetch + ReadableStream 手动解析
 *   `id:` / `event:` / `data:` 行与 `: ping` 心跳注释（docs/api/README.md 第 5 节）。
 * - 收到 40102 时刷新 Token 并重连一次。
 * - 解析器 parseSseStream 为纯函数式异步生成器，可被真实后端与单元测试复用。
 */
import { API_BASE_URL, refreshTokens } from './client'
import { ApiError, CLIENT_ERROR_INVALID_RESPONSE, CLIENT_ERROR_NETWORK } from './errors'
import { tokenStorage } from './tokens'
import { ERROR_CODES, type ErrorEnvelope } from './types'

export interface SseMessage {
  id: string | null
  event: string | null
  data: string
}

/** 解析单个 SSE 事件块（块内以换行分隔字段，空行/注释行忽略）。 */
function parseSseBlock(block: string): SseMessage | null {
  let id: string | null = null
  let event: string | null = null
  const dataLines: string[] = []

  for (const line of block.split('\n')) {
    if (line === '' || line.startsWith(':')) continue
    const colon = line.indexOf(':')
    const field = colon === -1 ? line : line.slice(0, colon)
    let value = colon === -1 ? '' : line.slice(colon + 1)
    if (value.startsWith(' ')) value = value.slice(1)

    if (field === 'id') {
      id = value
    } else if (field === 'event') {
      event = value
    } else if (field === 'data') {
      dataLines.push(value)
    }
  }

  if (dataLines.length === 0) return null
  return { id, event, data: dataLines.join('\n') }
}

/**
 * 逐块解析 text/event-stream 响应体。
 * - 事件之间以空行分隔；支持 \n 与 \r\n（含跨 chunk 截断的 \r\n）；
 * - `: ping` 等注释行忽略；
 * - 多行 data 以 \n 连接；
 * - 流结束（或 AbortSignal 触发导致读取抛错）时停止。
 */
export async function* parseSseStream(
  body: ReadableStream<Uint8Array>,
): AsyncGenerator<SseMessage, void, void> {
  const reader = body.getReader()
  const decoder = new TextDecoder('utf-8')
  let buffer = ''

  const consumeBuffer = function* (): Generator<SseMessage, void, void> {
    let boundary = buffer.indexOf('\n\n')
    while (boundary !== -1) {
      const block = buffer.slice(0, boundary)
      buffer = buffer.slice(boundary + 2)
      const message = parseSseBlock(block)
      if (message) yield message
      boundary = buffer.indexOf('\n\n')
    }
  }

  try {
    while (true) {
      const { done, value } = await reader.read()
      if (done) break
      buffer += decoder.decode(value, { stream: true })
      // 仅归一化已完整到达的 \r\n；末尾单独的 \r 留待下一块拼接
      buffer = buffer.replace(/\r\n/g, '\n')
      yield* consumeBuffer()
    }

    buffer += decoder.decode()
    buffer = buffer.replace(/\r\n/g, '\n').replace(/\r/g, '\n')
    yield* consumeBuffer()
    // 流结束但最后一个事件后没有空行
    if (buffer.trim() !== '') {
      const message = parseSseBlock(buffer)
      if (message) yield message
    }
  } finally {
    try {
      reader.releaseLock()
    } catch {
      // ignore
    }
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

async function openEventStream(
  runId: number,
  signal: AbortSignal,
  retried: boolean,
): Promise<Response> {
  let response: Response
  try {
    response = await fetch(`${API_BASE_URL}/runs/${runId}/events`, {
      method: 'GET',
      headers: {
        Accept: 'text/event-stream',
        ...(tokenStorage.getAccessToken()
          ? { Authorization: `Bearer ${tokenStorage.getAccessToken()}` }
          : {}),
        'X-Client': 'web',
      },
      signal,
      cache: 'no-store',
    })
  } catch (error) {
    if ((error as { name?: string }).name === 'AbortError') throw error
    throw new ApiError({
      code: CLIENT_ERROR_NETWORK,
      message: '无法连接到事件流，请检查网络连接',
    })
  }

  const contentType = response.headers.get('content-type') ?? ''
  if (response.ok && response.body && contentType.includes('text/event-stream')) {
    return response
  }

  let payload: unknown = null
  try {
    payload = await response.clone().json()
  } catch {
    payload = null
  }

  if (response.status === 401 && !retried && isErrorEnvelope(payload) && payload.code === ERROR_CODES.TOKEN_EXPIRED) {
    await refreshTokens()
    return openEventStream(runId, signal, true)
  }

  if (isErrorEnvelope(payload)) {
    throw new ApiError({
      code: payload.code,
      message: payload.message,
      data: payload.data,
      requestId: payload.requestId,
      httpStatus: response.status,
    })
  }

  throw new ApiError({
    code: CLIENT_ERROR_INVALID_RESPONSE,
    message: '事件流不可用',
    httpStatus: response.status,
  })
}

/**
 * 打开运行事件流（GET /runs/{id}/events）。
 * 成功时返回 text/event-stream 的 Response（调用方用 parseSseStream 消费）；
 * 失败时抛出 ApiError（40102 会先刷新 Token 并重连一次）。
 */
export async function fetchRunEventStream(runId: number, signal: AbortSignal): Promise<Response> {
  return openEventStream(runId, signal, false)
}
