import { CircleAlert, Plus, RefreshCw, Search, Workflow, X } from 'lucide-react'
import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { toast } from 'sonner'

import {
  getErrorMessage,
  isRequestCanceled,
  workflowsApi,
  type WorkflowStatus,
  type WorkflowSummary,
} from '@/api'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { EmptyState } from '@/components/common/EmptyState'
import { PageHeader } from '@/components/common/PageHeader'
import { Pagination } from '@/components/common/Pagination'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

import { CreateWorkflowDialog } from './CreateWorkflowDialog'
import { WorkflowTable } from './WorkflowTable'

const PAGE_SIZE = 20

type StatusFilter = 'all' | WorkflowStatus

const STATUS_FILTERS: readonly { value: StatusFilter; label: string }[] = [
  { value: 'all', label: '全部' },
  { value: 'published', label: '已发布' },
  { value: 'draft', label: '草稿' },
]

function WorkflowTableSkeleton() {
  return (
    <div className="overflow-hidden rounded-lg border bg-card">
      <div className="h-10 border-b bg-muted/40" />
      {[0, 1, 2, 3].map((row) => (
        <div key={row} className="flex items-center gap-6 border-b px-4 py-4 last:border-b-0">
          <div className="h-4 w-40 animate-pulse rounded bg-muted" />
          <div className="h-4 w-16 animate-pulse rounded bg-muted" />
          <div className="h-4 w-12 animate-pulse rounded bg-muted" />
          <div className="h-4 w-28 animate-pulse rounded bg-muted" />
          <div className="ml-auto h-4 w-32 animate-pulse rounded bg-muted" />
        </div>
      ))}
    </div>
  )
}

