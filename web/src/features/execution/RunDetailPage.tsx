import { ArrowLeft, CircleAlert, Loader2, Square } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { Link, useParams } from 'react-router-dom'
import { toast } from 'sonner'

import { getErrorMessage, runsApi } from '@/api'
import { ApprovalCard } from '@/features/approvals/ApprovalCard'
import { PageHeader } from '@/components/common/PageHeader'
import { Button } from '@/components/ui/button'
import { formatDateTime, formatDuration } from '@/lib/format'
import { useAuthStore } from '@/stores/auth'
import { cn } from '@/lib/utils'

import { AgentOutputSummary } from './AgentOutputSummary'
import { useRunApprovals } from './useRunApprovals'
import { JsonView } from './JsonView'
import { ResultView } from './ResultView'
import { RunLogList } from './RunLogList'
import {
  NodeRunStatusBadge,
  RUN_MODE_LABEL,
  RunStatusBadge,
  TRIGGER_SOURCE_LABEL,
  isTerminalRunStatus,
} from './status'
import { useRunStream } from './useRunStream'

const CONNECTION_TEXT: Record<string, string> = {
  connecting: '连接中…',
  sse: '实时更新（SSE）',
  polling: '轮询更新（1s）',
}

function MetaItem({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div>
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 text-sm">{children}</dd>
    </div>
  )
}

