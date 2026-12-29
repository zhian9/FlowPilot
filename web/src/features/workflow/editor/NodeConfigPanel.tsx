import { Info, Trash2 } from 'lucide-react'
import { useMemo } from 'react'

import type { WorkflowDetail } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'

import {
  DEFINITION_LIMITS,
  NODE_TYPE_META,
  getVariableGroups,
  type NodeType,
} from '../definition'
import { Field, getNumberHint, NumberInput, Section } from './forms/common'
import { NodeTypeForm } from './forms'
import { NODE_VISUAL_META } from './nodes/WorkflowNodes'
import { useEditorStore } from './store'

interface NodeConfigPanelProps {
  workflow: WorkflowDetail | null
}

function typeLabel(kind: NodeType | 'unknown', originalType?: string): string {
  return kind === 'unknown' ? `未知类型（${originalType ?? 'unknown'}）` : NODE_TYPE_META[kind].label
}

/** 右侧面板：选中节点时展示通用字段 + 按类型的配置表单 + 执行设置；选中边时展示边信息；未选中时展示工作流概览。 */
export function NodeConfigPanel({ workflow }: NodeConfigPanelProps) {
  const nodes = useEditorStore((state) => state.nodes)
  const edges = useEditorStore((state) => state.edges)
  const selectedNodeId = useEditorStore((state) => state.selectedNodeId)
  const selectedEdgeId = useEditorStore((state) => state.selectedEdgeId)
  const revision = useEditorStore((state) => state.revision)
  const nodeErrorsMap = useEditorStore((state) => state.validation.nodeErrors)
  const updateNode = useEditorStore((state) => state.updateNode)
  const deleteNode = useEditorStore((state) => state.deleteNode)
  const deleteEdge = useEditorStore((state) => state.deleteEdge)

  const selectedNode = selectedNodeId
    ? nodes.find((node) => node.id === selectedNodeId) ?? null
    : null
  const selectedEdge = selectedEdgeId
    ? edges.find((edge) => edge.id === selectedEdgeId) ?? null
    : null

  // 变量选择器候选：按当前选中节点计算祖先节点 + run（end 节点只保留支配该 end 的祖先）
  const variables = useMemo(() => {
    if (!selectedNodeId) return []
    const graphNodes = nodes.map((node) => ({
      id: node.id,
      type:
        node.data.kind === 'unknown'
          ? (node.data.originalType ?? 'unknown')
          : node.data.kind,
      config: node.data.config,
    }))
    const graphEdges = edges.map((edge) => ({ source: edge.source, target: edge.target }))
    return getVariableGroups(selectedNodeId, graphNodes, graphEdges)
  }, [edges, nodes, selectedNodeId])

  if (selectedNode) {
    const { id, data } = selectedNode
    const errors = nodeErrorsMap[id] ?? []
    const visual = NODE_VISUAL_META[data.kind]
    const Icon = visual.icon
    const meta = data.kind === 'unknown' ? null : NODE_TYPE_META[data.kind]
    const supportsRetry = Boolean(meta?.supportsRetry)
    const timeoutMs = typeof data.timeoutMs === 'number' ? data.timeoutMs : undefined
    const retry = data.retry

    return (
      <div className="space-y-4 p-4">
        <div>
          <p className="text-xs font-medium text-muted-foreground">节点配置</p>
          <div className="mt-2 flex items-center gap-2">
            <span
              className={`flex h-7 w-7 shrink-0 items-center justify-center rounded-md ${visual.iconClassName}`}
            >
              <Icon className="h-4 w-4" />
            </span>
            <div className="min-w-0">
              <p className="truncate text-sm font-medium">{typeLabel(data.kind, data.originalType)}</p>
              <p className="truncate font-mono text-[11px] text-muted-foreground">{id}</p>
            </div>
          </div>
        </div>

        {errors.length > 0 ? (
          <div
            role="alert"
            className="space-y-1 rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-xs text-destructive"
            data-testid="node-error-list"
          >
            {errors.map((error, index) => (
              <p key={`${error.code}-${index}`}>
                <span className="font-mono font-medium">{error.code}</span>：{error.message}
              </p>
            ))}
          </div>
        ) : null}

        <div className="space-y-2">
          <Label htmlFor="editor-node-name" className="text-xs">
            节点名称
          </Label>
          <Input
            id="editor-node-name"
            value={data.name ?? ''}
            maxLength={DEFINITION_LIMITS.MAX_NODE_NAME_LENGTH}
            placeholder="例如：生成回答（缺省使用类型默认名）"
            onChange={(event) => updateNode(id, { name: event.target.value })}
            data-testid="editor-node-name"
          />
          <p className="text-xs text-muted-foreground">显示名，1～50 个字符；留空时使用类型默认名。</p>
        </div>

        <NodeTypeForm node={selectedNode} variables={variables} />

        <Section title="执行设置">
          <Field
            label="节点超时（timeoutMs）"
            htmlFor="node-timeout-ms"
            error={getNumberHint(timeoutMs, {
              min: DEFINITION_LIMITS.MIN_TIMEOUT_MS,
              max: DEFINITION_LIMITS.MAX_TIMEOUT_MS,
              integer: true,
              label: 'timeoutMs',
            })}
            hint={`1000～300000 毫秒；留空使用类型默认值（${meta?.defaultTimeoutMs ?? '—'}ms）`}
          >
            <NumberInput
              id="node-timeout-ms"
              testId="node-timeout-ms"
              value={timeoutMs}
              onChange={(value) => updateNode(id, { timeoutMs: value })}
              min={DEFINITION_LIMITS.MIN_TIMEOUT_MS}
              max={DEFINITION_LIMITS.MAX_TIMEOUT_MS}
              step={1000}
              placeholder={meta ? `默认 ${meta.defaultTimeoutMs}` : '默认'}
            />
          </Field>

          {supportsRetry ? (
            <div className="space-y-2.5 rounded-md border p-2.5">
              <div className="flex items-start justify-between gap-3">
                <div>
                  <p className="text-sm font-medium">失败后重试</p>
                  <p className="mt-0.5 text-xs text-muted-foreground">
                    仅对可重试错误（网络、超时、429/5xx）按指数退避重试；仅 llm / agent / http / knowledge 支持
                  </p>
                </div>
                <Switch
                  id="node-retry-enabled"
                  data-testid="node-retry-enabled"
                  checked={retry !== undefined}
                  onCheckedChange={(checked) =>
                    updateNode(id, {
                      retry: checked
                        ? {
                            maxAttempts: DEFINITION_LIMITS.DEFAULT_RETRY_MAX_ATTEMPTS + 1,
                            backoffMs: DEFINITION_LIMITS.DEFAULT_RETRY_BACKOFF_MS,
                          }
                        : undefined,
                    })
                  }
                />
              </div>
              {retry ? (
                <div className="grid grid-cols-2 gap-2">
                  <Field
                    label="最大尝试次数"
                    htmlFor="node-retry-max-attempts"
                    error={getNumberHint(retry.maxAttempts, {
                      min: DEFINITION_LIMITS.MIN_RETRY_ATTEMPTS,
                      max: DEFINITION_LIMITS.MAX_RETRY_ATTEMPTS,
                      integer: true,
                      label: 'maxAttempts',
                    })}
                    hint="1～3（含首次执行）"
                  >
                    <NumberInput
                      id="node-retry-max-attempts"
                      testId="node-retry-max-attempts"
                      value={retry.maxAttempts}
                      onChange={(value) =>
                        updateNode(id, {
                          retry: {
                            ...retry,
                            maxAttempts: value ?? DEFINITION_LIMITS.DEFAULT_RETRY_MAX_ATTEMPTS,
                          },
                        })
                      }
                      min={DEFINITION_LIMITS.MIN_RETRY_ATTEMPTS}
                      max={DEFINITION_LIMITS.MAX_RETRY_ATTEMPTS}
                      step={1}
                    />
                  </Field>
                  <Field
                    label="退避基数（ms）"
                    htmlFor="node-retry-backoff-ms"
                    error={getNumberHint(retry.backoffMs, {
                      min: DEFINITION_LIMITS.MIN_RETRY_BACKOFF_MS,
                      max: DEFINITION_LIMITS.MAX_RETRY_BACKOFF_MS,
                      integer: true,
                      label: 'backoffMs',
                    })}
                    hint="100～5000；第 n 次重试等待 backoffMs×2^(n-1)"
                  >
                    <NumberInput
                      id="node-retry-backoff-ms"
                      testId="node-retry-backoff-ms"
                      value={retry.backoffMs}
                      onChange={(value) =>
                        updateNode(id, {
                          retry: {
                            ...retry,
                            backoffMs: value ?? DEFINITION_LIMITS.DEFAULT_RETRY_BACKOFF_MS,
                          },
                        })
                      }
                      min={DEFINITION_LIMITS.MIN_RETRY_BACKOFF_MS}
                      max={DEFINITION_LIMITS.MAX_RETRY_BACKOFF_MS}
                      step={100}
                    />
                  </Field>
                </div>
              ) : null}
            </div>
          ) : (
            <p className="flex items-start gap-1.5 text-xs text-muted-foreground">
              <Info className="mt-0.5 h-3.5 w-3.5 shrink-0" />
              {typeLabel(data.kind, data.originalType)} 节点不支持重试配置。
            </p>
          )}
        </Section>

        <details className="rounded-md border bg-muted/20 px-3 py-2 text-xs">
          <summary className="cursor-pointer select-none text-muted-foreground">查看当前节点 JSON</summary>
          <pre className="mt-2 max-h-56 overflow-auto font-mono text-[11px] leading-5">
            {JSON.stringify(
              {
                id,
                type: data.kind === 'unknown' ? data.originalType : data.kind,
                name: data.name,
                timeoutMs: data.timeoutMs,
                retry: data.retry,
                config: data.config,
              },
              null,
              2,
            )}
          </pre>
        </details>

        <Button
          type="button"
          variant="outline"
          className="w-full text-destructive hover:bg-destructive/10 hover:text-destructive"
          onClick={() => deleteNode(id)}
          data-testid="editor-delete-node"
        >
          <Trash2 />
          删除节点
        </Button>
      </div>
    )
  }

  if (selectedEdge) {
    return (
      <div className="space-y-5 p-4">
        <div>
          <p className="text-xs font-medium text-muted-foreground">连线</p>
          <p className="mt-1 font-mono text-xs text-muted-foreground">{selectedEdge.id}</p>
        </div>
        <dl className="space-y-2 text-sm">
          <div className="flex justify-between gap-3">
            <dt className="text-muted-foreground">起点</dt>
            <dd className="truncate font-mono text-xs">{selectedEdge.source}</dd>
          </div>
          <div className="flex justify-between gap-3">
            <dt className="text-muted-foreground">起点 handle</dt>
            <dd className="font-mono text-xs">{selectedEdge.sourceHandle ?? '—'}</dd>
          </div>
          <div className="flex justify-between gap-3">
            <dt className="text-muted-foreground">终点</dt>
            <dd className="truncate font-mono text-xs">{selectedEdge.target}</dd>
          </div>
          <div className="flex justify-between gap-3">
            <dt className="text-muted-foreground">终点 handle</dt>
            <dd className="font-mono text-xs">{selectedEdge.targetHandle ?? '—'}</dd>
          </div>
        </dl>
        <Button
          type="button"
          variant="outline"
          className="w-full text-destructive hover:bg-destructive/10 hover:text-destructive"
          onClick={() => deleteEdge(selectedEdge.id)}
          data-testid="editor-delete-edge"
        >
          <Trash2 />
          删除连线
        </Button>
      </div>
    )
  }

  return (
    <div className="space-y-5 p-4">
      <div>
        <p className="text-xs font-medium text-muted-foreground">工作流信息</p>
        <p className="mt-1 text-sm font-medium">{workflow?.name ?? '—'}</p>
        {workflow?.description ? (
          <p className="mt-1 text-xs text-muted-foreground">{workflow.description}</p>
        ) : null}
        <div className="mt-2 flex flex-wrap items-center gap-1.5">
          {workflow?.status === 'published' ? (
            <Badge variant="success">已发布 v{workflow.publishedVersion ?? '?'}</Badge>
          ) : (
            <Badge variant="secondary">草稿</Badge>
          )}
          <Badge variant="outline">修订 r{revision ?? workflow?.draftRevision ?? '—'}</Badge>
        </div>
      </div>

      <div className="grid grid-cols-2 gap-2 text-sm">
        <div className="rounded-md border px-3 py-2">
          <p className="text-xs text-muted-foreground">节点数</p>
          <p className="mt-0.5 text-lg font-semibold tabular-nums">{nodes.length}</p>
        </div>
        <div className="rounded-md border px-3 py-2">
          <p className="text-xs text-muted-foreground">连线数</p>
          <p className="mt-0.5 text-lg font-semibold tabular-nums">{edges.length}</p>
        </div>
      </div>

      <div className="space-y-1.5 rounded-md bg-muted/40 px-3 py-2.5 text-xs leading-5 text-muted-foreground">
        <p className="font-medium text-foreground">操作提示</p>
        <p>· 点击左侧节点面板添加节点，或拖拽到画布指定位置</p>
        <p>· 从节点右侧圆点拖到目标节点左侧圆点建立连线；条件节点有「是 / 否」两个分支</p>
        <p>· 选中节点后在右侧配置参数；点击画布空白处取消选中</p>
        <p>· 修改后 2 秒自动保存，也可点击工具栏「保存」或按 Ctrl+S</p>
        <p>· 点击「校验」检查画布；点击「调试」输入参数并实时查看节点状态</p>
      </div>
    </div>
  )
}