/** 我的工作流列表：分页、关键字搜索、状态筛选、创建、复制、删除、进入编辑器。 */
export function WorkflowsPage() {
  const navigate = useNavigate()
  const [searchParams, setSearchParams] = useSearchParams()
  const searchInputRef = useRef<HTMLInputElement | null>(null)

  const keyword = (searchParams.get('keyword') ?? '').trim()
  const statusParam = searchParams.get('status')
  const status: StatusFilter =
    statusParam === 'draft' || statusParam === 'published' ? statusParam : 'all'
  const parsedPage = Number(searchParams.get('page') ?? '1')
  const page = Number.isInteger(parsedPage) && parsedPage >= 1 ? parsedPage : 1

  const hasFilters = keyword.length > 0 || status !== 'all'

  const [keywordInput, setKeywordInput] = useState(keyword)

  useEffect(() => {
    setKeywordInput(keyword)
  }, [keyword])

  const updateParams = useCallback(
    (patch: { keyword?: string; status?: StatusFilter; page?: number }) => {
      const nextKeyword = patch.keyword ?? keyword
      const nextStatus = patch.status ?? status
      const nextPage = patch.page ?? page
      const next = new URLSearchParams()
      if (nextKeyword) next.set('keyword', nextKeyword)
      if (nextStatus !== 'all') next.set('status', nextStatus)
      if (nextPage > 1) next.set('page', String(nextPage))
      setSearchParams(next, { replace: true })
    },
    [keyword, page, setSearchParams, status],
  )

  const [data, setData] = useState<{
    items: WorkflowSummary[]
    total: number
    page: number
    pageSize: number
  } | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [refreshTick, setRefreshTick] = useState(0)

  const [createOpen, setCreateOpen] = useState(false)
  const [duplicatingId, setDuplicatingId] = useState<number | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<WorkflowSummary | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState<string | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    workflowsApi
      .list(
        {
          keyword: keyword || undefined,
          status: status === 'all' ? undefined : status,
          page,
          pageSize: PAGE_SIZE,
        },
        controller.signal,
      )
      .then((result) => {
        if (controller.signal.aborted) return
        setData(result)
        // 当前页超出总页数（例如删除最后一条后）：退回到最后一页
        const totalPages = Math.max(1, Math.ceil(result.total / result.pageSize))
        if (result.page > totalPages) {
          updateParams({ page: totalPages })
        }
      })
      .catch((loadError) => {
        if (isRequestCanceled(loadError) || controller.signal.aborted) return
        setError(getErrorMessage(loadError, '加载工作流失败'))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [keyword, status, page, refreshTick, updateParams])

  const refresh = () => setRefreshTick((tick) => tick + 1)

  const handleSearchSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    updateParams({ keyword: keywordInput.trim(), page: 1 })
  }

  const handleClearFilters = () => {
    setKeywordInput('')
    updateParams({ keyword: '', status: 'all', page: 1 })
  }

  const handleDuplicate = async (workflow: WorkflowSummary) => {
    if (duplicatingId !== null) return
    setDuplicatingId(workflow.id)
    try {
      const copy = await workflowsApi.duplicate(workflow.id)
      toast.success(`已创建副本「${copy.name}」`)
      refresh()
    } catch (duplicateError) {
      toast.error(getErrorMessage(duplicateError, '复制工作流失败'))
    } finally {
      setDuplicatingId(null)
    }
  }

  const handleConfirmDelete = async () => {
    if (!deleteTarget || deleting) return
    setDeleting(true)
    setDeleteError(null)
    try {
      await workflowsApi.remove(deleteTarget.id)
      toast.success(`已删除工作流「${deleteTarget.name}」`)
      setDeleteTarget(null)
      refresh()
    } catch (removeError) {
      setDeleteError(getErrorMessage(removeError, '删除工作流失败，请稍后重试'))
    } finally {
      setDeleting(false)
    }
  }

  const showEmpty = data !== null && data.items.length === 0 && !error

  return (
    <div>
      <PageHeader
        title="工作流"
        description="创建、编排、校验并发布你的 AI 工作流。"
        actions={
          <>
            <Button
              type="button"
              variant="outline"
              onClick={refresh}
              disabled={loading}
              title="刷新列表"
            >
              <RefreshCw className={cn(loading && 'animate-spin')} />
              刷新
            </Button>
            <Button type="button" onClick={() => setCreateOpen(true)} data-testid="create-workflow">
              <Plus />
              创建工作流
            </Button>
          </>
        }
      />

      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <form className="flex items-center gap-2" onSubmit={handleSearchSubmit} role="search">
          <div className="relative">
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              ref={searchInputRef}
              value={keywordInput}
              onChange={(event) => setKeywordInput(event.target.value)}
              placeholder="按名称搜索"
              className="w-64 pl-8 pr-8"
              maxLength={100}
              aria-label="按名称搜索工作流"
              data-testid="workflow-search-input"
            />
            {keywordInput ? (
              <button
                type="button"
                aria-label="清空搜索"
                className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:text-foreground"
                onClick={() => {
                  setKeywordInput('')
                  if (keyword) updateParams({ keyword: '', page: 1 })
                }}
              >
                <X className="h-3.5 w-3.5" />
              </button>
            ) : null}
          </div>
          <Button type="submit" variant="outline" data-testid="workflow-search-submit">
            搜索
          </Button>
        </form>

        <div
          className="inline-flex rounded-md border bg-muted/30 p-0.5"
          role="group"
          aria-label="按状态筛选工作流"
        >
          {STATUS_FILTERS.map((filter) => {
            const active = filter.value === status
            return (
              <button
                key={filter.value}
                type="button"
                aria-pressed={active}
                onClick={() => updateParams({ status: filter.value, page: 1 })}
                data-testid={`workflow-status-${filter.value}`}
                className={cn(
                  'rounded px-3 py-1.5 text-sm transition-colors',
                  active
                    ? 'bg-background font-medium text-foreground shadow-sm'
                    : 'text-muted-foreground hover:text-foreground',
                )}
              >
                {filter.label}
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
            <p className="text-sm font-medium">加载工作流失败</p>
            <p className="mt-1 text-sm text-muted-foreground">{error}</p>
          </div>
          <Button type="button" variant="outline" onClick={refresh}>
            重试
          </Button>
        </div>
      ) : loading && data === null ? (
        <WorkflowTableSkeleton />
      ) : showEmpty ? (
        hasFilters ? (
          <EmptyState
            icon={Search}
            title="没有符合条件的工作流"
            description="换个关键字，或清除筛选条件后再试。"
            action={
              <Button type="button" variant="outline" onClick={handleClearFilters}>
                清除筛选
              </Button>
            }
          />
        ) : (
          <EmptyState
            icon={Workflow}
            title="还没有工作流"
            description="创建一个工作流，用可视化画布编排 LLM、条件判断、HTTP 请求与知识库检索节点。"
            action={
              <Button type="button" onClick={() => setCreateOpen(true)}>
                <Plus />
                创建工作流
              </Button>
            }
          />
        )
      ) : data ? (
        <div className={cn('space-y-4', loading && 'opacity-60')}>
          <WorkflowTable
            items={data.items}
            duplicatingId={duplicatingId}
            disabled={loading}
            onDuplicate={(workflow) => void handleDuplicate(workflow)}
            onDelete={(workflow) => {
              setDeleteError(null)
              setDeleteTarget(workflow)
            }}
          />
          <Pagination
            page={data.page}
            pageSize={data.pageSize}
            total={data.total}
            disabled={loading}
            onPageChange={(nextPage) => updateParams({ page: nextPage })}
          />
        </div>
      ) : null}

      <CreateWorkflowDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={(workflow) => {
          setCreateOpen(false)
          toast.success(`已创建工作流「${workflow.name}」`)
          navigate(`/workflows/${workflow.id}/edit`)
        }}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(next) => {
          if (!next) {
            setDeleteTarget(null)
            setDeleteError(null)
          }
        }}
        title="删除工作流"
        description={
          deleteTarget
            ? `确定删除工作流「${deleteTarget.name}」吗？删除后将从列表与已发布页移除，已有运行记录仍可查询。`
            : ''
        }
        confirmLabel="删除"
        destructive
        loading={deleting}
        error={deleteError}
        onConfirm={() => void handleConfirmDelete()}
        confirmTestId="delete-workflow-confirm"
      />
    </div>
  )
}
