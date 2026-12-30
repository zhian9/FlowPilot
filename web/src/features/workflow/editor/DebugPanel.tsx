import { Loader2, Play, RotateCcw, Square, X } from 'lucide-react'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import {
  ERROR_CODES,
  getErrorMessage,
  isApiError,
  runsApi,
  type NodeRun,
} from '@/api'
import { Button } from '@/components/ui/button'
import { ApprovalCard } from '@/features/approvals/ApprovalCard'
import { AgentOutputSummary } from '@/features/execution/AgentOutputSummary'
import { JsonView } from '@/features/execution/JsonView'
import { RunLogList } from '@/features/execution/RunLogList'
import { ResultView } from '@/features/execution/ResultView'
import { RunInputForm } from '@/features/execution/RunInputForm'
import {
  NodeRunStatusBadge,
  RunStatusBadge,
  isTerminalRunStatus,
} from '@/features/execution/status'
import { useRunApprovals } from '@/features/execution/useRunApprovals'
import { useRunInputForm } from '@/features/execution/useRunInputForm'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth'

import {
  NODE_TYPE_META,
  extractValidationErrors,
  normalizeStartInputs,
} from '../definition'
import { useEditorStore } from './store'

interface DebugPanelProps {
  workflowId: number
  /** 调试前确保草稿已保存（草稿冲突或保存失败返回 false） */
  ensureSaved: () => Promise<boolean>
  onShowValidation: () => void
  onClose: () => void
  /** 审批处理后立即刷新运行状态 */
  onRefreshRun: () => void
}

const CONNECTION_LABEL: Record<string, string> = {
  idle: '未连接',
  connecting: '连接中…',
  sse: '实时（SSE）',
  polling: '轮询（1s）',
  closed: '已结束',
  failed: '连接失败',
}

interface DebugNodeItem {
  nodeId: string
  name: string
  nodeType: string
  nodeRun: NodeRun | null
}

