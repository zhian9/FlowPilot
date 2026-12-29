import { CircleAlert, ClipboardCheck, RefreshCw } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'

import {
  approvalsApi,
  getErrorMessage,
  isRequestCanceled,
  type Approval,
  type ApprovalPage,
} from '@/api'
import { EmptyState } from '@/components/common/EmptyState'
import { PageHeader } from '@/components/common/PageHeader'
import { Pagination } from '@/components/common/Pagination'
import { Button } from '@/components/ui/button'
import { formatDateTime } from '@/lib/format'
import { cn } from '@/lib/utils'

import { ApprovalDecisionForm } from './ApprovalDecisionForm'
import { ApprovalStatusBadge } from './status'

const PAGE_SIZE = 20

type StatusFilter = 'pending' | 'all'

/** 「审批」页（/approvals）：当前用户的待审批（默认）/全部审批列表与通过/拒绝操作。 */
export function ApprovalsPage() {
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('pending')
  const [page, setPage] = useState(1)
  const [data, setData] = useState<ApprovalPage | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [refreshTick, setRefreshTick] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    approvalsApi
      .list({ status: statusFilter, page, pageSize: PAGE_SIZE }, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return
        setData(result)
        const totalPages = Math.max(1, Math.ceil(result.total / result.pageSize))
        if (result.page > totalPages) setPage(totalPages)
      })
      .catch((loadError) => {
        if (isRequestCanceled(loadError) || controller.signal.aborted) return
        setError(getErrorMessage(loadError, '加载审批列表失败'))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [page, refreshTick, statusFilter])

  const refresh = useCallback(() => setRefreshTick((tick) => tick + 1), [])

  const handleDecided = useCallback(
    (_approval: Approval) => {
      refresh()
    },
    [refresh],
  )

  const changeStatusFilter = (next: StatusFilter) => {
    if (next === statusFilter) return
    setStatusFilter(next)
    setPage(1)
  }

  return (
    <div>
      <PageHeader
        title="审批"
        description="查看并处理由你触发的工作流运行中的人工审批节点（通过 / 拒绝）。"
        actions={
          <Button type="button" variant="outline" onClick={refresh} disabled={loading}>
            <RefreshCw className={cn(loading && 'animate-spin')} />
            刷新
          </Button>
        }
      />

      <div className="mb-4 flex items-center gap-3">
        <div
          className="inline-flex rounded-md border bg-muted/30 p-0.5"
          role="group"
          aria-label="审批状态筛选"
        >
          {(['pending', 'all'] as const).map((value) => {
            const active = statusFilter === value
            return (
              <button
                key={value}
                type="button"
                aria-pressed={active}
                data-testid={`approvals-filter-${value}`}
                onClick={() => changeStatusFilter(value)}
                className={cn(
                  'rounded px-3 py-1.5 text-sm transition-colors',
                  active
                    ? 'bg-background font-medium text-foreground shadow-sm'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {value === 'pending' ? '待审批' : '全部'}
              </button>
            )
          })}
        </div>
      </div>

      {error ? (
        <div
          role="alert"
          className="flex flex-col items-center gap-3 rounded-lg border border-destructive/30 bg-destructive/5 px-6 py-12 text-center"
        >
          <CircleAlert className="h-6 w-6 text-destructive" />
          <div>
            <p className="text-sm font-medium">加载审批列表失败</p>
            <p className="mt-1 text-sm text-muted-foreground">{error}</p>
          </div>
          <Button type="button" variant="outline" onClick={refresh}>
            重试
          </Button>
        </div>
      ) : loading && data === null ? (
        <div className="space-y-2">
          {[0, 1, 2].map((row) => (
            <div key={row} className="h-24 animate-pulse rounded-lg border bg-muted/30" />
          ))}
        </div>
      ) : data && data.items.length === 0 ? (
        <EmptyState
          icon={ClipboardCheck}
          title={statusFilter === 'pending' ? '没有待审批事项' : '暂无审批记录'}
          description={
            statusFilter === 'pending'
              ? '当工作流运行到人工审批节点并等待你处理时，会出现在这里。'
              : '你触发的工作流运行中创建过的人工审批记录会显示在这里。'
          }
        />
      ) : data ? (
        <div className={cn('space-y-4', loading && 'opacity-60')}>
          <div className="space-y-3">
            {data.items.map((approval) => (
              <article
                key={approval.id}
                className="rounded-lg border bg-card p-4"
                data-testid={`approval-item-${approval.id}`}
                data-approval-id={approval.id}
                data-status={approval.status}
              >
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <h2
                        className="text-sm font-medium"
                        data-testid={`approval-title-${approval.id}`}
                      >
                        {approval.title || '人工审批'}
                      </h2>
                      <ApprovalStatusBadge status={approval.status} />
                    </div>
                    <p className="text-xs text-muted-foreground">
                      工作流：
                      <span className="text-foreground">{approval.workflowName}</span>
                      {' · '}
                      <Link
                        to={`/runs/${approval.runId}`}
                        className="font-mono text-primary hover:underline"
                        data-testid={`approval-run-link-${approval.id}`}
                      >
                        运行 #{approval.runId}
                      </Link>
                      {' · '}节点 <span className="font-mono">{approval.nodeId}</span>
                    </p>
                  </div>
                  <div className="text-right text-[11px] text-muted-foreground">
                    <p>创建时间：{formatDateTime(approval.createdAt)}</p>
                    {approval.decidedAt ? (
                      <p>处理时间：{formatDateTime(approval.decidedAt)}</p>
                    ) : null}
                  </div>
                </div>

                {approval.description ? (
                  <p
                    className="mt-2 whitespace-pre-wrap break-words rounded-md border bg-muted/20 px-3 py-2 text-xs"
                    data-testid={`approval-description-${approval.id}`}
                  >
                    {approval.description}
                  </p>
                ) : null}

                {approval.status === 'pending' ? (
                  <div className="mt-3 max-w-xl">
                    <ApprovalDecisionForm
                      approvalId={approval.id}
                      onDecided={handleDecided}
                      onStale={refresh}
                      testIdPrefix="approval"
                    />
                  </div>
                ) : (
                  <div className="mt-2 space-y-0.5 text-xs text-muted-foreground">
                    {approval.decisionComment ? (
                      <p data-testid={`approval-comment-${approval.id}`}>
                        审批意见：{approval.decisionComment}
                      </p>
                    ) : (
                      <p>无审批意见</p>
                    )}
                  </div>
                )}
              </article>
            ))}
          </div>
          <Pagination
            page={data.page}
            pageSize={data.pageSize}
            total={data.total}
            onPageChange={setPage}
            disabled={loading}
          />
        </div>
      ) : null}
    </div>
  )
}
