import { CircleAlert, Cpu, Plus, RefreshCw } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { toast } from 'sonner'

import {
  getErrorMessage,
  isRequestCanceled,
  modelConfigsApi,
  type ModelConfig,
  type ModelKind,
} from '@/api'
import { EmptyState } from '@/components/common/EmptyState'
import { PageHeader } from '@/components/common/PageHeader'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import { MODEL_KIND_LABEL } from './constants'
import { DeleteModelConfigDialog } from './DeleteModelConfigDialog'
import {
  ModelConfigFormDialog,
  type ModelConfigDialogMode,
} from './ModelConfigFormDialog'
import { ModelConfigTable, type ModelTestState } from './ModelConfigTable'

type KindFilter = 'all' | ModelKind

const FILTERS: readonly { value: KindFilter; label: string }[] = [
  { value: 'all', label: '全部' },
  { value: 'chat', label: MODEL_KIND_LABEL.chat },
  { value: 'embedding', label: MODEL_KIND_LABEL.embedding },
]

interface FormDialogState {
  mode: ModelConfigDialogMode
  initial: ModelConfig | null
  defaultKind: ModelKind
}

function TableSkeleton() {
  return (
    <div className="overflow-hidden rounded-lg border bg-card">
      <div className="h-10 border-b bg-muted/40" />
      {[0, 1, 2, 3].map((row) => (
        <div key={row} className="flex items-center gap-6 border-b px-4 py-4 last:border-b-0">
          <div className="h-4 w-32 animate-pulse rounded bg-muted" />
          <div className="h-4 w-20 animate-pulse rounded bg-muted" />
          <div className="h-4 w-40 animate-pulse rounded bg-muted" />
          <div className="h-4 w-28 animate-pulse rounded bg-muted" />
          <div className="ml-auto h-4 w-24 animate-pulse rounded bg-muted" />
        </div>
      ))}
    </div>
  )
}

