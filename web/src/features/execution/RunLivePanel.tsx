import { ArrowRight, Loader2, Square } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { toast } from 'sonner'

import { getErrorMessage, runsApi } from '@/api'
import { ApprovalCard } from '@/features/approvals/ApprovalCard'
import { Button } from '@/components/ui/button'
import { formatDateTime, formatDuration } from '@/lib/format'
import { useAuthStore } from '@/stores/auth'
import { cn } from '@/lib/utils'

import { ResultView } from './ResultView'
import { RunLogList } from './RunLogList'
import { NodeRunStatusBadge, RunStatusBadge, isTerminalRunStatus } from './status'
import { useRunApprovals } from './useRunApprovals'
import { useRunStream } from './useRunStream'

interface RunLivePanelProps {
  runId: number
  className?: string
}

const CONNECTION_LABEL: Record<string, string> = {
  idle: '',
  connecting: '连接中…',
  sse: '实时更新（SSE）',
  polling: '轮询更新（1s）',
  closed: '已结束',
  failed: '连接失败',
}

/** 运行实时进度面板（用于已发布工作流运行端）：状态、节点进度、取消、最终输出/错误、日志。 */
export function RunLivePanel({ runId, className }: RunLivePanelProps) {
  const [reloadToken, setReloadToken] = useState(0)
  const { run, logs, connection, error } = useRunStream(runId, reloadToken)
  const runApprovals = useRunApprovals(run, runId)
  const currentUserId = useAuthStore((state) => state.user?.id ?? null)
  const [cancelling, setCancelling] = useState(false)

  const terminal = run ? isTerminalRunStatus(run.status) : false
  const running = run !== null && !terminal

  const handleCancel = async () => {
    if (cancelling) return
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

  return (
    <section
      className={cn('space-y-4 rounded-lg border bg-card p-4', className)}
      data-testid="run-live-panel"
      data-run-status={run?.status ?? 'loading'}
    >
      <header className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <p className="text-sm font-medium">本次运行</p>
          <span className="font-mono text-xs text-muted-foreground" data-testid="live-run-id">
            #{runId}
          </span>
          {run ? <RunStatusBadge status={run.status} /> : null}
          <span className="text-xs text-muted-foreground" data-testid="live-connection" data-connection={connection}>
            {CONNECTION_LABEL[connection] ?? connection}
          </span>
          {run?.durationMs !== undefined && run?.durationMs !== null ? (
            <span className="text-xs tabular-nums text-muted-foreground">
              耗时 {formatDuration(run.durationMs)}
            </span>
          ) : null}
        </div>
        <div className="flex items-center gap-2">
          {running ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => void handleCancel()}
              disabled={cancelling}
              data-testid="live-cancel"
            >
              {cancelling ? <Loader2 className="animate-spin" /> : <Square />}
              取消运行
            </Button>
          ) : null}
          <Button asChild variant="outline" size="sm">
            <Link to={`/runs/${runId}`} data-testid="live-open-detail">
              查看运行详情
              <ArrowRight />
            </Link>
          </Button>
        </div>
      </header>

      {error ? (
        <div className="flex items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive">
          <span>{error}</span>
          <Button type="button" variant="outline" size="sm" onClick={() => setReloadToken((t) => t + 1)}>
            重试
          </Button>
        </div>
      ) : null}

      {!run ? (
        <p className="flex items-center gap-2 text-sm text-muted-foreground">
          <Loader2 className="h-4 w-4 animate-spin" />
          正在获取运行状态…
        </p>
      ) : (
        <>
          {run.errorCode ? (
            <div
              role="alert"
              className="rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-sm text-destructive"
              data-testid="live-run-error"
            >
              <span className="font-mono font-medium">{run.errorCode}</span>：{run.errorMessage ?? ''}
            </div>
          ) : null}

          {runApprovals.approvals.length > 0 ? (
            <section
              className="space-y-2 rounded-md border border-amber-500/40 bg-amber-500/5 p-3"
              data-testid="live-approval-section"
              aria-label="待审批"
            >
              <p className="text-sm font-medium">待审批（{runApprovals.approvals.length}）</p>
              {runApprovals.approvals.map((approval) => (
                <ApprovalCard
                  key={approval.id}
                  approval={approval}
                  testIdPrefix="live-approval"
                  onDecided={() => {
                    runApprovals.refresh()
                    setReloadToken((token) => token + 1)
                  }}
                  onStale={runApprovals.refresh}
                />
              ))}
            </section>
          ) : null}

          <div>
            <p className="mb-2 text-xs font-medium text-muted-foreground">节点进度</p>
            {run.nodeRuns.length === 0 ? (
              <p className="text-xs text-muted-foreground">运行尚未开始执行节点…</p>
            ) : (
              <ul className="grid gap-2 sm:grid-cols-2" data-testid="live-node-list">
                {run.nodeRuns.map((nodeRun) => (
                  <li
                    key={`${nodeRun.nodeId}-${nodeRun.id}`}
                    className="flex items-center justify-between gap-2 rounded-md border px-3 py-2"
                    data-testid={`live-node-${nodeRun.nodeId}`}
                    data-status={nodeRun.status}
                  >
                    <div className="min-w-0">
                      <p className="truncate text-sm font-medium">{nodeRun.nodeName}</p>
                      <p className="truncate font-mono text-[11px] text-muted-foreground">
                        {nodeRun.nodeId}
                      </p>
                    </div>
                    <div className="flex shrink-0 items-center gap-2">
                      {nodeRun.durationMs !== undefined && nodeRun.durationMs !== null ? (
                        <span className="text-[11px] tabular-nums text-muted-foreground">
                          {formatDuration(nodeRun.durationMs)}
                        </span>
                      ) : null}
                      <NodeRunStatusBadge status={nodeRun.status} />
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </div>

          {terminal ? (
            <div className="space-y-3">
              <div>
                <p className="mb-1.5 text-xs font-medium text-muted-foreground">运行结果</p>
                {run.output !== undefined && run.output !== null ? (
                  <ResultView
                    value={run.output}
                    testId="live-run-output"
                    runId={runId}
                    currentUserId={currentUserId}
                    triggeredBy={run.triggeredBy}
                  />
                ) : (
                  <p className="text-xs text-muted-foreground">该运行没有输出</p>
                )}
              </div>
              <div>
                <p className="mb-1.5 text-xs font-medium text-muted-foreground">
                  完成时间：{formatDateTime(run.finishedAt)}
                </p>
                <p className="mb-1.5 text-xs font-medium text-muted-foreground">运行日志</p>
                <RunLogList logs={logs} className="max-h-56" testId="live-run-logs" />
              </div>
            </div>
          ) : (
            <div>
              <p className="mb-1.5 text-xs font-medium text-muted-foreground">运行日志</p>
              <RunLogList logs={logs} autoScroll className="max-h-40" testId="live-run-logs" />
            </div>
          )}
        </>
      )}
    </section>
  )
}
