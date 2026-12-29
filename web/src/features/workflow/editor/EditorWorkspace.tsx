import { useReactFlow } from '@xyflow/react'
import { Loader2, TriangleAlert } from 'lucide-react'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { toast } from 'sonner'

import {
  ERROR_CODES,
  getErrorMessage,
  isApiError,
  workflowsApi,
  type WorkflowDetail,
} from '@/api'
import { Button } from '@/components/ui/button'

import {
  assertWorkflowDefinition,
  extractValidationErrors,
  type NodeType,
} from '../definition'
import { useRunStream } from '@/features/execution/useRunStream'

import { AUTOSAVE_DELAY_MS } from './constants'
import { DebugPanel } from './DebugPanel'
import { EditorToolbar } from './EditorToolbar'
import { FlowCanvas } from './FlowCanvas'
import { NodeConfigPanel } from './NodeConfigPanel'
import { NodePalette } from './NodePalette'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'

import { PublishDialog } from './PublishDialog'
import { VersionHistoryDialog } from './VersionHistoryDialog'
import { useEditorStore } from './store'
import { useAutosave } from './useAutosave'
import { ValidationPanel, type ValidationRow } from './ValidationPanel'

interface EditorWorkspaceProps {
  workflow: WorkflowDetail
}

/**
 * 编辑器主体（位于 ReactFlowProvider 内）：
 * 工具栏 + 节点面板 + 画布 + 校验面板 + 配置面板；负责保存（手动/自动）、校验、冲突重载与快捷键。
 */
