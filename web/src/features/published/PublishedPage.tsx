import { CircleAlert, Search, Send } from 'lucide-react'
import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router-dom'

import {
  getErrorMessage,
  isRequestCanceled,
  publishedWorkflowsApi,
  type PublishedWorkflowPage,
} from '@/api'
import { EmptyState } from '@/components/common/EmptyState'
import { PageHeader } from '@/components/common/PageHeader'
import { Pagination } from '@/components/common/Pagination'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { formatDateTime } from '@/lib/format'
import { cn } from '@/lib/utils'

const PAGE_SIZE = 20

function PublishedSkeleton() {
  return (
    <div className="space-y-3">
      {[0, 1, 2].map((row) => (
        <div key={row} className="rounded-lg border bg-card p-4">
          <div className="h-4 w-40 animate-pulse rounded bg-muted" />
          <div className="mt-2 h-3 w-2/3 animate-pulse rounded bg-muted" />
          <div className="mt-3 h-3 w-1/2 animate-pulse rounded bg-muted" />
        </div>
      ))}
    </div>
  )
}

/** 已发布工作流列表（/published）：跨用户浏览，关键字搜索、分页。 */
export function PublishedPage() {
  const [searchParams, setSearchParams] = useSearchParams()
  const keyword = (searchParams.get('keyword') ?? '').trim()
  const parsedPage = Number(searchParams.get('page') ?? '1')
  const page = Number.isInteger(parsedPage) && parsedPage >= 1 ? parsedPage : 1

  const [keywordInput, setKeywordInput] = useState(keyword)
  useEffect(() => {
    setKeywordInput(keyword)
  }, [keyword])

  const updateParams = useCallback(
    (patch: { keyword?: string; page?: number }) => {
      const nextKeyword = patch.keyword ?? keyword
      const nextPage = patch.page ?? page
      const next = new URLSearchParams()
      if (nextKeyword) next.set('keyword', nextKeyword)
      if (nextPage > 1) next.set('page', String(nextPage))
      setSearchParams(next, { replace: true })
    },
    [keyword, page, setSearchParams],
  )

  const [data, setData] = useState<PublishedWorkflowPage | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [refreshTick, setRefreshTick] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    publishedWorkflowsApi
      .list({ keyword: keyword || undefined, page, pageSize: PAGE_SIZE }, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return
        setData(result)
        const totalPages = Math.max(1, Math.ceil(result.total / result.pageSize))
        if (result.page > totalPages) updateParams({ page: totalPages })
      })
      .catch((loadError) => {
        if (isRequestCanceled(loadError) || controller.signal.aborted) return
        setError(getErrorMessage(loadError, '加载已发布工作流失败'))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [keyword, page, refreshTick, updateParams])

  const refresh = () => setRefreshTick((tick) => tick + 1)

  const handleSearch = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    updateParams({ keyword: keywordInput.trim(), page: 1 })
  }

  const clearKeyword = () => {
    setKeywordInput('')
    updateParams({ keyword: '', page: 1 })
  }

  const showEmpty = data !== null && data.items.length === 0 && !error

  return (
    <div>
      <PageHeader
        title="已发布工作流"
        description="浏览全站已发布的工作流，填写运行参数后直接运行并查看结果。"
      />

      <form className="mb-4 flex items-center gap-2" onSubmit={handleSearch} role="search">
        <div className="relative">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            value={keywordInput}
            onChange={(event) => setKeywordInput(event.target.value)}
            placeholder="按名称或描述搜索"
            className="w-72 pl-8"
            maxLength={100}
            aria-label="搜索已发布工作流"
            data-testid="published-search-input"
          />
        </div>
        <Button type="submit" variant="outline" data-testid="published-search-submit">
          搜索
        </Button>
        {keyword ? (
          <Button type="button" variant="ghost" size="sm" onClick={clearKeyword}>
            清除搜索
          </Button>
        ) : null}
      </form>

      {error ? (
        <div
          role="alert"
          className="flex flex-col items-center gap-3 rounded-lg border border-destructive/30 bg-destructive/5 px-6 py-12 text-center"
        >
          <CircleAlert className="h-6 w-6 text-destructive" />
          <div>
            <p className="text-sm font-medium">加载已发布工作流失败</p>
            <p className="mt-1 text-sm text-muted-foreground">{error}</p>
          </div>
          <Button type="button" variant="outline" onClick={refresh}>
            重试
          </Button>
        </div>
      ) : loading && data === null ? (
        <PublishedSkeleton />
      ) : showEmpty ? (
        keyword ? (
          <EmptyState
            icon={Search}
            title="没有找到匹配的已发布工作流"
            description="换个关键字，或清除搜索查看全部已发布工作流。"
            action={
              <Button type="button" variant="outline" onClick={clearKeyword}>
                清除搜索
              </Button>
            }
          />
        ) : (
          <EmptyState
            icon={Send}
            title="还没有已发布的工作流"
            description="在编辑器中完成编排并通过校验后点击「发布」，工作流会出现在这里供所有人运行。"
          />
        )
      ) : data ? (
        <div className={cn('space-y-3', loading && 'opacity-60')}>
          <ul className="space-y-3">
            {data.items.map((workflow) => (
              <li
                key={workflow.id}
                className="rounded-lg border bg-card p-4 transition-colors hover:border-primary/40"
                data-testid={`published-card-${workflow.id}`}
              >
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <Link
                        to={`/published/${workflow.id}`}
                        className="text-base font-medium text-foreground hover:text-primary hover:underline"
                      >
                        {workflow.name}
                      </Link>
                      <Badge variant="success">v{workflow.publishedVersion}</Badge>
                    </div>
                    <p className="mt-1 line-clamp-2 text-sm text-muted-foreground">
                      {workflow.description || '暂无描述'}
                    </p>
                    <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                      <span>作者：{workflow.ownerNickname}</span>
                      <span>发布于 {formatDateTime(workflow.publishedAt)}</span>
                      <span>{workflow.inputs.length} 个输入参数</span>
                    </div>
                  </div>
                  <Button asChild size="sm">
                    <Link to={`/published/${workflow.id}`} data-testid={`published-open-${workflow.id}`}>
                      查看并运行
                    </Link>
                  </Button>
                </div>
              </li>
            ))}
          </ul>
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
