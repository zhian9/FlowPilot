/**
 * 文档处理状态轮询 Hook：
 * - 对 pending / processing 的文档按 1s 间隔轮询 GET /documents/{id}；
 * - 连续 5 次无状态变化放宽到 2s，再连续 5 次上限 3s；
 * - 进入 ready / failed、单文档轮询超过 5 分钟、文档不再需要轮询或组件卸载时停止；
 * - 卸载时清理全部定时器并中止在途请求。
 */
import { useEffect, useRef } from 'react'

import { ERROR_CODES, documentsApi, isApiError, isRequestCanceled, type Document } from '@/api'

import {
  computePollDelay,
  documentSignature,
  isDocumentTerminal,
  isPollTimedOut,
} from './utils'

export interface UseDocumentPollingOptions {
  /** 每次轮询拿到最新文档时回调（调用方据此更新列表） */
  onDocument: (doc: Document) => void
  /** 单文档轮询超过 5 分钟仍未到终态时回调（每个文档一次） */
  onTimeout?: (documentId: number) => void
}

interface PollState {
  timer: number | null
  controller: AbortController | null
  unchanged: number
  lastSignature: string
  startedAt: number
  stopped: boolean
}

export function useDocumentPolling(
  documentIds: number[],
  options: UseDocumentPollingOptions,
): void {
  const onDocumentRef = useRef(options.onDocument)
  const onTimeoutRef = useRef(options.onTimeout)
  onDocumentRef.current = options.onDocument
  onTimeoutRef.current = options.onTimeout

  const statesRef = useRef<Map<number, PollState>>(new Map())
  const idsKey = documentIds.join(',')

  useEffect(() => {
    const states = statesRef.current

    const stop = (id: number) => {
      const state = states.get(id)
      if (!state) return
      state.stopped = true
      if (state.timer !== null) {
        window.clearTimeout(state.timer)
        state.timer = null
      }
      state.controller?.abort()
      state.controller = null
      states.delete(id)
    }

    const schedule = (id: number, state: PollState, delay: number) => {
      if (state.stopped) return
      state.timer = window.setTimeout(() => {
        state.timer = null
        void pollOnce(id)
      }, delay)
    }

    const pollOnce = async (id: number): Promise<void> => {
      const state = states.get(id)
      if (!state || state.stopped) return

      state.controller?.abort()
      const controller = new AbortController()
      state.controller = controller

      try {
        const doc = await documentsApi.get(id, controller.signal)
        if (state.stopped || controller.signal.aborted) return
        onDocumentRef.current(doc)

        if (isDocumentTerminal(doc.status)) {
          stop(id)
          return
        }

        const signature = documentSignature(doc)
        if (signature === state.lastSignature) {
          state.unchanged += 1
        } else {
          state.unchanged = 0
          state.lastSignature = signature
        }

        if (isPollTimedOut(state.startedAt)) {
          stop(id)
          onTimeoutRef.current?.(id)
          return
        }
        schedule(id, state, computePollDelay(state.unchanged))
      } catch (error) {
        if (state.stopped || controller.signal.aborted || isRequestCanceled(error)) return
        if (
          isApiError(error) &&
          (error.code === ERROR_CODES.NOT_FOUND ||
            error.code === ERROR_CODES.UNAUTHENTICATED ||
            error.code === ERROR_CODES.TOKEN_EXPIRED ||
            error.code === ERROR_CODES.FORBIDDEN)
        ) {
          stop(id)
          return
        }
        state.unchanged += 1
        if (isPollTimedOut(state.startedAt)) {
          stop(id)
          onTimeoutRef.current?.(id)
          return
        }
        schedule(id, state, computePollDelay(state.unchanged))
      }
    }

    // 为新的文档 ID 启动轮询
    for (const id of documentIds) {
      if (states.has(id)) continue
      const state: PollState = {
        timer: null,
        controller: null,
        unchanged: 0,
        lastSignature: '',
        startedAt: Date.now(),
        stopped: false,
      }
      states.set(id, state)
      schedule(id, state, computePollDelay(0))
    }

    // 不再需要轮询的文档：停止并清理
    const wanted = new Set(documentIds)
    for (const id of [...states.keys()]) {
      if (!wanted.has(id)) stop(id)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [idsKey])

  // 卸载时清理全部定时器并中止请求
  useEffect(() => {
    const states = statesRef.current
    return () => {
      for (const state of states.values()) {
        state.stopped = true
        if (state.timer !== null) window.clearTimeout(state.timer)
        state.controller?.abort()
      }
      states.clear()
    }
  }, [])
}
