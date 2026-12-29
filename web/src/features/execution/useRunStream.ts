/**
 * 运行实时状态 Hook（Web）：
 * 1. 首选 SSE：fetch GET /runs/{id}/events（带 Authorization）→ parseSseStream 逐事件更新；
 * 2. SSE 断线重连一次（重新以 run.snapshot 校准）；
 * 3. SSE 不可用 / 两次失败后自动降级为 1 秒轮询 GET /runs/{id}；
 * 4. 终态（succeeded/failed/canceled/timed_out）后拉取权威详情与剩余日志，关闭流；
 * 5. runId 变化、组件卸载或运行结束时 AbortController.abort()。
 */
import { useEffect, useState } from 'react'

import {
  ERROR_CODES,
  fetchRunEventStream,
  getErrorMessage,
  isApiError,
  isRequestCanceled,
  parseSseStream,
  runsApi,
  type NodeFinishedEvent,
  type NodeRun,
  type NodeStartedEvent,
  type RunDetail,
  type RunFinishedEvent,
  type RunLog,
  type RunSnapshotEvent,
  type RunStartedEvent,
  type RunStatus,
} from '@/api'

export type RunConnectionState = 'idle' | 'connecting' | 'sse' | 'polling' | 'closed' | 'failed'

export interface RunStreamState {
  run: RunDetail | null
  logs: RunLog[]
  connection: RunConnectionState
  error: string | null
}

const INITIAL_STATE: RunStreamState = {
  run: null,
  logs: [],
  connection: 'idle',
  error: null,
}

interface TaggedStreamState extends RunStreamState {
  /** 该状态所属的 runId；切换 runId 的首次渲染不会返回上一个运行的旧状态 */
  forRunId: number | null
}

export function isTerminalRunStatus(status: RunStatus | null | undefined): boolean {
  return (
    status === 'succeeded' ||
    status === 'failed' ||
    status === 'canceled' ||
    status === 'timed_out'
  )
}

function isAbortLike(error: unknown): boolean {
  return isRequestCanceled(error) || (error as { name?: string } | null)?.name === 'AbortError'
}

function sleep(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    if (signal.aborted) {
      resolve()
      return
    }
    const onAbort = () => {
      window.clearTimeout(timer)
      resolve()
    }
    const timer = window.setTimeout(() => {
      signal.removeEventListener('abort', onAbort)
      resolve()
    }, ms)
    signal.addEventListener('abort', onAbort, { once: true })
  })
}

function upsertNodeRun(
  run: RunDetail,
  nodeId: string,
  create: () => NodeRun,
  update: (existing: NodeRun) => NodeRun,
): RunDetail {
  const index = run.nodeRuns.findIndex((item) => item.nodeId === nodeId)
  if (index === -1) {
    return { ...run, nodeRuns: [...run.nodeRuns, create()] }
  }
  const next = run.nodeRuns.slice()
  next[index] = update(run.nodeRuns[index] as NodeRun)
  return { ...run, nodeRuns: next }
}

