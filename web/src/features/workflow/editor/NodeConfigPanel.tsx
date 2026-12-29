import { Info, Trash2 } from 'lucide-react'

import type { WorkflowDetail } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

import { NODE_TYPE_META, type NodeType } from '../definition'
import { NODE_VISUAL_META } from './nodes/WorkflowNodes'
import { useEditorStore } from './store'

interface NodeConfigPanelProps {
  workflow: WorkflowDetail | null
}

function typeLabel(kind: NodeType | 'unknown', originalType?: string): string {
  return kind === 'unknown' ? `未知类型（${originalType ?? 'unknown'}）` : NODE_TYPE_META[kind].label
}

/** 右侧面板：选中节点时展示节点信息（P2 为占位，详细配置表单在 P3 补全）；选中边时展示边信息；未选中时展示工作流概览。 */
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

  const selectedNode = selectedNodeId ? nodes.find((node) => node.id === selectedNodeId) ?? null : null
  const selectedEdge = selectedEdgeId ? edges.find((edge) => edge.id === selectedEdgeId) ?? null : null

  if (selectedNode) {
    const { id, data } = selectedNode
    const errors = nodeErrorsMap[id] ?? []
    const visual = NODE_VISUAL_META[data.kind]
    const Icon = visual.icon
    return (
      <div className="space-y-5 p-4">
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
          >
            {errors.map((error, index) => (
              <p key={`${error.code}-${index}`}>
                <span className="font-mono font-medium">{error.code}</span>：{error.message}
              </p>
            ))}
          </div>
        ) : null}

        <div className="space-y-2">
          <Label htmlFor="editor-node-name">节点名称</Label>
          <Input
            id="editor-node-name"
            value={data.name ?? ''}
            maxLength={50}
            placeholder="例如：生成回答"
            onChange={(event) => updateNode(id, { name: event.target.value })}
            data-testid="editor-node-name"
          />
          <p className="text-xs text-muted-foreground">显示名，最多 50 个字符；留空时界面使用类型默认名。</p>
        </div>

        <div className="space-y-1.5">
          <Label>节点 ID</Label>
          <div className="rounded-md border bg-muted/40 px-3 py-2 font-mono text-xs">{id}</div>
        </div>

        <div className="flex gap-2 rounded-md border border-dashed bg-muted/30 px-3 py-2.5 text-xs text-muted-foreground">
          <Info className="mt-0.5 h-3.5 w-3.5 shrink-0" />
          <span>
            {typeLabel(data.kind, data.originalType)} 的详细配置表单（输入参数、提示词、条件、请求、知识库等）将在 P3
            阶段补全。当前可编辑名称、移动位置、连线与删除。
          </span>
        </div>

        <div className="space-y-1.5">
          <Label>当前配置（只读预览）</Label>
          <pre className="max-h-64 overflow-auto rounded-md border bg-muted/40 p-2 font-mono text-[11px] leading-5">
            {JSON.stringify(data.config, null, 2)}
          </pre>
        </div>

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
        <p>· 选中节点或连线后按 Delete / Backspace 删除；点击画布空白处取消选中</p>
        <p>· 修改后 2 秒自动保存，也可点击工具栏「保存」或按 Ctrl+S</p>
        <p>· 点击「校验」检查当前画布，错误可在底部面板点击定位</p>
      </div>
    </div>
  )
}
