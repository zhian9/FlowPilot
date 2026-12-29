import { CircleAlert, History, RefreshCw, Search } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'

import {
  RUN_STATUSES,
  getErrorMessage,
  isRequestCanceled,
  runsApi,
  workflowsApi,
  type RunStatus,
  type RunSummaryPage,
  type WorkflowSummary,
} from '@/api'
import { EmptyState } from '@/components/common/EmptyState'
import { PageHeader } from '@/components/common/PageHeader'
import { Pagination } from '@/components/common/Pagination'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import { formatDateTime, formatDuration } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  RUN_MODE_LABEL,
  RUN_STATUS_LABEL,
  RunStatusBadge,
  TRIGGER_SOURCE_LABEL,
} from './status'

const PAGE_SIZE = 20

function RunsTableSkeleton() {
  return (
    <div className="overflow-hidden rounded-lg border bg-card">
      <div className="h-10 border-b bg-muted/40" />
      {[0, 1, 2, 3].map((row) => (
        <div key={row} className="flex items-center gap-6 border-b px-4 py-4 last:border-b-0">
          <div className="h-4 w-16 animate-pulse rounded bg-muted" />
          <div className="h-4 w-36 animate-pulse rounded bg-muted" />
          <div className="h-4 w-20 animate-pulse rounded bg-muted" />
          <div className="h-4 w-16 animate-pulse rounded bg-muted" />
          <div className="ml-auto h-4 w-28 animate-pulse rounded bg-muted" />
        </div>
      ))}
    </div>
  )
}

