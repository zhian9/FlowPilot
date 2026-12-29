import type { NodeRunStatus, RunMode, RunStatus, TriggerSource } from '@/api'
import { Badge, type BadgeProps } from '@/components/ui/badge'
import { cn } from '@/lib/utils'

type BadgeVariant = NonNullable<BadgeProps['variant']>

export const RUN_STATUS_LABEL: Record<RunStatus, string> = {
  pending: '等待中',
  running: '运行中',
  succeeded: '成功',
  failed: '失败',
  canceled: '已取消',
  timed_out: '已超时',
}

export const RUN_STATUS_VARIANT: Record<RunStatus, BadgeVariant> = {
  pending: 'outline',
  running: 'info',
  succeeded: 'success',
  failed: 'destructive',
  canceled: 'secondary',
  timed_out: 'warning',
}

export const NODE_RUN_STATUS_LABEL: Record<NodeRunStatus, string> = {
  pending: '等待中',
  running: '运行中',
  succeeded: '成功',
  failed: '失败',
  skipped: '已跳过',
  canceled: '已取消',
}

export const NODE_RUN_STATUS_VARIANT: Record<NodeRunStatus, BadgeVariant> = {
  pending: 'outline',
  running: 'info',
  succeeded: 'success',
  failed: 'destructive',
  skipped: 'secondary',
  canceled: 'secondary',
}

export const RUN_MODE_LABEL: Record<RunMode, string> = {
  debug: '调试运行',
  published: '发布运行',
}

export const TRIGGER_SOURCE_LABEL: Record<TriggerSource, string> = {
  web_debug: 'Web 调试',
  web_published: 'Web 已发布',
  miniprogram: '微信小程序',
}

export function isTerminalRunStatus(status: RunStatus): boolean {
  return status === 'succeeded' || status === 'failed' || status === 'canceled' || status === 'timed_out'
}

interface StatusBadgeProps {
  status: RunStatus
  className?: string
}

export function RunStatusBadge({ status, className }: StatusBadgeProps) {
  return (
    <Badge variant={RUN_STATUS_VARIANT[status]} className={cn('gap-1', className)} data-run-status={status}>
      {status === 'running' ? (
        <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-current" aria-hidden="true" />
      ) : null}
      {RUN_STATUS_LABEL[status]}
    </Badge>
  )
}

interface NodeStatusBadgeProps {
  status: NodeRunStatus
  className?: string
}

export function NodeRunStatusBadge({ status, className }: NodeStatusBadgeProps) {
  return (
    <Badge variant={NODE_RUN_STATUS_VARIANT[status]} className={cn('gap-1', className)} data-node-status={status}>
      {status === 'running' ? (
        <span className="h-1.5 w-1.5 animate-pulse rounded-full bg-current" aria-hidden="true" />
      ) : null}
      {NODE_RUN_STATUS_LABEL[status]}
    </Badge>
  )
}