/** 运行详情页（/runs/:id）：实时/历史运行的状态、节点时间线、输入输出、错误与日志。 */
export function RunDetailPage() {
  const { id: idParam } = useParams()
  const runId = Number(idParam)
  const validId = Number.isInteger(runId) && runId > 0

  const [reloadToken, setReloadToken] = useState(0)
  const { run, logs, connection, error } = useRunStream(validId ? runId : null, reloadToken)
  const runApprovals = useRunApprovals(run, validId ? runId : null)
  const currentUserId = useAuthStore((state) => state.user?.id ?? null)
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null)
  const [cancelling, setCancelling] = useState(false)

  // 拿到运行数据后默认选中节点（优先失败节点，其次第一个）
  useEffect(() => {
    if (!run) return
    setSelectedNodeId((current) => {
      if (current && run.nodeRuns.some((item) => item.nodeId === current)) return current
      const failed = run.nodeRuns.find((item) => item.status === 'failed')
      return failed?.nodeId ?? run.nodeRuns[0]?.nodeId ?? null
    })
  }, [run])

  const handleCancel = async () => {
    if (cancelling || !validId) return
    setCancelling(true)
    try {
      await runsApi.cancel(runId)
      toast.success('已请求取消运行')
    } catch (cancelError) {
      toast.error(getErrorMessage(cancelError, '取消运行失败'))
    } finally {
      setCancelling(false)
    }
  }

  if (!validId) {
    return (
      <div className="flex flex-col items-center gap-3 py-20 text-center">
        <CircleAlert className="h-6 w-6 text-destructive" />
        <p className="text-sm text-muted-foreground">运行不存在</p>
        <Button asChild variant="outline">
          <Link to="/runs">返回运行记录</Link>
        </Button>
      </div>
    )
  }

  if (!run) {
    if (connection === 'failed') {
      return (
        <div className="flex flex-col items-center gap-3 py-20 text-center">
          <CircleAlert className="h-6 w-6 text-destructive" />
          <p className="text-sm text-muted-foreground">{error ?? '无法加载运行详情'}</p>
          <div className="flex gap-2">
            <Button asChild variant="outline">
              <Link to="/runs">返回运行记录</Link>
            </Button>
            <Button type="button" onClick={() => setReloadToken((token) => token + 1)}>
              重试
            </Button>
          </div>
        </div>
      )
    }
    return (
      <div className="flex flex-col items-center gap-3 py-20 text-muted-foreground">
        <Loader2 className="h-6 w-6 animate-spin text-primary" />
        <p className="text-sm">正在加载运行详情…</p>
      </div>
    )
  }

  const terminal = isTerminalRunStatus(run.status)
  const selectedNodeRun = selectedNodeId
    ? run.nodeRuns.find((item) => item.nodeId === selectedNodeId) ?? null
    : null

  return (
    <div>
      <PageHeader
        title={`运行 #${run.id}`}
        description={run.workflowName}
        actions={
          <>
            <Button asChild variant="outline">
              <Link to="/runs" data-testid="run-detail-back">
                <ArrowLeft />
                返回运行记录
              </Link>
            </Button>
            {!terminal ? (
              <Button
                type="button"
                variant="outline"
                onClick={() => void handleCancel()}
                disabled={cancelling}
                data-testid="run-detail-cancel"
              >
                {cancelling ? <Loader2 className="animate-spin" /> : <Square />}
                取消运行
              </Button>
            ) : null}
          </>
        }
      />

      {error ? (
        <div className="mb-4 flex items-center justify-between gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm text-amber-800 dark:text-amber-200">
          <span>{error}</span>
          <Button type="button" variant="outline" size="sm" onClick={() => setReloadToken((t) => t + 1)}>
            重试
          </Button>
        </div>
      ) : null}

      {run.errorCode ? (
        <div
          role="alert"
          className="mb-4 rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-sm text-destructive"
          data-testid="run-error"
        >
          <span className="font-mono font-medium">{run.errorCode}</span>：{run.errorMessage ?? ''}
        </div>
      ) : null}

      {runApprovals.approvals.length > 0 ? (
        <section
          className="mb-4 space-y-2 rounded-lg border border-amber-500/40 bg-card p-4"
          data-testid="run-approval-section"
          aria-label="待审批"
        >
          <h2 className="text-sm font-medium">待审批（{runApprovals.approvals.length}）</h2>
          {runApprovals.error ? (
            <p className="text-xs text-amber-700 dark:text-amber-300">{runApprovals.error}</p>
          ) : null}
          {runApprovals.approvals.map((approval) => (
            <ApprovalCard
              key={approval.id}
              approval={approval}
              testIdPrefix="run-approval"
              onDecided={() => {
                runApprovals.refresh()
                setReloadToken((token) => token + 1)
              }}
              onStale={runApprovals.refresh}
            />
          ))}
        </section>
      ) : null}

      {/* 基本信息 */}
      <section className="mb-4 rounded-lg border bg-card p-4" aria-label="运行信息">
        <div className="flex flex-wrap items-center gap-2">
          <RunStatusBadge status={run.status} />
          {!terminal && CONNECTION_TEXT[connection] ? (
            <span
              className="text-xs text-muted-foreground"
              data-testid="run-detail-connection"
              data-connection={connection}
            >
              {CONNECTION_TEXT[connection]}
            </span>
          ) : null}
        </div>
        <dl className="mt-3 grid grid-cols-2 gap-x-6 gap-y-3 md:grid-cols-4">
          <MetaItem label="运行模式">{RUN_MODE_LABEL[run.runMode]}</MetaItem>
          <MetaItem label="触发来源">{TRIGGER_SOURCE_LABEL[run.triggerSource]}</MetaItem>
          <MetaItem label="工作流版本">
            {run.workflowVersionId !== null ? `版本 #${run.workflowVersionId}` : '草稿（调试运行）'}
          </MetaItem>
          <MetaItem label="触发用户">用户 #{run.triggeredBy}</MetaItem>
          <MetaItem label="创建时间">{formatDateTime(run.createdAt)}</MetaItem>
          <MetaItem label="开始时间">{formatDateTime(run.startedAt)}</MetaItem>
          <MetaItem label="结束时间">{formatDateTime(run.finishedAt)}</MetaItem>
          <MetaItem label="执行耗时">{formatDuration(run.durationMs)}</MetaItem>
        </dl>
      </section>

      {/* 运行结果（优先展示渲染后的 Markdown / 元信息） */}
      <section
        className="mb-4 rounded-lg border bg-card p-4"
        aria-label="运行结果"
        data-testid="run-result-section"
      >
        <h2 className="mb-2 text-sm font-medium">运行结果</h2>
        {run.output !== undefined && run.output !== null ? (
          <ResultView
            value={run.output}
            testId="run-output"
            runId={run.id}
            currentUserId={currentUserId}
            triggeredBy={run.triggeredBy}
          />
        ) : (
          <p className="text-xs text-muted-foreground">
            {terminal ? '该运行没有输出' : '运行结束后展示最终输出'}
          </p>
        )}
      </section>

      {/* 运行输入 */}
      <section className="mb-4 rounded-lg border bg-card p-4">
        <h2 className="mb-2 text-sm font-medium">运行输入</h2>
        <JsonView value={run.input} testId="run-input" />
      </section>

      {/* 节点执行 */}
      <section className="mb-4 rounded-lg border bg-card" aria-label="节点执行">
        <header className="flex items-center justify-between border-b px-4 py-2.5">
          <h2 className="text-sm font-medium">节点执行</h2>
          <span className="text-xs text-muted-foreground">{run.nodeRuns.length} 个节点记录</span>
        </header>
        {run.nodeRuns.length === 0 ? (
          <p className="px-4 py-6 text-center text-sm text-muted-foreground">暂无节点执行记录</p>
        ) : (
          <div className="grid min-h-[260px] md:grid-cols-[260px_1fr]">
            <ul className="max-h-[420px] space-y-1 overflow-y-auto border-b p-2 md:border-b-0 md:border-r">
              {run.nodeRuns.map((nodeRun) => {
                const selected = nodeRun.nodeId === selectedNodeId
                return (
                  <li key={`${nodeRun.nodeId}-${nodeRun.id}`}>
                    <button
                      type="button"
                      onClick={() => setSelectedNodeId(nodeRun.nodeId)}
                      data-testid={`run-node-${nodeRun.nodeId}`}
                      data-status={nodeRun.status}
                      className={cn(
                        'w-full rounded-md px-2.5 py-2 text-left transition-colors hover:bg-accent',
                        selected && 'bg-primary/10 ring-1 ring-primary/40',
                      )}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="min-w-0 truncate text-sm font-medium">{nodeRun.nodeName}</span>
                        <NodeRunStatusBadge status={nodeRun.status} className="!px-1.5 !py-0 !text-[10px]" />
                      </div>
                      <div className="mt-0.5 flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                        <span className="truncate font-mono">{nodeRun.nodeId}</span>
                        <span className="shrink-0 tabular-nums">
                          {nodeRun.durationMs !== undefined && nodeRun.durationMs !== null
                            ? formatDuration(nodeRun.durationMs)
                            : '—'}
                        </span>
                      </div>
                    </button>
                  </li>
                )
              })}
            </ul>

            <div className="min-w-0 space-y-3 p-4" data-testid="run-node-detail">
              {selectedNodeRun ? (
                <>
                  <div className="flex flex-wrap items-center gap-2">
                    <p className="text-sm font-medium">{selectedNodeRun.nodeName}</p>
                    <span className="font-mono text-xs text-muted-foreground">{selectedNodeRun.nodeId}</span>
                    <NodeRunStatusBadge status={selectedNodeRun.status} />
                  </div>
                  <div className="flex flex-wrap gap-x-5 gap-y-1 text-xs text-muted-foreground">
                    <span>尝试次数：{selectedNodeRun.attempt}</span>
                    <span>耗时：{formatDuration(selectedNodeRun.durationMs)}</span>
                    <span>开始：{formatDateTime(selectedNodeRun.startedAt)}</span>
                    <span>结束：{formatDateTime(selectedNodeRun.finishedAt)}</span>
                    {selectedNodeRun.outputTruncated ? <span className="text-amber-600">输出已截断</span> : null}
                  </div>

                  {selectedNodeRun.errorCode ? (
                    <div
                      role="alert"
                      className="rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-xs text-destructive"
                    >
                      <span className="font-mono font-medium">{selectedNodeRun.errorCode}</span>：
                      {selectedNodeRun.errorMessage ?? ''}
                    </div>
                  ) : null}

                  <div className="grid gap-3 lg:grid-cols-2">
                    <div>
                      <p className="mb-1 text-xs font-medium text-muted-foreground">输入（input）</p>
                      <JsonView value={selectedNodeRun.input} testId="run-node-input" />
                    </div>
                    <div>
                      <p className="mb-1 text-xs font-medium text-muted-foreground">输出（output）</p>
                      {selectedNodeRun.nodeType === 'agent' ? (
                        <div className="mb-2">
                          <AgentOutputSummary
                            output={selectedNodeRun.output}
                            testId="run-agent-output-summary"
                          />
                        </div>
                      ) : null}
                      <JsonView value={selectedNodeRun.output} testId="run-node-output" />
                    </div>
                  </div>
                </>
              ) : (
                <p className="text-sm text-muted-foreground">在左侧选择一个节点查看详情</p>
              )}
            </div>
          </div>
        )}
      </section>

      {/* 日志 */}
      <section className="rounded-lg border bg-card p-4" aria-label="运行日志">
        <div className="mb-2 flex items-center justify-between">
          <h2 className="text-sm font-medium">运行日志</h2>
          <span className="text-xs text-muted-foreground">{logs.length} 条</span>
        </div>
        <RunLogList logs={logs} autoScroll className="max-h-80" testId="run-logs" />
      </section>
    </div>
  )
}
