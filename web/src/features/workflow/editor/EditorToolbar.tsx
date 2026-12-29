import { ArrowLeft, History, Loader2, Play, PowerOff, Save, Send, ShieldCheck } from 'lucide-react'

import type { WorkflowStatus } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import { useEditorStore } from './store'

interface EditorToolbarProps {
  workflowName: string
  workflowStatus: WorkflowStatus | null
  onBack: () => void
  onSave: () => void
  onValidate: () => void
  validating: boolean
  validationPanelOpen: boolean
  onToggleValidationPanel: () => void
  debugOpen: boolean
  onToggleDebug: () => void
  onPublish: () => void
  publishing?: boolean
  onOpenVersions: () => void
  onOffline: () => void
  offlineBusy?: boolean
}

function SaveStatusIndicator() {
  const saveState = useEditorStore((state) => state.saveState)
  const dirty = useEditorStore((state) => state.dirty)

  if (saveState === 'conflict') {
    return (
      <span className="inline-flex items-center gap-1.5 text-xs font-medium text-destructive" data-testid="editor-save-status">
        <span className="h-1.5 w-1.5 rounded-full bg-destructive" />
        草稿冲突
      </span>
    )
  }
  if (saveState === 'saving') {
    return (
      <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground" data-testid="editor-save-status">
        <Loader2 className="h-3.5 w-3.5 animate-spin" />
        保存中…
      </span>
    )
  }
  if (saveState === 'error') {
    return (
      <span className="inline-flex items-center gap-1.5 text-xs font-medium text-destructive" data-testid="editor-save-status">
        <span className="h-1.5 w-1.5 rounded-full bg-destructive" />
        保存失败
      </span>
    )
  }
  if (dirty) {
    return (
      <span className="inline-flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400" data-testid="editor-save-status">
        <span className="h-1.5 w-1.5 rounded-full bg-amber-500" />
        有未保存更改
      </span>
    )
  }
  return (
    <span className="inline-flex items-center gap-1.5 text-xs text-muted-foreground" data-testid="editor-save-status">
      <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" />
      已保存
    </span>
  )
}

/** 编辑器顶部工具栏：返回、工作流名称、保存状态、修订号、调试、校验结果、校验、版本历史、保存、发布、下线（仅已发布时）。 */
export function EditorToolbar({
  workflowName,
  workflowStatus,
  onBack,
  onSave,
  onValidate,
  validating,
  validationPanelOpen,
  onToggleValidationPanel,
  debugOpen,
  onToggleDebug,
  onPublish,
  publishing = false,
  onOpenVersions,
  onOffline,
  offlineBusy = false,
}: EditorToolbarProps) {
  const revision = useEditorStore((state) => state.revision)
  const saveState = useEditorStore((state) => state.saveState)
  const validation = useEditorStore((state) => state.validation)
  const hasValidated = useEditorStore((state) => state.hasValidated)
  const errorCount = hasValidated ? validation.errors.length : 0

  return (
    <header className="flex h-14 shrink-0 items-center justify-between gap-3 border-b bg-background px-3">
      <div className="flex min-w-0 items-center gap-2">
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={onBack}
          title="返回工作流列表"
          data-testid="editor-back"
        >
          <ArrowLeft />
          返回
        </Button>
        <div className="h-5 w-px bg-border" />
        <div className="flex min-w-0 items-center gap-2">
          <p className="max-w-[280px] truncate text-sm font-semibold" title={workflowName}>
            {workflowName}
          </p>
          {workflowStatus === 'published' ? (
            <Badge variant="success">已发布</Badge>
          ) : (
            <Badge variant="secondary">草稿</Badge>
          )}
          <span className="shrink-0 text-xs tabular-nums text-muted-foreground">
            r{revision ?? '—'}
          </span>
        </div>
      </div>

      <div className="flex shrink-0 items-center gap-2">
        <SaveStatusIndicator />
        <div className="mx-1 h-5 w-px bg-border" />
        <Button
          type="button"
          variant={debugOpen ? 'secondary' : 'outline'}
          size="sm"
          onClick={onToggleDebug}
          aria-pressed={debugOpen}
          data-testid="editor-debug"
        >
          <Play />
          调试
        </Button>
        <Button
          type="button"
          variant={validationPanelOpen ? 'secondary' : 'outline'}
          size="sm"
          onClick={onToggleValidationPanel}
          aria-pressed={validationPanelOpen}
          data-testid="editor-toggle-validation"
        >
          <ShieldCheck />
          校验结果
          {errorCount > 0 ? (
            <span className="rounded bg-destructive/10 px-1.5 text-[11px] font-medium text-destructive">
              {errorCount}
            </span>
          ) : null}
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={onValidate}
          disabled={validating}
          data-testid="editor-validate"
        >
          {validating ? <Loader2 className="animate-spin" /> : <ShieldCheck />}
          {validating ? '校验中…' : '校验'}
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={onOpenVersions}
          title="查看版本历史"
          data-testid="editor-versions"
        >
          <History />
          版本历史
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={onSave}
          disabled={saveState === 'saving' || saveState === 'conflict'}
          title="保存草稿（Ctrl+S）"
          data-testid="editor-save"
          className={cn(saveState === 'conflict' && 'opacity-60')}
        >
          {saveState === 'saving' ? <Loader2 className="animate-spin" /> : <Save />}
          保存
        </Button>
        <Button
          type="button"
          size="sm"
          onClick={onPublish}
          disabled={publishing}
          title="发布工作流"
          data-testid="editor-publish"
        >
          <Send />
          发布
        </Button>
        {workflowStatus === 'published' ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="text-destructive hover:bg-destructive/10 hover:text-destructive"
            onClick={onOffline}
            disabled={offlineBusy}
            title="下线工作流"
            data-testid="editor-offline"
          >
            <PowerOff />
            下线
          </Button>
        ) : null}
      </div>
    </header>
  )
}
