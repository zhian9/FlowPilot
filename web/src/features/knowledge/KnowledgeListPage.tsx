import { BookOpen, CircleAlert, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'

import {
  getErrorMessage,
  isRequestCanceled,
  knowledgeBasesApi,
  type KnowledgeBase,
} from '@/api'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { EmptyState } from '@/components/common/EmptyState'
import { PageHeader } from '@/components/common/PageHeader'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatDateTime } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  KnowledgeBaseFormDialog,
  type KnowledgeBaseDialogMode,
} from './KnowledgeBaseFormDialog'

interface DialogState {
  mode: KnowledgeBaseDialogMode
  initial: KnowledgeBase | null
}

function KnowledgeListSkeleton() {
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

/** 知识库列表页（/knowledge）：不分页，按 createdAt 倒序；创建/编辑/删除/进入详情。 */
export function KnowledgeListPage() {
  const navigate = useNavigate()

  const [items, setItems] = useState<KnowledgeBase[] | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [refreshTick, setRefreshTick] = useState(0)

  const [dialog, setDialog] = useState<DialogState | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<KnowledgeBase | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState<string | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    knowledgeBasesApi
      .list(controller.signal)
      .then((result) => {
        if (!controller.signal.aborted) setItems(result)
      })
      .catch((loadError) => {
        if (isRequestCanceled(loadError) || controller.signal.aborted) return
        setItems(null)
        setError(getErrorMessage(loadError, '加载知识库失败'))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [refreshTick])

  const refresh = () => setRefreshTick((tick) => tick + 1)

  const handleSaved = (kb: KnowledgeBase, mode: KnowledgeBaseDialogMode) => {
    setDialog(null)
    if (mode === 'create') {
      toast.success(`已创建知识库「${kb.name}」`)
      navigate(`/knowledge/${kb.id}`)
    } else {
      toast.success(`已更新知识库「${kb.name}」`)
      refresh()
    }
  }

  const handleConfirmDelete = async () => {
    if (!deleteTarget || deleting) return
    setDeleting(true)
    setDeleteError(null)
    try {
      await knowledgeBasesApi.remove(deleteTarget.id)
      toast.success(`已删除知识库「${deleteTarget.name}」`)
      setDeleteTarget(null)
      refresh()
    } catch (removeError) {
      setDeleteError(getErrorMessage(removeError, '删除知识库失败，请稍后重试'))
    } finally {
      setDeleting(false)
    }
  }

  return (
    <div>
      <PageHeader
        title="知识库"
        description="管理知识库、上传并解析文档、测试检索效果；知识库可供工作流的「知识库检索」节点使用。"
        actions={
          <>
            <Button type="button" variant="outline" onClick={refresh} disabled={loading}>
              <RefreshCw className={cn(loading && 'animate-spin')} />
              刷新
            </Button>
            <Button
              type="button"
              onClick={() => setDialog({ mode: 'create', initial: null })}
              data-testid="create-knowledge-base"
            >
              <Plus />
              创建知识库
            </Button>
          </>
        }
      />

      {error ? (
        <div
          role="alert"
          className="flex flex-col items-center gap-3 rounded-lg border border-destructive/30 bg-destructive/5 px-6 py-12 text-center"
        >
          <CircleAlert className="h-6 w-6 text-destructive" />
          <div>
            <p className="text-sm font-medium">加载知识库失败</p>
            <p className="mt-1 text-sm text-muted-foreground">{error}</p>
          </div>
          <Button type="button" variant="outline" onClick={refresh}>
            重试
          </Button>
        </div>
      ) : loading && items === null ? (
        <KnowledgeListSkeleton />
      ) : items && items.length === 0 ? (
        <EmptyState
          icon={BookOpen}
          title="还没有知识库"
          description="创建知识库并上传文档后，可在工作流中用「知识库检索」节点进行 RAG 检索。"
          action={
            <Button type="button" onClick={() => setDialog({ mode: 'create', initial: null })}>
              <Plus />
              创建知识库
            </Button>
          }
        />
      ) : items ? (
        <div className={cn('space-y-3', loading && 'opacity-60')}>
          {items.map((kb) => (
            <div
              key={kb.id}
              className="rounded-lg border bg-card p-4 transition-colors hover:border-primary/40"
              data-testid={`kb-card-${kb.id}`}
            >
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <Link
                      to={`/knowledge/${kb.id}`}
                      className="text-base font-medium text-foreground hover:text-primary hover:underline"
                      data-testid={`kb-open-${kb.id}`}
                    >
                      {kb.name}
                    </Link>
                    <Badge variant="outline">
                      {kb.embeddingModelName} · {kb.dimensions} 维
                    </Badge>
                  </div>
                  <p className="mt-1 line-clamp-2 text-sm text-muted-foreground">
                    {kb.description || '暂无描述'}
                  </p>
                  <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                    <span>
                      切分 chunkSize {kb.chunkSize} / overlap {kb.chunkOverlap}
                    </span>
                    <span>
                      {kb.documentCount} 个文档 · {kb.chunkCount} 个分片
                    </span>
                    <span>更新时间 {formatDateTime(kb.updatedAt)}</span>
                  </div>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                  <Button asChild variant="outline" size="sm">
                    <Link to={`/knowledge/${kb.id}`}>进入详情</Link>
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => setDialog({ mode: 'edit', initial: kb })}
                    data-testid={`kb-edit-${kb.id}`}
                  >
                    <Pencil />
                    编辑
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                    onClick={() => {
                      setDeleteError(null)
                      setDeleteTarget(kb)
                    }}
                    data-testid={`kb-delete-${kb.id}`}
                  >
                    <Trash2 />
                    删除
                  </Button>
                </div>
              </div>
            </div>
          ))}
        </div>
      ) : null}

      <KnowledgeBaseFormDialog
        open={dialog !== null}
        onOpenChange={(next) => {
          if (!next) setDialog(null)
        }}
        mode={dialog?.mode ?? 'create'}
        initial={dialog?.initial ?? null}
        onSaved={handleSaved}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(next) => {
          if (!next) {
            setDeleteTarget(null)
            setDeleteError(null)
          }
        }}
        title="删除知识库"
        description={
          deleteTarget
            ? `确定删除知识库「${deleteTarget.name}」吗？将级联删除其下 ${deleteTarget.documentCount} 个文档、${deleteTarget.chunkCount} 个分片以及对应的向量数据与原始文件，不可恢复；引用该知识库的工作流运行时会失败。`
            : ''
        }
        confirmLabel="删除"
        destructive
        loading={deleting}
        error={deleteError}
        onConfirm={() => void handleConfirmDelete()}
        confirmTestId="delete-kb-confirm"
      />
    </div>
  )
}
