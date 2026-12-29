import { cn } from '@/lib/utils'

/** 超过 64KB 被截断的输入/输出结构：{ truncated: true, preview: string }（workflow-engine.md 7.3）。 */
export function isTruncatedPreview(value: unknown): value is { truncated: true; preview: string } {
  return (
    typeof value === 'object' &&
    value !== null &&
    (value as { truncated?: unknown }).truncated === true &&
    typeof (value as { preview?: unknown }).preview === 'string'
  )
}

interface JsonViewProps {
  value: unknown
  emptyText?: string
  className?: string
  testId?: string
}

/** 统一 JSON 展示：空值占位、截断内容提示、等宽排版。 */
export function JsonView({ value, emptyText = '—', className, testId }: JsonViewProps) {
  if (value === undefined || value === null) {
    return <p className={cn('text-xs text-muted-foreground', className)}>{emptyText}</p>
  }

  if (isTruncatedPreview(value)) {
    return (
      <div className={cn('space-y-1.5', className)} data-testid={testId}>
        <p className="text-xs text-amber-600 dark:text-amber-400">
          内容超过 64KB，已截断（下方为前 4KB 预览）
        </p>
        <pre className="max-h-72 overflow-auto whitespace-pre-wrap break-all rounded-md border bg-muted/40 p-2 font-mono text-xs leading-5">
          {value.preview}
        </pre>
      </div>
    )
  }

  let text: string
  try {
    text =
      typeof value === 'string' ? value : JSON.stringify(value, null, 2) ?? String(value)
  } catch {
    text = String(value)
  }

  return (
    <pre
      data-testid={testId}
      className={cn(
        'max-h-72 overflow-auto whitespace-pre-wrap break-all rounded-md border bg-muted/40 p-2 font-mono text-xs leading-5',
        className,
      )}
    >
      {text}
    </pre>
  )
}