/** 模型配置页：列表（按 kind 筛选）、创建/编辑、删除、连通性测试。 */
export function ModelConfigsPage() {
  const [kindFilter, setKindFilter] = useState<KindFilter>('all')
  const [items, setItems] = useState<ModelConfig[] | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [refreshTick, setRefreshTick] = useState(0)

  const [formDialog, setFormDialog] = useState<FormDialogState | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<ModelConfig | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState<string | null>(null)
  const [testStates, setTestStates] = useState<Record<number, ModelTestState>>({})

  const load = useCallback(
    async (signal?: AbortSignal) => {
      setLoading(true)
      setError(null)
      try {
        const data = await modelConfigsApi.list(
          kindFilter === 'all' ? undefined : kindFilter,
          signal,
        )
        if (signal?.aborted) return
        setItems(data)
      } catch (loadError) {
        if (isRequestCanceled(loadError) || signal?.aborted) return
        setItems(null)
        setError(getErrorMessage(loadError, '加载模型配置失败'))
      } finally {
        if (!signal?.aborted) setLoading(false)
      }
    },
    [kindFilter],
  )

  useEffect(() => {
    const controller = new AbortController()
    void load(controller.signal)
    return () => controller.abort()
  }, [load, refreshTick])

  const refresh = () => setRefreshTick((tick) => tick + 1)

  const handleFilterChange = (next: KindFilter) => {
    if (next === kindFilter) return
    setItems(null)
    setKindFilter(next)
  }

  const handleTest = async (config: ModelConfig) => {
    setTestStates((prev) => ({ ...prev, [config.id]: { status: 'testing' } }))
    try {
      const result = await modelConfigsApi.test(config.id)
      setTestStates((prev) => ({ ...prev, [config.id]: { status: 'done', result } }))
      if (result.ok) {
        toast.success(`「${config.name}」连接正常（${result.latencyMs}ms）`)
      } else {
        toast.error(`「${config.name}」连接失败：${result.error || '未知错误'}`)
      }
    } catch (testError) {
      const message = getErrorMessage(testError, '连通性测试请求失败')
      setTestStates((prev) => ({
        ...prev,
        [config.id]: { status: 'done', requestError: message },
      }))
      toast.error(message)
    }
  }

  const handleSaved = (saved: ModelConfig, mode: ModelConfigDialogMode) => {
    setFormDialog(null)
    toast.success(mode === 'create' ? `已创建模型配置「${saved.name}」` : `已更新模型配置「${saved.name}」`)
    // 配置内容变更后旧的测试结果不再可信
    setTestStates((prev) => {
      if (!(saved.id in prev)) return prev
      const next = { ...prev }
      delete next[saved.id]
      return next
    })
    refresh()
  }

  const handleConfirmDelete = async () => {
    if (!deleteTarget || deleting) return
    setDeleting(true)
    setDeleteError(null)
    try {
      await modelConfigsApi.remove(deleteTarget.id)
      const deletedId = deleteTarget.id
      toast.success(`已删除模型配置「${deleteTarget.name}」`)
      setDeleteTarget(null)
      setTestStates((prev) => {
        if (!(deletedId in prev)) return prev
        const next = { ...prev }
        delete next[deletedId]
        return next
      })
      refresh()
    } catch (removeError) {
      // 40901（被知识库引用）等错误直接展示后端 message
      setDeleteError(getErrorMessage(removeError, '删除失败，请稍后重试'))
    } finally {
      setDeleting(false)
    }
  }

  const openCreateDialog = () =>
    setFormDialog({
      mode: 'create',
      initial: null,
      defaultKind: kindFilter === 'all' ? 'chat' : kindFilter,
    })
  const openEditDialog = (config: ModelConfig) =>
    setFormDialog({ mode: 'edit', initial: config, defaultKind: config.kind })

  const showList = items !== null && !error

  return (
    <div>
      <PageHeader
        title="模型配置"
        description="管理对话模型与向量模型。API Key 由后端加密存储，页面仅展示掩码。"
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
            <Button type="button" onClick={openCreateDialog} data-testid="add-model-config">
              <Plus />
              添加模型配置
            </Button>
          </>
        }
      />

      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div
          className="inline-flex rounded-md border bg-muted/30 p-0.5"
          role="group"
          aria-label="按模型类型筛选"
        >
          {FILTERS.map((filter) => {
            const active = filter.value === kindFilter
            return (
              <button
                key={filter.value}
                type="button"
                aria-pressed={active}
                onClick={() => handleFilterChange(filter.value)}
                data-testid={`model-filter-${filter.value}`}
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
        {showList ? (
          <p className="text-xs text-muted-foreground">共 {items.length} 个配置</p>
        ) : null}
      </div>

      {loading && items === null ? (
        <TableSkeleton />
      ) : error ? (
        <div
          role="alert"
          className="flex flex-col items-center gap-3 rounded-lg border border-destructive/30 bg-destructive/5 px-6 py-12 text-center"
        >
          <CircleAlert className="h-6 w-6 text-destructive" />
          <div>
            <p className="text-sm font-medium">加载模型配置失败</p>
            <p className="mt-1 text-sm text-muted-foreground">{error}</p>
          </div>
          <Button type="button" variant="outline" onClick={refresh}>
            重试
          </Button>
        </div>
      ) : items && items.length === 0 ? (
        <EmptyState
          icon={Cpu}
          title={kindFilter === 'all' ? '还没有模型配置' : `还没有${MODEL_KIND_LABEL[kindFilter]}`}
          description="添加对话模型（如 DeepSeek）与向量模型后，工作流中的 LLM 节点与知识库检索节点才可使用。"
          action={
            <Button type="button" onClick={openCreateDialog}>
              <Plus />
              添加模型配置
            </Button>
          }
        />
      ) : items ? (
        <ModelConfigTable
          items={items}
          testStates={testStates}
          onTest={(config) => void handleTest(config)}
          onEdit={openEditDialog}
          onDelete={(config) => {
            setDeleteError(null)
            setDeleteTarget(config)
          }}
        />
      ) : null}

      <ModelConfigFormDialog
        open={formDialog !== null}
        onOpenChange={(next) => {
          if (!next) setFormDialog(null)
        }}
        mode={formDialog?.mode ?? 'create'}
        initial={formDialog?.initial ?? null}
        defaultKind={formDialog?.defaultKind ?? 'chat'}
        onSaved={handleSaved}
      />

      <DeleteModelConfigDialog
        target={deleteTarget}
        onOpenChange={(next) => {
          if (!next) {
            setDeleteTarget(null)
            setDeleteError(null)
          }
        }}
        deleting={deleting}
        error={deleteError}
        onConfirm={() => void handleConfirmDelete()}
      />
    </div>
  )
}
