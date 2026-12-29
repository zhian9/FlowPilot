import { useEffect, useRef } from 'react'

import type { RunLog, RunLogLevel } from '@/api'
import { cn } from '@/lib/utils'

const LEVEL_CLASS: Record<RunLogLevel, string> = {
  debug: 'text-muted-foreground',
  info: 'text-info',
  warn: 'text-amber-600 dark:text-amber-400',
  error: 'text-destructive',
}

function formatLogTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  const pad = (value: number, length = 2) => String(value).padStart(length, '0')
  return `${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}.${pad(date.getMilliseconds(), 3)}`
}

interface RunLogListProps {
  logs: RunLog[]
  emptyText?: string
  className?: string
  autoScroll?: boolean
  testId?: string
}

/** 运行日志列表（等宽、按级别着色）。 */
export function RunLogList({
  logs,
  emptyText = '暂无日志',
  className,
  autoScroll = false,
  testId,
}: RunLogListProps) {
  const containerRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    if (!autoScroll) return
    const container = containerRef.current
    if (container) {
      container.scrollTop = container.scrollHeight
    }
  }, [autoScroll, logs.length])

  if (logs.length === 0) {
    return <p className={cn('text-xs text-muted-foreground', className)}>{emptyText}</p>
  }

  return (
    <div
      ref={containerRef}
      className={cn('space-y-1 overflow-auto font-mono text-xs leading-5', className)}
      data-testid={testId}
    >
      {logs.map((log) => (
        <div key={log.id} className="flex items-start gap-2 rounded px-1 py-0.5 hover:bg-muted/40">
          <span className="shrink-0 text-muted-foreground">{formatLogTime(log.createdAt)}</span>
          <span className={cn('w-10 shrink-0 uppercase', LEVEL_CLASS[log.level])}>{log.level}</span>
          {log.nodeId ? <span className="shrink-0 text-muted-foreground">[{log.nodeId}]</span> : null}
          <span className="min-w-0 whitespace-pre-wrap break-all">
            {log.message}
            {log.fields && Object.keys(log.fields).length > 0 ? (
              <span className="ml-1 text-muted-foreground">{JSON.stringify(log.fields)}</span>
            ) : null}
          </span>
        </div>
      ))}
    </div>
  )
}