export function useRunStream(runId: number | null, reloadToken = 0): RunStreamState {
  const [state, setState] = useState<TaggedStreamState>({ ...INITIAL_STATE, forRunId: null })

  useEffect(() => {
    if (runId === null) {
      setState({ ...INITIAL_STATE, forRunId: null })
      return
    }

    let disposed = false
    let finalized = false
    const controller = new AbortController()
    const seenLogIds = new Set<number>()
    let lastLogId = 0

    const patch = (updater: (prev: RunStreamState) => RunStreamState) => {
      if (!disposed) setState((prev) => ({ ...updater(prev), forRunId: runId }))
    }

    patch(() => ({ run: null, logs: [], connection: 'connecting', error: null }))

    const appendLogs = (items: RunLog[]) => {
      const fresh = items.filter((log) => !seenLogIds.has(log.id))
      if (fresh.length === 0) return
      for (const log of fresh) {
        seenLogIds.add(log.id)
        if (log.id > lastLogId) lastLogId = log.id
      }
      patch((prev) => ({
        ...prev,
        logs: [...prev.logs, ...fresh].sort((a, b) => a.id - b.id),
      }))
    }

    const syncLogs = async (signal: AbortSignal): Promise<void> => {
      for (let page = 0; page < 50; page += 1) {
        const result = await runsApi.getLogs(runId, { afterId: lastLogId, limit: 500 }, signal)
        appendLogs(result.items)
        if (!result.hasMore || result.items.length === 0) break
      }
    }

    const applySnapshot = (snapshot: RunSnapshotEvent) => {
      patch((prev) => ({ ...prev, run: snapshot }))
    }

    const applyRunStarted = (event: RunStartedEvent) => {
      patch((prev) =>
        prev.run
          ? { ...prev, run: { ...prev.run, status: 'running', startedAt: event.startedAt } }
          : prev,
      )
    }

    const applyNodeStarted = (event: NodeStartedEvent) => {
      patch((prev) => {
        if (!prev.run) return prev
        const run = upsertNodeRun(
          prev.run,
          event.nodeId,
          () => ({
            id: 0,
            nodeId: event.nodeId,
            nodeType: event.nodeType,
            nodeName: event.nodeName,
            status: 'running',
            attempt: event.attempt,
            outputTruncated: false,
            startedAt: event.at,
          }),
          (existing) => ({
            ...existing,
            status: 'running',
            attempt: event.attempt,
            startedAt: existing.startedAt ?? event.at,
            finishedAt: null,
            errorCode: null,
            errorMessage: null,
          }),
        )
        return { ...prev, run }
      })
    }

    const applyNodeFinished = (event: NodeFinishedEvent) => {
      patch((prev) => {
        if (!prev.run) return prev
        const run = upsertNodeRun(
          prev.run,
          event.nodeId,
          () => ({
            id: 0,
            nodeId: event.nodeId,
            nodeType: event.nodeType,
            nodeName: event.nodeName,
            status: event.status,
            attempt: event.attempt,
            outputTruncated: false,
            startedAt: null,
            finishedAt: event.at,
            durationMs: event.durationMs,
            errorCode: event.errorCode ?? null,
            errorMessage: event.errorMessage ?? null,
          }),
          (existing) => ({
            ...existing,
            status: event.status,
            attempt: event.attempt,
            durationMs: event.durationMs,
            errorCode: event.errorCode ?? null,
            errorMessage: event.errorMessage ?? null,
            finishedAt: event.at,
          }),
        )
        return { ...prev, run }
      })
    }

    const applyRunFinished = (event: RunFinishedEvent) => {
      patch((prev) => {
        if (!prev.run) return prev
        return {
          ...prev,
          run: {
            ...prev.run,
            status: event.status,
            errorCode: event.errorCode,
            errorMessage: event.errorMessage,
            durationMs: event.durationMs,
            finishedAt: event.finishedAt,
            ...(event.output !== undefined ? { output: event.output } : {}),
          },
        }
      })
    }

    const finalize = async (knownDetail?: RunDetail): Promise<void> => {
      if (finalized || disposed) return
      finalized = true
      try {
        const detail = knownDetail ?? (await runsApi.get(runId, controller.signal))
        try {
          await syncLogs(controller.signal)
        } catch {
          // 日志补齐失败不影响运行终态展示
        }
        if (disposed) return
        patch((prev) => ({ ...prev, run: detail, connection: 'closed', error: null }))
      } catch (error) {
        if (disposed || isAbortLike(error)) return
        // 拉取终态详情失败：保留已由事件累积的状态
        patch((prev) => ({ ...prev, connection: 'closed' }))
      } finally {
        controller.abort()
      }
    }

    const consumeSse = async (): Promise<'finished' | 'retry' | 'failed' | 'aborted'> => {
      let response: Response
      try {
        response = await fetchRunEventStream(runId, controller.signal)
      } catch (error) {
        if (disposed || isAbortLike(error)) return 'aborted'
        return 'failed'
      }
      if (disposed || finalized) {
        void response.body?.cancel().catch(() => undefined)
        return 'aborted'
      }
      if (!response.body) return 'failed'

      patch((prev) => ({ ...prev, connection: 'sse', error: null }))

      try {
        for await (const message of parseSseStream(response.body)) {
          if (disposed || finalized) break
          const eventName = message.event
          if (!eventName) continue

          let data: unknown
          try {
            data = JSON.parse(message.data)
          } catch {
            continue
          }

          switch (eventName) {
            case 'run.snapshot': {
              const snapshot = data as RunSnapshotEvent
              applySnapshot(snapshot)
              if (isTerminalRunStatus(snapshot.status)) {
                await finalize(snapshot)
                return 'finished'
              }
              break
            }
            case 'run.started':
              applyRunStarted(data as RunStartedEvent)
              break
            case 'node.started':
              applyNodeStarted(data as NodeStartedEvent)
              break
            case 'node.finished':
              applyNodeFinished(data as NodeFinishedEvent)
              break
            case 'run.log':
              appendLogs([data as RunLog])
              break
            case 'run.finished':
              applyRunFinished(data as RunFinishedEvent)
              await finalize()
              return 'finished'
            default:
              break
          }
        }
      } catch (error) {
        if (disposed || finalized || isAbortLike(error)) return 'aborted'
        return 'retry'
      }
      return finalized ? 'finished' : 'retry'
    }

    const poll = async (): Promise<void> => {
      if (disposed || finalized) return
      patch((prev) => ({ ...prev, connection: 'polling' }))
      while (!disposed && !finalized) {
        try {
          const detail = await runsApi.get(runId, controller.signal)
          if (disposed || finalized) return
          patch((prev) => ({ ...prev, run: detail, error: null }))
          try {
            await syncLogs(controller.signal)
          } catch (error) {
            if (disposed || finalized || isAbortLike(error)) return
          }
          if (isTerminalRunStatus(detail.status)) {
            await finalize(detail)
            return
          }
        } catch (error) {
          if (disposed || finalized || isAbortLike(error)) return
          if (
            isApiError(error) &&
            (error.code === ERROR_CODES.NOT_FOUND ||
              error.code === ERROR_CODES.FORBIDDEN ||
              error.code === ERROR_CODES.UNAUTHENTICATED ||
              error.code === ERROR_CODES.TOKEN_EXPIRED)
          ) {
            patch((prev) => ({ ...prev, connection: 'failed', error: error.message }))
            return
          }
          patch((prev) => ({
            ...prev,
            error: getErrorMessage(error, '获取运行状态失败，正在重试…'),
          }))
        }
        await sleep(1000, controller.signal)
      }
    }

    const connect = async () => {
      // SSE：首次连接 + 断线重连一次
      for (let attempt = 0; attempt < 2 && !disposed && !finalized; attempt += 1) {
        const result = await consumeSse()
        if (result === 'finished' || result === 'aborted' || disposed || finalized) return
        if (result === 'failed') break
        await sleep(500, controller.signal)
      }
      // 降级为 1 秒轮询
      if (!disposed && !finalized) {
        await poll()
      }
    }

    void connect()

    return () => {
      disposed = true
      controller.abort()
    }
  }, [runId, reloadToken])

  return state.forRunId === runId ? state : INITIAL_STATE
}
