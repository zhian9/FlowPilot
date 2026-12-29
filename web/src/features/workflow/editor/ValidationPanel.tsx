import { CheckCircle2, ShieldCheck, X } from 'lucide-react'
import { useMemo } from 'react'

import type { ValidationError } from '@/api'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import { graphToDefinition, resolveValidationTarget } from '../definition'
import { useEditorStore } from './store'

export interface ValidationRow {
  error: ValidationError
  nodeId: string | null
  edgeId: string | null
}

interface ValidationPanelProps {
  className?: string
  onLocate: (row: ValidationRow) => void
  onClose: () => void
}

/** 底部校验结果面板：列出错误，点击定位到对应节点 / 边；无错误时提示校验通过。 */
export function ValidationPanel({ className, onLocate, onClose }: ValidationPanelProps) {
  const nodes = useEditorStore((state) => state.nodes)
  const edges = useEditorStore((state) => state.edges)
  const validation = useEditorStore((state) => state.validation)
  const hasValidated = useEditorStore((state) => state.hasValidated)

  const rows = useMemo<ValidationRow[]>(() => {
    if (!hasValidated) return []
    const definition = graphToDefinition(nodes, edges)
    return validation.errors.map((error) => {
      const target = resolveValidationTarget(error, definition)
      return { error, nodeId: target.nodeId, edgeId: target.edgeId }
    })
  }, [edges, hasValidated, nodes, validation.errors])

  return (
    <section
      className={cn('flex min-h-0 flex-col bg-background', className)}
      aria-label="校验结果"
      data-testid="validation-panel"
    >
      <header className="flex h-9 shrink-0 items-center justify-between border-b px-3">
        <div className="flex items-center gap-2 text-sm font-medium">
          <ShieldCheck className="h-4 w-4 text-muted-foreground" />
          校验结果
          {hasValidated && rows.length > 0 ? (
            <span className="rounded bg-destructive/10 px-1.5 text-xs font-medium text-destructive">
              {rows.length}
            </span>
          ) : null}
        </div>
        <Button type="button" variant="ghost" size="icon" className="h-7 w-7" onClick={onClose} title="收起校验结果">
          <X className="h-3.5 w-3.5" />
          <span className="sr-only">收起校验结果</span>
        </Button>
      </header>

      <div className="min-h-0 flex-1 overflow-y-auto p-2">
        {!hasValidated ? (
          <p className="px-1 py-3 text-xs text-muted-foreground">
            点击工具栏的「校验」检查当前画布；保存草稿后也会展示服务端返回的校验结果。
          </p>
        ) : rows.length === 0 ? (
          <div
            className="flex items-center gap-2 rounded-md border border-success/30 bg-success/5 px-3 py-2.5 text-sm text-success"
            data-testid="validation-valid"
          >
            <CheckCircle2 className="h-4 w-4" />
            校验通过，没有发现问题
          </div>
        ) : (
          <ul className="space-y-1">
            {rows.map((row, index) => (
              <li key={`${row.error.code}-${index}`}>
                <button
                  type="button"
                  onClick={() => onLocate(row)}
                  data-testid={`validation-error-${index}`}
                  data-node-id={row.nodeId ?? undefined}
                  className="flex w-full items-start gap-2 rounded-md px-2 py-1.5 text-left transition-colors hover:bg-accent"
                >
                  <span className="mt-0.5 shrink-0 rounded border border-destructive/30 bg-destructive/5 px-1.5 py-0.5 font-mono text-[10px] font-medium leading-4 text-destructive">
                    {row.error.code}
                  </span>
                  <span className="min-w-0 flex-1 text-sm leading-5">{row.error.message}</span>
                  <span className="mt-0.5 shrink-0 font-mono text-[11px] text-muted-foreground">
                    {row.nodeId ? `节点 ${row.nodeId}` : row.edgeId ? `边 ${row.edgeId}` : '全局'}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  )
}