/** 编辑器调试面板：运行输入表单 → 创建 debug 运行 → SSE 实时状态 → 节点输入/输出/错误/日志。 */
export function DebugPanel({
  workflowId,
  ensureSaved,
  onShowValidation,
  onClose,
  onRefreshRun,
}: DebugPanelProps) {
  const nodes = useEditorStore((state) => state.nodes)
  const selectedNodeId = useEditorStore((state) => state.selectedNodeId)
  const debugRunId = useEditorStore((state) => state.debugRunId)
  const debugRun = useEditorStore((state) => state.debugRun)
  const debugLogs = useEditorStore((state) => state.debugLogs)
  const debugConnection = useEditorStore((state) => state.debugConnection)
  const debugError = useEditorStore((state) => state.debugError)
  const focusNode = useEditorStore((state) => state.focusNode)
  const startDebugRun = useEditorStore((state) => state.startDebugRun)
  const clearDebugRun = useEditorStore((state) => state.clearDebugRun)
  const currentUserId = useAuthStore((state) => state.user?.id ?? null)

  const [submitting, setSubmitting] = useState(false)
  const [cancelling, setCancelling] = useState(false)
  const [actionError, setActionError] = useState<string | null>(null)

  const startNode = nodes.find((node) => node.data.kind === 'start') ?? null
  const startInputsRaw = startNode?.data.config.inputs
  const startInputs = useMemo(() => normalizeStartInputs(startInputsRaw), [startInputsRaw])
  const form = useRunInputForm(startInputs)

  const run = debugRun
  const runApprovals = useRunApprovals(run, debugRunId)
  const terminal = run ? isTerminalRunStatus(run.status) : false
  const running = debugRunId !== null && !terminal

  const nodeItems = useMemo<DebugNodeItem[]>(() => {
    const runByNode = new Map((run?.nodeRuns ?? []).map((item) => [item.nodeId, item]))
    const fromDefinition: DebugNodeItem[] = nodes.map((node) => ({
      nodeId: node.id,
      name:
        node.data.name?.trim() ||
        (node.data.kind !== 'unknown' ? NODE_TYPE_META[node.data.kind].defaultName : node.id),
      nodeType:
        node.data.kind === 'unknown' ? (node.data.originalType ?? 'unknown') : node.data.kind,
      nodeRun: runByNode.get(node.id) ?? null,
    }))
    const known = new Set(fromDefinition.map((item) => item.nodeId))
    const extra: DebugNodeItem[] = (run?.nodeRuns ?? [])
      .filter((item) => !known.has(item.nodeId))
      .map((item) => ({
        nodeId: item.nodeId,
        name: item.nodeName,
        nodeType: item.nodeType,
        nodeRun: item,
      }))
    return [...fromDefinition, ...extra]
  }, [nodes, run])

  const selectedNodeRun = selectedNodeId
    ? run?.nodeRuns.find((item) => item.nodeId === selectedNodeId) ?? null
    : null
  const selectedNodeName = selectedNodeId
    ? nodeItems.find((item) => item.nodeId === selectedNodeId)?.name ?? selectedNodeId
    : null
  const selectedLogs = selectedNodeId
    ? debugLogs.filter((log) => log.nodeId === selectedNodeId)
    : debugLogs

  const handleStart = async () => {
    if (submitting || running) return
    setActionError(null)
    if (!startNode) {
      setActionError('缺少开始节点，无法调试')
      return
    }
    const input = form.validate()
    if (input === null) return

    setSubmitting(true)
    try {
      const saved = await ensureSaved()
      if (!saved) {
        setActionError('草稿保存失败或存在修订冲突，请先处理后再开始调试')
        return
      }
      const created = await runsApi.create(workflowId, { mode: 'debug', input })
      startDebugRun(created.id)
    } catch (error) {
      if (isApiError(error) && error.code === ERROR_CODES.WORKFLOW_INVALID) {
        useEditorStore.getState().applyErrors(extractValidationErrors(error.data))
        toast.error(error.message)
        onShowValidation()
      } else if (isApiError(error) && error.code === ERROR_CODES.RATE_LIMITED) {
        setActionError(error.message)
        toast.error(error.message)
      } else {
        const message = getErrorMessage(error, '创建调试运行失败')
        setActionError(message)
        toast.error(message)
      }
    } finally {
      setSubmitting(false)
    }
  }

  const handleCancel = async () => {
    if (debugRunId === null || cancelling) return
    setCancelling(true)
    try {
      await runsApi.cancel(debugRunId)
      toast.success('已请求取消运行')
    } catch (error) {
      toast.error(getErrorMessage(error, '取消运行失败'))
    } finally {
      setCancelling(false)
    }
  }

  const handleReset = () => {
    setActionError(null)
    clearDebugRun()
  }

  return (
    <section
      className="flex h-full min-h-0 flex-col bg-background"
      aria-label="调试运行"
      data-testid="debug-panel"
    >
      <header className="flex h-9 shrink-0 items-center justify-between border-b px-3">
        <div className="flex min-w-0 items-center gap-2 text-sm font-medium">
          <Play className="h-3.5 w-3.5 text-muted-foreground" />
          调试运行
          {debugRunId !== null ? (
            <span className="font-mono text-xs text-muted-foreground" data-testid="debug-run-id">
              #{debugRunId}
            </span>
          ) : null}
          {run ? <RunStatusBadge status={run.status} /> : null}
          {debugRunId !== null ? (
            <span
              className={cn(
                'text-xs font-normal',
                debugConnection === 'failed' ? 'text-destructive' : 'text-muted-foreground',
              )}
              data-testid="debug-connection"
              data-connection={debugConnection}
            >
              {CONNECTION_LABEL[debugConnection] ?? debugConnection}
            </span>
          ) : null}
        </div>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="h-7 w-7"
          onClick={onClose}
          title="收起调试面板"
          data-testid="debug-close"
        >
          <X className="h-3.5 w-3.5" />
          <span className="sr-only">收起调试面板</span>
        </Button>
      </header>

      <div className="grid min-h-0 flex-1 grid-cols-[320px_200px_1fr] divide-x">
        {/* 左：输入表单与操作 */}
        <div className="min-h-0 space-y-3 overflow-y-auto p-3">
          {!startNode ? (
            <p className="rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-xs text-destructive">
              缺少开始节点，无法生成运行输入表单。
            </p>
          ) : (
            <RunInputForm
              inputs={startInputs}
              values={form.values}
              errors={form.errors}
              onChange={form.setValue}
              disabled={submitting || running}
              idPrefix="debug-run-input"
            />
          )}

          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              size="sm"
              onClick={() => void handleStart()}
              disabled={submitting || running || !startNode}
              data-testid="debug-start"
            >
              {submitting ? <Loader2 className="animate-spin" /> : <Play />}
              {submitting ? '创建中…' : debugRunId !== null ? '重新运行' : '开始调试'}
            </Button>
            {running ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => void handleCancel()}
                disabled={cancelling}
                data-testid="debug-cancel"
              >
                {cancelling ? <Loader2 className="animate-spin" /> : <Square />}
                取消运行
              </Button>
            ) : null}
            {debugRunId !== null && terminal ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={handleReset}
                data-testid="debug-reset"
              >
                <RotateCcw />
                重新填写
              </Button>
            ) : null}
          </div>

          {actionError ? (
            <div
              role="alert"
              className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive"
              data-testid="debug-action-error"
            >
              {actionError}
            </div>
          ) : null}

          {debugError ? (
            <div className="rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-800 dark:text-amber-200">
              {debugError}
            </div>
          ) : null}

          {runApprovals.approvals.length > 0 ? (
            <div className="space-y-2" data-testid="debug-approval-section">
              <p className="text-xs font-medium text-muted-foreground">
                待审批（{runApprovals.approvals.length}）
              </p>
              {runApprovals.approvals.map((approval) => (
                <ApprovalCard
                  key={approval.id}
                  approval={approval}
                  testIdPrefix="debug-approval"
                  onDecided={() => {
                    runApprovals.refresh()
                    onRefreshRun()
                  }}
                  onStale={runApprovals.refresh}
                />
              ))}
            </div>
          ) : null}

          {run ? (
            <div className="space-y-1 text-xs text-muted-foreground">
              <p>
                耗时：
                {run.durationMs !== undefined && run.durationMs !== null
                  ? `${run.durationMs}ms`
                  : '—'}
              </p>
              {run.errorCode ? (
                <div
                  className="rounded-md border border-destructive/40 bg-destructive/5 px-2.5 py-2 text-destructive"
                  data-testid="debug-run-error"
                >
                  <p className="font-mono font-medium">{run.errorCode}</p>
                  <p className="mt-0.5 break-words">{run.errorMessage ?? ''}</p>
                </div>
              ) : null}
            </div>
          ) : null}

          {run && terminal && run.output !== undefined && run.output !== null ? (
            <div className="space-y-1">
              <p className="text-xs font-medium text-muted-foreground">运行结果</p>
              <ResultView
                value={run.output}
                testId="debug-run-output"
                runId={debugRunId}
                currentUserId={currentUserId}
                triggeredBy={run.triggeredBy}
              />
            </div>
          ) : null}
        </div>

        {/* 中：节点状态列表 */}
        <div className="min-h-0 overflow-y-auto p-2" data-testid="debug-node-list">
          {debugRunId === null ? (
            <p className="px-1 py-2 text-xs text-muted-foreground">
              填写参数并点击「开始调试」后，这里实时显示各节点状态。
            </p>
          ) : (
            <ul className="space-y-1">
              {nodeItems.map((item) => {
                const status = item.nodeRun?.status ?? 'pending'
                const selected = selectedNodeId === item.nodeId
                return (
                  <li key={item.nodeId}>
                    <button
                      type="button"
                      onClick={() => focusNode(item.nodeId)}
                      data-testid={`debug-node-${item.nodeId}`}
                      data-status={status}
                      className={cn(
                        'w-full rounded-md px-2 py-1.5 text-left transition-colors hover:bg-accent',
                        selected && 'bg-primary/10 ring-1 ring-primary/40',
                      )}
                    >
                      <div className="flex items-center justify-between gap-1.5">
                        <span className="min-w-0 truncate text-xs font-medium">{item.name}</span>
                        <NodeRunStatusBadge status={status} className="!px-1.5 !py-0 !text-[10px]" />
                      </div>
                      <div className="mt-0.5 flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                        <span className="truncate font-mono">{item.nodeId}</span>
                        {item.nodeRun?.durationMs !== undefined && item.nodeRun?.durationMs !== null ? (
                          <span className="shrink-0 tabular-nums">{item.nodeRun.durationMs}ms</span>
                        ) : null}
                      </div>
                    </button>
                  </li>
                )
              })}
            </ul>
          )}
        </div>

        {/* 右：选中节点详情 / 日志 */}
        <div className="flex min-h-0 flex-col gap-2 overflow-y-auto p-3">
          {selectedNodeId ? (
            <div className="space-y-2" data-testid="debug-node-detail">
              <div className="flex items-center gap-2">
                <p className="truncate text-sm font-medium">{selectedNodeName}</p>
                {selectedNodeRun ? <NodeRunStatusBadge status={selectedNodeRun.status} /> : null}
              </div>
              {selectedNodeRun ? (
                <>
                  <p className="text-[11px] text-muted-foreground">
                    尝试次数 {selectedNodeRun.attempt} · 耗时{' '}
                    {selectedNodeRun.durationMs !== undefined && selectedNodeRun.durationMs !== null
                      ? `${selectedNodeRun.durationMs}ms`
                      : '—'}
                  </p>
                  {selectedNodeRun.errorCode ? (
                    <div
                      role="alert"
                      className="rounded-md border border-destructive/40 bg-destructive/5 px-2.5 py-1.5 text-xs text-destructive"
                    >
                      <span className="font-mono font-medium">{selectedNodeRun.errorCode}</span>：
                      {selectedNodeRun.errorMessage ?? ''}
                    </div>
                  ) : null}
                  <div className="grid gap-2">
                    <div>
                      <p className="mb-1 text-[11px] font-medium text-muted-foreground">输入（input）</p>
                      <JsonView value={selectedNodeRun.input} testId="debug-node-input" />
                    </div>
                    <div>
                      <p className="mb-1 text-[11px] font-medium text-muted-foreground">输出（output）</p>
                      {selectedNodeRun.nodeType === 'agent' ? (
                        <div className="mb-2">
                          <AgentOutputSummary
                            output={selectedNodeRun.output}
                            testId="debug-agent-output-summary"
                          />
                        </div>
                      ) : null}
                      <JsonView value={selectedNodeRun.output} testId="debug-node-output" />
                    </div>
                  </div>
                </>
              ) : (
                <p className="text-xs text-muted-foreground">
                  {debugRunId === null ? '开始调试后可在此查看节点输入/输出。' : '该节点尚未执行。'}
                </p>
              )}
            </div>
          ) : (
            <p className="text-xs text-muted-foreground">
              点击左侧节点列表中的节点，查看它的输入、输出与日志。
            </p>
          )}

          <div className="space-y-1">
            <p className="text-[11px] font-medium text-muted-foreground">
              {selectedNodeId ? `节点日志（${selectedNodeId}）` : '运行日志'}
            </p>
            <RunLogList
              logs={selectedNodeId ? selectedLogs : debugLogs}
              emptyText={debugRunId === null ? '暂无日志' : '暂无日志'}
              autoScroll
              className="max-h-36"
              testId="debug-logs"
            />
          </div>
        </div>
      </div>
    </section>
  )
}
