/**
 * Mock 运行事件总线：在 Mock 处理器（创建/查询/取消/SSE）之间分发运行事件。
 * 仅存在于浏览器内存中，供 MSW Mock 的 SSE 处理器订阅。
 */
import type { SseEventName } from '@/api/types'

export interface MockRunEvent {
  /** run.log 使用日志 ID；其他事件使用运行内递增序号 */
  id: number
  event: SseEventName
  data: unknown
}

type Listener = (event: MockRunEvent) => void

const listeners = new Map<number, Set<Listener>>()

export function subscribeRunEvents(runId: number, listener: Listener): () => void {
  let set = listeners.get(runId)
  if (!set) {
    set = new Set()
    listeners.set(runId, set)
  }
  set.add(listener)
  return () => {
    const current = listeners.get(runId)
    if (!current) return
    current.delete(listener)
    if (current.size === 0) listeners.delete(runId)
  }
}

export function publishRunEvents(runId: number, events: MockRunEvent[]): void {
  if (events.length === 0) return
  const set = listeners.get(runId)
  if (!set) return
  for (const event of events) {
    for (const listener of [...set]) {
      try {
        listener(event)
      } catch {
        // 单个订阅者异常不影响其他订阅者
      }
    }
  }
}
