import { CheckCircle2, Loader2, Pencil, Trash2, XCircle, Zap } from 'lucide-react'

import type { ModelConfig, ModelConfigTestResult } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'

import { MODEL_KIND_LABEL, MODEL_PROVIDER_LABEL } from './constants'

export type ModelTestState =
  | { status: 'testing' }
  | { status: 'done'; result?: ModelConfigTestResult; requestError?: string }

interface ModelConfigTableProps {
  items: ModelConfig[]
  testStates: Record<number, ModelTestState>
  onTest: (config: ModelConfig) => void
  onEdit: (config: ModelConfig) => void
  onDelete: (config: ModelConfig) => void
}

function TestCell({ state }: { state: ModelTestState | undefined }) {
  if (!state) {
    return <span className="text-xs text-muted-foreground">未测试</span>
  }
  if (state.status === 'testing') {
    return (
      <span className="inline-flex items-center gap-1.5 text-xs text-info">
        <Loader2 className="h-3.5 w-3.5 animate-spin" />
        测试中…
      </span>
    )
  }
  if (state.requestError) {
    return (
      <span
        className="inline-flex max-w-[220px] items-start gap-1.5 text-xs text-destructive"
        title={state.requestError}
      >
        <XCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
        <span className="break-words">请求失败：{state.requestError}</span>
      </span>
    )
  }
  const result = state.result
  if (!result) return null
  if (result.ok) {
    return (
      <span className="inline-flex items-center gap-1.5 text-xs text-success">
        <CheckCircle2 className="h-3.5 w-3.5 shrink-0" />
        连接正常 · {result.latencyMs}ms
      </span>
    )
  }
  return (
    <span
      className="inline-flex max-w-[240px] items-start gap-1.5 text-xs text-destructive"
      title={result.error}
    >
      <XCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
      <span className="break-words">
        失败：{result.error || '未知错误'}
        <span className="ml-1 text-muted-foreground">· {result.latencyMs}ms</span>
      </span>
    </span>
  )
}

/** 模型配置列表（桌面表格）。 */
export function ModelConfigTable({
  items,
  testStates,
  onTest,
  onEdit,
  onDelete,
}: ModelConfigTableProps) {
  return (
    <div className="overflow-x-auto rounded-lg border bg-card">
      <table className="w-full min-w-[900px] text-sm">
        <thead>
          <tr className="border-b bg-muted/40 text-left text-xs text-muted-foreground">
            <th className="px-4 py-2.5 font-medium">名称</th>
            <th className="px-4 py-2.5 font-medium">类型</th>
            <th className="px-4 py-2.5 font-medium">模型与地址</th>
            <th className="px-4 py-2.5 font-medium">API Key</th>
            <th className="px-4 py-2.5 font-medium">维度</th>
            <th className="px-4 py-2.5 font-medium">连通性</th>
            <th className="px-4 py-2.5 text-right font-medium">操作</th>
          </tr>
        </thead>
        <tbody>
          {items.map((config) => {
            const state = testStates[config.id]
            const testing = state?.status === 'testing'
            return (
              <tr key={config.id} className="border-b last:border-b-0 hover:bg-muted/20">
                <td className="px-4 py-3 align-top">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="font-medium">{config.name}</span>
                    {config.isDefault ? <Badge>默认</Badge> : null}
                  </div>
                  <p className="mt-0.5 text-xs text-muted-foreground">ID {config.id}</p>
                </td>
                <td className="px-4 py-3 align-top">
                  <Badge variant="outline">{MODEL_KIND_LABEL[config.kind]}</Badge>
                  <p className="mt-1 text-xs text-muted-foreground">
                    {MODEL_PROVIDER_LABEL[config.provider]}
                  </p>
                </td>
                <td className="px-4 py-3 align-top">
                  <p className="font-mono text-xs text-foreground">{config.model}</p>
                  <p
                    className="mt-1 max-w-[240px] truncate font-mono text-xs text-muted-foreground"
                    title={config.baseUrl}
                  >
                    {config.baseUrl}
                  </p>
                </td>
                <td className="px-4 py-3 align-top">
                  <span className="font-mono text-xs">{config.apiKeyMasked}</span>
                </td>
                <td className="px-4 py-3 align-top text-xs tabular-nums">
                  {config.dimensions !== null ? config.dimensions : '—'}
                </td>
                <td className="px-4 py-3 align-top">
                  <TestCell state={state} />
                </td>
                <td className="px-4 py-3 align-top">
                  <div className="flex items-center justify-end gap-1">
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => onTest(config)}
                      disabled={testing}
                      title="测试连通性"
                      data-testid={`model-test-${config.id}`}
                    >
                      {testing ? <Loader2 className="animate-spin" /> : <Zap />}
                      测试
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => onEdit(config)}
                      title="编辑"
                      data-testid={`model-edit-${config.id}`}
                    >
                      <Pencil />
                      编辑
                    </Button>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                      onClick={() => onDelete(config)}
                      title="删除"
                      data-testid={`model-delete-${config.id}`}
                    >
                      <Trash2 />
                      删除
                    </Button>
                  </div>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
