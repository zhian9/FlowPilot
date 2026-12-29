interface AgentOutputSummaryProps {
  output: unknown
  testId?: string
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/**
 * agent 节点输出的关键字段摘要（workflow-engine.md 4.7 / 7.3）：
 * { text, iterations, toolCallCount }。完整输出仍由下方 JsonView 展示。
 */
export function AgentOutputSummary({ output, testId }: AgentOutputSummaryProps) {
  if (!isRecord(output)) return null
  const hasAny =
    typeof output.text === 'string' ||
    typeof output.iterations === 'number' ||
    typeof output.toolCallCount === 'number'
  if (!hasAny) return null

  const text = typeof output.text === 'string' ? output.text : ''
  const iterations = typeof output.iterations === 'number' ? output.iterations : null
  const toolCallCount = typeof output.toolCallCount === 'number' ? output.toolCallCount : null

  return (
    <div
      className="space-y-1.5 rounded-md border bg-muted/20 px-2.5 py-2"
      data-testid={testId}
    >
      <p className="text-[11px] font-medium text-muted-foreground">Agent 输出摘要</p>
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs" data-testid={testId ? `${testId}-meta` : undefined}>
        <span>
          模型轮数（iterations）：
          <span className="font-mono">{iterations ?? '—'}</span>
        </span>
        <span>
          工具调用次数（toolCallCount）：
          <span className="font-mono">{toolCallCount ?? '—'}</span>
        </span>
      </div>
      <div className="space-y-0.5">
        <p className="text-[11px] text-muted-foreground">最终文本（text）</p>
        <p
          className="max-h-36 overflow-auto whitespace-pre-wrap break-words rounded border bg-background px-2 py-1 text-xs"
          data-testid={testId ? `${testId}-text` : undefined}
        >
          {text || '—'}
        </p>
      </div>
    </div>
  )
}