/** 运行记录列表（/runs）：按工作流、状态、范围（全部可见 / 我触发的）筛选，分页。 */
export function RunsPage() {
  const [searchParams, setSearchParams] = useSearchParams()

  const workflowIdParam = Number(searchParams.get('workflowId') ?? '')
  const workflowId =
    Number.isInteger(workflowIdParam) && workflowIdParam > 0 ? workflowIdParam : undefined
  const statusParam = searchParams.get('status')
  const status: RunStatus | undefined =
    statusParam && (RUN_STATUSES as readonly string[]).includes(statusParam)
      ? (statusParam as RunStatus)
      : undefined
  const scope: 'all' | 'mine' = searchParams.get('scope') === 'mine' ? 'mine' : 'all'
  const parsedPage = Number(searchParams.get('page') ?? '1')
  const page = Number.isInteger(parsedPage) && parsedPage >= 1 ? parsedPage : 1
  const hasFilters = workflowId !== undefined || status !== undefined || scope === 'mine'

  const updateParams = useCallback(
    (patch: { workflowId?: number | null; status?: RunStatus | null; scope?: 'all' | 'mine'; page?: number }) => {
      const nextWorkflowId = patch.workflowId === undefined ? workflowId : patch.workflowId
      const nextStatus = patch.status === undefined ? status : patch.status
      const nextScope = patch.scope ?? scope
      const nextPage = patch.page ?? page
      const next = new URLSearchParams()
      if (nextWorkflowId) next.set('workflowId', String(nextWorkflowId))
      if (nextStatus) next.set('status', nextStatus)
      if (nextScope === 'mine') next.set('scope', 'mine')
      if (nextPage > 1) next.set('page', String(nextPage))
      setSearchParams(next, { replace: true })
    },
    [page, scope, setSearchParams, status, workflowId],
  )

  // 我的工作流下拉选项
  const [myWorkflows, setMyWorkflows] = useState<WorkflowSummary[]>([])
  useEffect(() => {
    const controller = new AbortController()
    workflowsApi
      .list({ pageSize: 100 }, controller.signal)
      .then((result) => {
        if (!controller.signal.aborted) setMyWorkflows(result.items)
      })
      .catch(() => {
        // 下拉选项加载失败不影响运行列表
      })
    return () => controller.abort()
  }, [])

  const [data, setData] = useState<RunSummaryPage | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [refreshTick, setRefreshTick] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    runsApi
      .list(
        {
          workflowId,
          status,
          scope,
          page,
          pageSize: PAGE_SIZE,
        },
        controller.signal,
      )
      .then((result) => {
        if (controller.signal.aborted) return
        setData(result)
        const totalPages = Math.max(1, Math.ceil(result.total / result.pageSize))
        if (result.page > totalPages) updateParams({ page: totalPages })
      })
      .catch((loadError) => {
        if (isRequestCanceled(loadError) || controller.signal.aborted) return
        setError(getErrorMessage(loadError, '加载运行记录失败'))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [page, refreshTick, scope, status, updateParams, workflowId])

  const refresh = () => setRefreshTick((tick) => tick + 1)

  const clearFilters = () => {
    setSearchParams(new URLSearchParams(), { replace: true })
  }

  const showEmpty = data !== null && data.items.length === 0 && !error

  return (
    <div>
      <PageHeader
        title="运行记录"
        description="查看调试与发布运行的执行状态、节点输入输出与日志。"
        actions={
          <Button type="button" variant="outline" onClick={refresh} disabled={loading}>
            <RefreshCw className={cn(loading && 'animate-spin')} />
            刷新
          </Button>
        }
      />

      <div className="mb-4 flex flex-wrap items-center gap-3">
        <div className="w-56">
          <Select
            aria-label="按工作流筛选"
            data-testid="runs-filter-workflow"
            value={workflowId ?? 0}
            onChange={(event) => {
              const value = Number(event.target.value)
              updateParams({ workflowId: value > 0 ? value : null, page: 1 })
            }}
          >
            <option value={0}>全部工作流</option>
            {workflowId !== undefined && !myWorkflows.some((w) => w.id === workflowId) ? (
              <option value={workflowId}>工作流 #{workflowId}</option>
            ) : null}
            {myWorkflows.map((workflow) => (
              <option key={workflow.id} value={workflow.id}>
                {workflow.name}
              </option>
            ))}
          </Select>
        </div>

        <div className="w-40">
          <Select
            aria-label="按状态筛选"
            data-testid="runs-filter-status"
            value={status ?? ''}
            onChange={(event) => {
              const value = event.target.value
              updateParams({ status: value ? (value as RunStatus) : null, page: 1 })
            }}
          >
            <option value="">全部状态</option>
            {RUN_STATUSES.map((item) => (
              <option key={item} value={item}>
                {RUN_STATUS_LABEL[item]}（{item}）
              </option>
            ))}
          </Select>
        </div>

        <div
          className="inline-flex rounded-md border bg-muted/30 p-0.5"
          role="group"
          aria-label="按触发范围筛选"
        >
          {(['all', 'mine'] as const).map((value) => {
            const active = scope === value
            return (
              <button
                key={value}
                type="button"
                aria-pressed={active}
                data-testid={`runs-scope-${value}`}
                onClick={() => updateParams({ scope: value, page: 1 })}
                className={cn(
                  'rounded px-3 py-1.5 text-sm transition-colors',
                  active
                    ? 'bg-background font-medium text-foreground shadow-sm'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {value === 'all' ? '全部可见' : '我触发的'}
              </button>
            )
          })}
        </div>

        {hasFilters ? (
          <Button type="button" variant="ghost" size="sm" onClick={clearFilters}>
            清除筛选
          </Button>
        ) : null}
      </div>

      {error ? (
        <div
          role="alert"
          className="flex flex-col items-center gap-3 rounded-lg border border-destructive/30 bg-destructive/5 px-6 py-12 text-center"
        >
          <CircleAlert className="h-6 w-6 text-destructive" />
          <div>
            <p className="text-sm font-medium">加载运行记录失败</p>
            <p className="mt-1 text-sm text-muted-foreground">{error}</p>
          </div>
          <Button type="button" variant="outline" onClick={refresh}>
            重试
          </Button>
        </div>
      ) : loading && data === null ? (
        <RunsTableSkeleton />
      ) : showEmpty ? (
        hasFilters ? (
          <EmptyState
            icon={Search}
            title="没有符合条件的运行记录"
            description="调整筛选条件，或清除筛选查看全部可见的运行。"
            action={
              <Button type="button" variant="outline" onClick={clearFilters}>
                清除筛选
              </Button>
            }
          />
        ) : (
          <EmptyState
            icon={History}
            title="还没有运行记录"
            description="在编辑器中调试运行工作流，或在「已发布」页运行已发布的工作流后，记录会出现在这里。"
          />
        )
      ) : data ? (
        <div className={cn('space-y-4', loading && 'opacity-60')}>
          <div className="overflow-x-auto rounded-lg border bg-card">
            <table className="w-full min-w-[920px] text-sm">
              <thead>
                <tr className="border-b bg-muted/40 text-left text-xs text-muted-foreground">
                  <th className="px-4 py-2.5 font-medium">运行 ID</th>
                  <th className="px-4 py-2.5 font-medium">工作流</th>
                  <th className="px-4 py-2.5 font-medium">运行模式</th>
                  <th className="px-4 py-2.5 font-medium">触发来源</th>
                  <th className="px-4 py-2.5 font-medium">状态</th>
                  <th className="px-4 py-2.5 font-medium">创建时间</th>
                  <th className="px-4 py-2.5 font-medium">耗时</th>
                  <th className="px-4 py-2.5 text-right font-medium">操作</th>
                </tr>
              </thead>
              <tbody>
                {data.items.map((run) => (
                  <tr key={run.id} className="border-b last:border-b-0 hover:bg-muted/20" data-testid={`run-row-${run.id}`}>
                    <td className="px-4 py-3 align-top">
                      <Link
                        to={`/runs/${run.id}`}
                        className="font-mono text-xs font-medium text-primary hover:underline"
                        data-testid={`run-link-${run.id}`}
                      >
                        #{run.id}
                      </Link>
                    </td>
                    <td className="max-w-[240px] px-4 py-3 align-top">
                      <p className="truncate font-medium" title={run.workflowName}>
                        {run.workflowName}
                      </p>
                      <p className="text-[11px] text-muted-foreground">工作流 #{run.workflowId}</p>
                    </td>
                    <td className="px-4 py-3 align-top text-xs">{RUN_MODE_LABEL[run.runMode]}</td>
                    <td className="px-4 py-3 align-top text-xs">{TRIGGER_SOURCE_LABEL[run.triggerSource]}</td>
                    <td className="px-4 py-3 align-top">
                      <RunStatusBadge status={run.status} />
                      {run.errorCode ? (
                        <p className="mt-1 max-w-[200px] truncate font-mono text-[11px] text-destructive" title={run.errorMessage ?? run.errorCode}>
                          {run.errorCode}
                        </p>
                      ) : null}
                    </td>
                    <td className="px-4 py-3 align-top text-xs tabular-nums text-muted-foreground">
                      {formatDateTime(run.createdAt)}
                    </td>
                    <td className="px-4 py-3 align-top text-xs tabular-nums text-muted-foreground">
                      {formatDuration(run.durationMs)}
                    </td>
                    <td className="px-4 py-3 align-top text-right">
                      <Button asChild variant="ghost" size="sm">
                        <Link to={`/runs/${run.id}`}>查看详情</Link>
                      </Button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <Pagination
            page={data.page}
            pageSize={data.pageSize}
            total={data.total}
            disabled={loading}
            onPageChange={(nextPage) => updateParams({ page: nextPage })}
          />
        </div>
      ) : null}
    </div>
  )
}
