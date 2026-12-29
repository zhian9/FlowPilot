import { CircleAlert, FileClock, History, Loader2 } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'

import {
  getErrorMessage,
  isRequestCanceled,
  workflowsApi,
  type WorkflowVersionDetail,
  type WorkflowVersionSummary,
} from '@/api'
import { EmptyState } from '@/components/common/EmptyState'
import { Badge } from '@/components/ui/badge'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { JsonView } from '@/features/execution/JsonView'
import { formatDateTime } from '@/lib/format'
import { cn } from '@/lib/utils'

interface VersionHistoryDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  workflowId: number
  /** 当前线上版本号（标注「当前线上」）；未发布时为 null */
  currentVersion: number | null
}

/**
 * 版本历史对话框（只读）：
 * - 左侧：GET /workflows/{id}/versions（按 version 倒序）；标注当前线上版本；
 * - 右侧：GET /workflows/{id}/versions/{version}，展示版本元信息与定义 JSON（不做编辑）。
 */
export function VersionHistoryDialog({
  open,
  onOpenChange,
  workflowId,
  currentVersion,
}: VersionHistoryDialogProps) {
  const [versions, setVersions] = useState<WorkflowVersionSummary[] | null>(null)
  const [listError, setListError] = useState<string | null>(null)
  const [listTick, setListTick] = useState(0)

  const [selectedVersion, setSelectedVersion] = useState<number | null>(null)
  const [detail, setDetail] = useState<WorkflowVersionDetail | null>(null)
  const [detailLoading, setDetailLoading] = useState(false)
  const [detailError, setDetailError] = useState<string | null>(null)
  const [detailTick, setDetailTick] = useState(0)

  // 打开时重置并加载版本列表
  useEffect(() => {
    if (!open) return
    const controller = new AbortController()
    setVersions(null)
    setListError(null)
    setSelectedVersion(null)
    setDetail(null)
    setDetailError(null)
    workflowsApi
      .listVersions(workflowId, controller.signal)
      .then((items) => {
        if (controller.signal.aborted) return
        setVersions(items)
        // 默认选中最新版本
        const latest = items[0]
        if (latest) setSelectedVersion(latest.version)
      })
      .catch((error) => {
        if (isRequestCanceled(error) || controller.signal.aborted) return
        setListError(getErrorMessage(error, '加载版本历史失败'))
      })
    return () => controller.abort()
  }, [listTick, open, workflowId])

  // 选中版本后加载只读详情
  useEffect(() => {
    if (!open || selectedVersion === null) return
    const controller = new AbortController()
    setDetail(null)
    setDetailError(null)
    setDetailLoading(true)
    workflowsApi
      .getVersion(workflowId, selectedVersion)
      .then((result) => {
        if (!controller.signal.aborted) setDetail(result)
      })
      .catch((error) => {
        if (isRequestCanceled(error) || controller.signal.aborted) return
        setDetailError(getErrorMessage(error, '加载版本详情失败'))
      })
      .finally(() => {
        if (!controller.signal.aborted) setDetailLoading(false)
      })
    return () => controller.abort()
  }, [detailTick, open, selectedVersion, workflowId])

  const retryList = useCallback(() => setListTick((tick) => tick + 1), [])
  const retryDetail = useCallback(() => setDetailTick((tick) => tick + 1), [])

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-4xl" data-testid="version-history-dialog">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <History className="h-4 w-4" />
            版本历史
          </DialogTitle>
          <DialogDescription>
            每次发布都会生成不可变的版本快照；可查看历史版本的元信息与完整定义（只读）。当前线上版本
            {currentVersion !== null ? `为 v${currentVersion}` : '：无（工作流尚未发布或已下线）'}。
          </DialogDescription>
        </DialogHeader>

        {listError ? (
          <div
            role="alert"
            className="flex flex-col items-center gap-2 rounded-md border border-destructive/30 bg-destructive/5 px-4 py-8 text-center"
          >
            <CircleAlert className="h-5 w-5 text-destructive" />
            <p className="text-sm text-muted-foreground">{listError}</p>
            <button
              type="button"
              className="text-sm text-primary hover:underline"
              onClick={retryList}
            >
              重试
            </button>
          </div>
        ) : versions === null ? (
          <div className="flex items-center justify-center gap-2 py-12 text-sm text-muted-foreground">
            <Loader2 className="h-4 w-4 animate-spin text-primary" />
            正在加载版本列表…
          </div>
        ) : versions.length === 0 ? (
          <EmptyState
            className="my-2"
            icon={FileClock}
            title="还没有发布版本"
            description="发布工作流后会在这里记录每次发布的不可变版本（版本号、变更说明、发布时间与完整定义）。"
          />
        ) : (
          <div className="grid min-h-[320px] gap-4 md:grid-cols-[240px_minmax(0,1fr)]">
            {/* 版本列表（version 倒序） */}
            <ul className="max-h-[420px] space-y-1 overflow-y-auto rounded-md border p-1.5" data-testid="version-list">
              {versions.map((item) => {
                const isCurrent = currentVersion !== null && item.version === currentVersion
                const selected = selectedVersion === item.version
                return (
                  <li key={item.id}>
                    <button
                      type="button"
                      onClick={() => setSelectedVersion(item.version)}
                      data-testid={`version-item-${item.version}`}
                      data-current={isCurrent ? 'true' : 'false'}
                      className={cn(
                        'w-full rounded-md px-2.5 py-2 text-left transition-colors hover:bg-accent',
                        selected && 'bg-primary/10 ring-1 ring-primary/40',
                      )}
                    >
                      <div className="flex items-center gap-2">
                        <span className="text-sm font-semibold">v{item.version}</span>
                        {isCurrent ? (
                          <Badge variant="success" className="!px-1.5 !py-0 !text-[10px]">
                            当前线上
                          </Badge>
                        ) : null}
                      </div>
                      <p className="mt-1 line-clamp-2 text-xs text-muted-foreground">
                        {item.changelog || '（未填写变更说明）'}
                      </p>
                      <p className="mt-1 text-[11px] text-muted-foreground">
                        {formatDateTime(item.createdAt)} · 用户 #{item.createdBy}
                      </p>
                    </button>
                  </li>
                )
              })}
            </ul>

            {/* 版本详情（只读） */}
            <div className="min-w-0 space-y-3" data-testid="version-detail">
              {detailLoading ? (
                <div className="flex items-center justify-center gap-2 py-12 text-sm text-muted-foreground">
                  <Loader2 className="h-4 w-4 animate-spin text-primary" />
                  正在加载版本详情…
                </div>
              ) : detailError ? (
                <div
                  role="alert"
                  className="flex flex-col items-center gap-2 rounded-md border border-destructive/30 bg-destructive/5 px-4 py-8 text-center"
                >
                  <CircleAlert className="h-5 w-5 text-destructive" />
                  <p className="text-sm text-muted-foreground">{detailError}</p>
                  <button type="button" className="text-sm text-primary hover:underline" onClick={retryDetail}>
                    重试
                  </button>
                </div>
              ) : detail ? (
                <>
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-semibold">v{detail.version}</span>
                    {currentVersion !== null && detail.version === currentVersion ? (
                      <Badge variant="success">当前线上</Badge>
                    ) : (
                      <Badge variant="secondary">历史版本</Badge>
                    )}
                    <span className="text-xs text-muted-foreground">
                      发布于 {formatDateTime(detail.createdAt)} · 用户 #{detail.createdBy}
                    </span>
                  </div>
                  <p className="text-sm text-muted-foreground">
                    变更说明：{detail.changelog || '（未填写）'}
                  </p>
                  <div>
                    <p className="mb-1 text-xs font-medium text-muted-foreground">
                      定义（只读 JSON）
                    </p>
                    <JsonView value={detail.definition} testId="version-definition" />
                  </div>
                </>
              ) : (
                <p className="py-12 text-center text-sm text-muted-foreground">
                  在左侧选择一个版本查看详情
                </p>
              )}
            </div>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}
