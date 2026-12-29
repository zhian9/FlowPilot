/**
 * 运行内人工审批轮询 Hook：
 * - 仅当运行非终态且当前用户是运行触发者时，每 1 秒轮询 GET /approvals?runId=（status=pending）；
 * - 运行进入终态、切换运行或组件卸载时停止轮询并中止请求；
 * - 只保留匹配 human_approval 节点（按 nodeId）的 pending 审批用于展示操作卡片。
 */
import { useCallback, useEffect, useState } from 'react'

import {
  approvalsApi,
  getErrorMessage,
  isRequestCanceled,
  type Approval,
  type RunDetail,
} from '@/api'
import { useAuthStore } from '@/stores/auth'

import { isTerminalRunStatus } from './useRunStream'

export const APPROVAL_POLL_INTERVAL_MS = 1000

/** 是否应轮询该运行的审批：运行非终态且当前用户是触发者。 */
export function shouldPollRunApprovals(
  runId: number | null,
  run: RunDetail | null,
  currentUserId: number | null,
): boolean {
  if (runId === null || run === null || currentUserId === null) return false
  if (run.id !== runId) return false
  if (isTerminalRunStatus(run.status)) return false
  return run.triggeredBy === currentUserId
}

/** 过滤出匹配 human_approval 节点的 pending 审批（按 nodeId）。 */
export function filterPendingApprovalsForRun(
  approvals: readonly Approval[],
  run: RunDetail | null,
): Approval[] {
  if (!run) return []
  const approvalNodeIds = new Set(
    run.nodeRuns
      .filter((nodeRun) => nodeRun.nodeType === 'human_approval')
      .map((nodeRun) => nodeRun.nodeId),
  )
  return approvals.filter(
    (approval) => approval.status === 'pending' && approvalNodeIds.has(approval.nodeId),
  )
}

export interface RunApprovalsState {
  /** 当前运行待处理的 approval（已匹配 human_approval 节点） */
  approvals: Approval[]
  loading: boolean
  error: string | null
  /** 立即重新拉取并重启轮询 */
  refresh: () => void
}

export function useRunApprovals(run: RunDetail | null, runId: number | null): RunApprovalsState {
  const currentUserId = useAuthStore((state) => state.user?.id ?? null)
  const [items, setItems] = useState<Approval[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [refreshTick, setRefreshTick] = useState(0)

  const active = shouldPollRunApprovals(runId, run, currentUserId)
  const refresh = useCallback(() => setRefreshTick((tick) => tick + 1), [])

  useEffect(() => {
    if (!active || runId === null) {
      setItems([])
      setLoading(false)
      setError(null)
      return
    }

    let disposed = false
    const controller = new AbortController()
    let timer: number | undefined

    const poll = async (initial: boolean) => {
      if (disposed) return
      if (initial) setLoading(true)
      try {
        const page = await approvalsApi.list(
          { runId, status: 'pending', page: 1, pageSize: 100 },
          controller.signal,
        )
        if (disposed) return
        setItems(page.items)
        setError(null)
      } catch (pollError) {
        if (disposed || isRequestCanceled(pollError) || controller.signal.aborted) return
        setError(getErrorMessage(pollError, '加载审批状态失败'))
      } finally {
        if (!disposed && initial) setLoading(false)
      }
    }

    void poll(true)
    timer = window.setInterval(() => void poll(false), APPROVAL_POLL_INTERVAL_MS)

    return () => {
      disposed = true
      controller.abort()
      if (timer !== undefined) window.clearInterval(timer)
    }
  }, [active, refreshTick, runId])

  return {
    approvals: active ? filterPendingApprovalsForRun(items, run) : [],
    loading,
    error,
    refresh,
  }
}