export function EditorWorkspace({ workflow }: EditorWorkspaceProps) {
  const navigate = useNavigate()
  const { fitView, screenToFlowPosition } = useReactFlow()
  const canvasContainerRef = useRef<HTMLDivElement | null>(null)

  const [bottomPanel, setBottomPanel] = useState<'none' | 'validation' | 'debug'>('none')
  const [validating, setValidating] = useState(false)
  const [reloading, setReloading] = useState(false)
  const [publishOpen, setPublishOpen] = useState(false)
  const [publishing, setPublishing] = useState(false)
  const [publishError, setPublishError] = useState<string | null>(null)
  const [changelog, setChangelog] = useState('')
  const [publishedVersion, setPublishedVersion] = useState<number | null>(workflow.publishedVersion)
  const [workflowStatus, setWorkflowStatus] = useState(workflow.status)
  const [offlineOpen, setOfflineOpen] = useState(false)
  const [offlining, setOfflining] = useState(false)
  const [offlineError, setOfflineError] = useState<string | null>(null)
  const [versionsOpen, setVersionsOpen] = useState(false)
  const [debugReloadToken, setDebugReloadToken] = useState(0)

  const saveState = useEditorStore((state) => state.saveState)
  const saveError = useEditorStore((state) => state.saveError)
  const conflictMessage = useEditorStore((state) => state.conflictMessage)
  const debugRunId = useEditorStore((state) => state.debugRunId)

  const workflowId = workflow.id

  // 调试运行实时流：SSE（失败重连一次后降级轮询）；结果同步到编辑器 store 供画布/调试面板使用
  const stream = useRunStream(debugRunId, debugReloadToken)
  useEffect(() => {
    if (debugRunId === null) return
    useEditorStore.getState().syncDebugStream({
      run: stream.run,
      logs: stream.logs,
      connection: stream.connection,
      error: stream.error,
    })
  }, [debugRunId, stream.run, stream.logs, stream.connection, stream.error])

  const saveDraft = useCallback(
    async (options?: { silent?: boolean }) => {
      const state = useEditorStore.getState()
      if (state.revision === null || state.saveState === 'saving' || state.saveState === 'conflict') {
        return null
      }
      const seqAtStart = state.beginSave()
      if (seqAtStart === null) return null

      try {
        const result = await workflowsApi.saveDraft(workflowId, {
          definition: state.toDefinitionJson(),
          revision: state.revision,
        })
        useEditorStore.getState().saveSucceeded(seqAtStart, result)
        if (!options?.silent) {
          if (result.validation.valid) {
            toast.success('草稿已保存，校验通过')
          } else {
            toast.warning(`草稿已保存，发现 ${result.validation.errors.length} 个校验问题`)
            setBottomPanel('validation')
          }
        }
        return result
      } catch (error) {
        if (isApiError(error) && error.code === ERROR_CODES.REVISION_CONFLICT) {
          useEditorStore.getState().saveConflict(error.message)
          toast.error('草稿修订冲突，已停止自动保存')
        } else if (isApiError(error) && error.code === ERROR_CODES.WORKFLOW_INVALID) {
          useEditorStore.getState().saveFailed(error.message, extractValidationErrors(error.data))
          setBottomPanel('validation')
          toast.error(error.message)
        } else {
          const message = getErrorMessage(error, '保存草稿失败')
          useEditorStore.getState().saveFailed(message)
          toast.error(message)
        }
        return null
      }
    },
    [workflowId],
  )

  const autosave = useCallback(() => saveDraft({ silent: true }), [saveDraft])
  useAutosave(autosave, AUTOSAVE_DELAY_MS)

  const handleManualSave = useCallback(() => {
    void saveDraft()
  }, [saveDraft])

  const handleValidate = useCallback(async () => {
    if (validating) return
    setValidating(true)
    try {
      const result = await workflowsApi.validate(workflowId, {
        definition: useEditorStore.getState().toDefinitionJson(),
      })
      useEditorStore.getState().applyValidation(result)
      setBottomPanel('validation')
      if (result.valid) {
        toast.success('校验通过')
      } else {
        toast.error(`发现 ${result.errors.length} 个校验问题`)
      }
    } catch (error) {
      toast.error(getErrorMessage(error, '校验请求失败，请稍后重试'))
    } finally {
      setValidating(false)
    }
  }, [validating, workflowId])

  const handleReloadFromServer = useCallback(async () => {
    if (reloading) return
    setReloading(true)
    try {
      const draft = await workflowsApi.getDraft(workflowId)
      assertWorkflowDefinition(draft.definition)
      useEditorStore.getState().loadGraph(draft.definition, draft.revision)
      setBottomPanel('none')
      toast.success('已重新加载服务端草稿')
    } catch (error) {
      toast.error(getErrorMessage(error, '重新加载草稿失败'))
    } finally {
      setReloading(false)
    }
  }, [reloading, workflowId])

  // 调试等需要基于已保存草稿的操作前：等待保存完成并确认没有冲突
  const ensureSaved = useCallback(async (): Promise<boolean> => {
    for (let attempt = 0; attempt < 100; attempt += 1) {
      const state = useEditorStore.getState()
      if (state.saveState === 'conflict') return false
      if (state.saveState === 'saving') {
        await new Promise((resolve) => window.setTimeout(resolve, 100))
        continue
      }
      if (!state.dirty && state.revision !== null) return true
      const result = await saveDraft({ silent: true })
      if (!result) return false
      return !useEditorStore.getState().dirty
    }
    return false
  }, [saveDraft])

  const handleToggleDebug = useCallback(() => {
    if (bottomPanel === 'debug') {
      useEditorStore.getState().clearDebugRun()
      setBottomPanel('none')
    } else {
      setBottomPanel('debug')
    }
  }, [bottomPanel])

  const handleCloseDebug = useCallback(() => {
    useEditorStore.getState().clearDebugRun()
    setBottomPanel((current) => (current === 'debug' ? 'none' : current))
  }, [])

  const handleConfirmPublish = useCallback(async () => {
    if (publishing) return
    setPublishing(true)
    setPublishError(null)
    try {
      const saved = await ensureSaved()
      if (!saved) {
        setPublishError('草稿保存失败或存在修订冲突，请先处理后再发布')
        return
      }
      const trimmedChangelog = changelog.trim()
      const result = await workflowsApi.publish(workflowId, {
        ...(trimmedChangelog ? { changelog: trimmedChangelog } : {}),
      })
      setWorkflowStatus('published')
      setPublishedVersion(result.version)
      setPublishOpen(false)
      setChangelog('')
      toast.success(`已发布 v${result.version}`)
    } catch (error) {
      if (isApiError(error) && error.code === ERROR_CODES.WORKFLOW_INVALID) {
        useEditorStore.getState().applyErrors(extractValidationErrors(error.data))
        setPublishOpen(false)
        setBottomPanel('validation')
        toast.error(error.message)
      } else {
        setPublishError(getErrorMessage(error, '发布失败，请稍后重试'))
      }
    } finally {
      setPublishing(false)
    }
  }, [changelog, ensureSaved, publishing, workflowId])

  const handleConfirmOffline = useCallback(async () => {
    if (offlining) return
    setOfflining(true)
    setOfflineError(null)
    try {
      const updated = await workflowsApi.offline(workflowId)
      setWorkflowStatus(updated.status)
      setPublishedVersion(updated.publishedVersion)
      setOfflineOpen(false)
      toast.success('已下线工作流，线上版本已下线，版本历史已保留')
    } catch (error) {
      setOfflineError(getErrorMessage(error, '下线失败，请稍后重试'))
    } finally {
      setOfflining(false)
    }
  }, [offlining, workflowId])

  const hasUnsavedChanges = useCallback(() => {
    const state = useEditorStore.getState()
    return state.dirty || state.saveState === 'saving'
  }, [])

  const handleBack = useCallback(() => {
    if (
      hasUnsavedChanges() &&
      !window.confirm('有尚未保存的更改，确定离开编辑器吗？未保存的修改将丢失。')
    ) {
      return
    }
    navigate('/workflows')
  }, [hasUnsavedChanges, navigate])

  // 关闭/刷新页面时提示未保存更改
  useEffect(() => {
    const handler = (event: BeforeUnloadEvent) => {
      if (hasUnsavedChanges()) {
        event.preventDefault()
        event.returnValue = ''
      }
    }
    window.addEventListener('beforeunload', handler)
    return () => window.removeEventListener('beforeunload', handler)
  }, [hasUnsavedChanges])

  // Ctrl+S / Cmd+S 手动保存
  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      if (!(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== 's') return
      event.preventDefault()
      void saveDraft()
    }
    window.addEventListener('keydown', handler)
    return () => window.removeEventListener('keydown', handler)
  }, [saveDraft])

  const handlePaletteAdd = (type: NodeType) => {
    const rect = canvasContainerRef.current?.getBoundingClientRect()
    const centerX = rect ? rect.left + rect.width / 2 : window.innerWidth / 2
    const centerY = rect ? rect.top + rect.height / 2 : window.innerHeight / 2
    const center = screenToFlowPosition({ x: centerX, y: centerY })
    const base = { x: center.x - 108, y: center.y - 40 }
    const existing = useEditorStore.getState().nodes
    const overlaps = (point: { x: number; y: number }) =>
      existing.some(
        (node) => Math.abs(node.position.x - point.x) < 230 && Math.abs(node.position.y - point.y) < 130,
      )
    // 从视口中心开始按螺旋方式找一个不与现有节点重叠的位置
    let position = base
    let step = 0
    while (overlaps(position) && step < 16) {
      step += 1
      const angle = step * 0.9
      position = {
        x: base.x + Math.cos(angle) * step * 70,
        y: base.y + Math.sin(angle) * step * 50,
      }
    }
    useEditorStore.getState().addNode(type, position)
  }

  const handleLocate = (row: ValidationRow) => {
    if (row.nodeId) {
      useEditorStore.getState().focusNode(row.nodeId)
      void fitView({ nodes: [{ id: row.nodeId }], padding: 0.6, duration: 300, maxZoom: 1.1 })
      return
    }
    if (row.edgeId) {
      const edge = useEditorStore.getState().edges.find((item) => item.id === row.edgeId)
      useEditorStore.getState().focusEdge(row.edgeId)
      if (edge) {
        void fitView({
          nodes: [{ id: edge.source }, { id: edge.target }],
          padding: 0.6,
          duration: 300,
          maxZoom: 1.1,
        })
      }
    }
  }

  return (
    <div className="flex h-screen min-w-[1100px] flex-col overflow-hidden bg-background">
      <EditorToolbar
        workflowName={workflow.name}
        workflowStatus={workflowStatus}
        onBack={handleBack}
        onSave={handleManualSave}
        onValidate={() => void handleValidate()}
        validating={validating}
        validationPanelOpen={bottomPanel === 'validation'}
        onToggleValidationPanel={() =>
          setBottomPanel((current) => (current === 'validation' ? 'none' : 'validation'))
        }
        debugOpen={bottomPanel === 'debug'}
        onToggleDebug={handleToggleDebug}
        onPublish={() => {
          setPublishError(null)
          setPublishOpen(true)
        }}
        publishing={publishing}
        onOpenVersions={() => setVersionsOpen(true)}
        onOffline={() => {
          setOfflineError(null)
          setOfflineOpen(true)
        }}
        offlineBusy={offlining}
      />

      {saveState === 'conflict' ? (
        <div
          role="alert"
          className="flex items-center gap-3 border-b border-amber-500/40 bg-amber-500/10 px-4 py-2 text-sm text-amber-900 dark:text-amber-200"
          data-testid="editor-conflict-banner"
        >
          <TriangleAlert className="h-4 w-4 shrink-0" />
          <span className="min-w-0 flex-1">
            {conflictMessage ?? '草稿已在其他地方被修改'}。已停止自动保存，避免覆盖他人修改；请重新加载服务端草稿（会放弃本地未保存的修改）。
          </span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void handleReloadFromServer()}
            disabled={reloading}
            data-testid="editor-reload-draft"
          >
            {reloading ? <Loader2 className="animate-spin" /> : null}
            重新加载服务端草稿
          </Button>
        </div>
      ) : null}

      {saveState === 'error' ? (
        <div
          role="alert"
          className="flex items-center gap-3 border-b border-destructive/40 bg-destructive/10 px-4 py-2 text-sm text-destructive"
        >
          <TriangleAlert className="h-4 w-4 shrink-0" />
          <span className="min-w-0 flex-1">保存失败：{saveError ?? '未知错误'}</span>
          <Button type="button" size="sm" variant="outline" onClick={handleManualSave}>
            重试保存
          </Button>
        </div>
      ) : null}

      <ConfirmDialog
        open={offlineOpen}
        onOpenChange={(next) => {
          if (!offlining) setOfflineOpen(next)
        }}
        title="下线工作流"
        description="下线后工作流回到草稿状态，线上版本将不再出现在「已发布」列表且无法被运行；版本历史会保留，之后可再次发布生成新版本。确定下线吗？"
        confirmLabel="确认下线"
        destructive
        loading={offlining}
        error={offlineError}
        onConfirm={() => void handleConfirmOffline()}
        confirmTestId="offline-confirm"
      />

      <VersionHistoryDialog
        open={versionsOpen}
        onOpenChange={setVersionsOpen}
        workflowId={workflowId}
        currentVersion={workflowStatus === 'published' ? publishedVersion : null}
      />

      <PublishDialog
        open={publishOpen}
        onOpenChange={(next) => {
          if (!publishing) setPublishOpen(next)
        }}
        changelog={changelog}
        onChangelogChange={setChangelog}
        publishing={publishing}
        error={publishError}
        currentVersion={publishedVersion}
        onConfirm={() => void handleConfirmPublish()}
      />

      <div className="flex min-h-0 flex-1">
        <aside className="w-56 shrink-0 overflow-y-auto border-r bg-muted/20" aria-label="节点面板">
          <NodePalette onAdd={handlePaletteAdd} />
        </aside>

        <div className="flex min-w-0 flex-1 flex-col">
          <div className="relative min-h-0 flex-1 overflow-hidden">
            <FlowCanvas containerRef={canvasContainerRef} />
          </div>
          {bottomPanel === 'validation' ? (
            <ValidationPanel
              className="h-52 shrink-0 border-t"
              onLocate={handleLocate}
              onClose={() => setBottomPanel('none')}
            />
          ) : null}
          {bottomPanel === 'debug' ? (
            <div className="h-80 shrink-0 border-t">
              <DebugPanel
                workflowId={workflowId}
                ensureSaved={ensureSaved}
                onShowValidation={() => setBottomPanel('validation')}
                onClose={handleCloseDebug}
                onRefreshRun={() => setDebugReloadToken((token) => token + 1)}
              />
            </div>
          ) : null}
        </div>

        <aside
          className="w-[340px] shrink-0 overflow-y-auto border-l bg-background"
          aria-label="节点配置面板"
        >
          <NodeConfigPanel workflow={{ ...workflow, status: workflowStatus, publishedVersion }} />
        </aside>
      </div>
    </div>
  )
}
