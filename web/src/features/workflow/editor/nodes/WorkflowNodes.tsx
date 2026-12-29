/**
 * 10 种节点（含 agent / json_parse / human_approval / code，+ unknown 兜底）的 React Flow 自定义节点组件。
 * 节点只负责展示与 handle 呈现；选中/校验错误状态从编辑器 store 与 React Flow props 读取。
 */
import { Handle, Position, type NodeProps, type NodeTypes } from '@xyflow/react'
import {
  BookOpen,
  Bot,
  Braces,
  CircleAlert,
  Code,
  Flag,
  GitBranch,
  Globe,
  Play,
  Sparkles,
  TriangleAlert,
  UserCheck,
  type LucideIcon,
} from 'lucide-react'

import { NodeRunStatusBadge } from '@/features/execution/status'
import { cn } from '@/lib/utils'

import {
  HANDLE,
  NODE_TYPE_META,
  type NodeType,
  type WorkflowGraphNode,
} from '../../definition'
import { useEditorStore } from '../store'

export interface NodeVisualMeta {
  icon: LucideIcon
  iconClassName: string
  accentClassName: string
}

export const NODE_VISUAL_META: Record<NodeType | 'unknown', NodeVisualMeta> = {
  start: {
    icon: Play,
    iconClassName: 'bg-emerald-500/15 text-emerald-600',
    accentClassName: 'border-l-emerald-500',
  },
  end: {
    icon: Flag,
    iconClassName: 'bg-slate-500/15 text-slate-600',
    accentClassName: 'border-l-slate-500',
  },
  llm: {
    icon: Sparkles,
    iconClassName: 'bg-violet-500/15 text-violet-600',
    accentClassName: 'border-l-violet-500',
  },
  condition: {
    icon: GitBranch,
    iconClassName: 'bg-amber-500/15 text-amber-600',
    accentClassName: 'border-l-amber-500',
  },
  http: {
    icon: Globe,
    iconClassName: 'bg-sky-500/15 text-sky-600',
    accentClassName: 'border-l-sky-500',
  },
  knowledge: {
    icon: BookOpen,
    iconClassName: 'bg-teal-500/15 text-teal-600',
    accentClassName: 'border-l-teal-500',
  },
  agent: {
    icon: Bot,
    iconClassName: 'bg-fuchsia-500/15 text-fuchsia-600',
    accentClassName: 'border-l-fuchsia-500',
  },
  json_parse: {
    icon: Braces,
    iconClassName: 'bg-lime-500/15 text-lime-600',
    accentClassName: 'border-l-lime-500',
  },
  human_approval: {
    icon: UserCheck,
    iconClassName: 'bg-orange-500/15 text-orange-600',
    accentClassName: 'border-l-orange-500',
  },
  code: {
    icon: Code,
    iconClassName: 'bg-pink-500/15 text-pink-600',
    accentClassName: 'border-l-pink-500',
  },
  unknown: {
    icon: CircleAlert,
    iconClassName: 'bg-muted text-muted-foreground',
    accentClassName: 'border-l-muted-foreground',
  },
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function summarizeNode(type: NodeType, config: Record<string, unknown>): string {
  switch (type) {
    case 'start': {
      const inputs = Array.isArray(config.inputs) ? config.inputs : []
      return `${inputs.length} 个输入参数`
    }
    case 'end': {
      const outputs = Array.isArray(config.outputs) ? config.outputs : []
      return `${outputs.length} 个输出`
    }
    case 'llm': {
      const id = config.modelConfigId
      return typeof id === 'number' && id > 0 ? `模型配置 #${id}` : '未选择模型配置'
    }
    case 'condition': {
      const expression = isRecord(config.expression) ? config.expression : null
      const children = expression && Array.isArray(expression.conditions) ? expression.conditions.length : 0
      const logic = expression && expression.logic === 'or' ? '满足任一' : '全部满足'
      return `${logic} · ${children} 组条件`
    }
    case 'http': {
      const method = typeof config.method === 'string' ? config.method : 'GET'
      const url = typeof config.url === 'string' && config.url ? config.url : '未配置 URL'
      return `${method} ${url}`
    }
    case 'knowledge': {
      const id = config.knowledgeBaseId
      const topK = typeof config.topK === 'number' ? config.topK : 4
      return typeof id === 'number' && id > 0 ? `知识库 #${id} · Top-${topK}` : '未选择知识库'
    }
    case 'agent': {
      const id = config.modelConfigId
      const tools = Array.isArray(config.tools) ? config.tools.length : 0
      return typeof id === 'number' && id > 0 ? `模型配置 #${id} · ${tools} 个工具` : '未选择模型配置'
    }
    case 'json_parse': {
      const path = typeof config.path === 'string' ? config.path : ''
      return path ? `路径 ${path}` : '提取整个 JSON'
    }
    case 'human_approval': {
      const title = typeof config.title === 'string' ? config.title.trim() : ''
      return title ? `审批：${title}` : '等待触发者审批'
    }
    case 'code': {
      const source = typeof config.code === 'string' ? config.code.trim() : ''
      return source ? '受限 JS 代码' : '未填写代码'
    }
  }
}

const HANDLE_CLASS =
  '!h-2.5 !w-2.5 !border-2 !border-background !bg-muted-foreground transition-colors'

interface WorkflowNodeCardProps {
  id: string
  kind: NodeType | 'unknown'
  name?: string
  config: Record<string, unknown>
  originalType?: string
  selected?: boolean
}

function WorkflowNodeCard({ id, kind, name, config, originalType, selected }: WorkflowNodeCardProps) {
  const errors = useEditorStore((state) => state.validation.nodeErrors[id]) ?? []
  const debugRun = useEditorStore((state) => state.debugRun)
  const debugNodeRun = debugRun?.nodeRuns.find((item) => item.nodeId === id) ?? null
  const hasError = errors.length > 0
  const meta = kind === 'unknown' ? null : NODE_TYPE_META[kind]
  const visual = NODE_VISUAL_META[kind]
  const Icon = visual.icon
  const label = meta ? meta.label : `未知类型（${originalType ?? 'unknown'}）`
  const displayName = name?.trim() || meta?.defaultName || originalType || '未知节点'
  const summary =
    kind === 'unknown'
      ? '当前不支持的节点类型，请移除或修正'
      : summarizeNode(kind, config)
  const supportsRetry = Boolean(meta?.supportsRetry)

  return (
    <div
      className={cn(
        'relative w-[216px] rounded-lg border border-l-4 bg-card text-left shadow-sm transition-shadow hover:shadow-md',
        visual.accentClassName,
        selected && 'border-primary ring-2 ring-primary/40',
        hasError && 'border-destructive ring-2 ring-destructive/30',
      )}
      title={hasError ? errors.map((error) => error.message).join('\n') : undefined}
      data-testid={`workflow-node-${id}`}
      data-node-error={hasError ? 'true' : 'false'}
    >
      {kind !== 'start' ? (
        <Handle type="target" position={Position.Left} id={HANDLE.IN} className={HANDLE_CLASS} />
      ) : null}

      <div className="flex items-start gap-2 px-3 pt-2.5">
        <span
          className={cn(
            'mt-0.5 flex h-6 w-6 shrink-0 items-center justify-center rounded-md',
            visual.iconClassName,
          )}
        >
          <Icon className="h-3.5 w-3.5" />
        </span>
        <div className="min-w-0 flex-1">
          <p className="flex items-center gap-1 truncate text-[11px] leading-4 text-muted-foreground">
            <span className="truncate">{label}</span>
            {supportsRetry ? (
              <span className="shrink-0 rounded bg-muted px-1 text-[10px] leading-4">可重试</span>
            ) : null}
          </p>
          <p className="truncate text-sm font-medium leading-5">{displayName}</p>
        </div>
        {hasError ? <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0 text-destructive" /> : null}
      </div>

      <div className="flex items-center justify-between gap-2 px-3 pb-2.5 pt-1">
        <p className="min-w-0 flex-1 truncate text-xs text-muted-foreground">{summary}</p>
        {debugNodeRun && debugNodeRun.status !== 'pending' ? (
          <span className="shrink-0" data-testid={`node-status-${id}`} data-status={debugNodeRun.status}>
            <NodeRunStatusBadge
              status={debugNodeRun.status}
              className="!px-1.5 !py-0 !text-[10px] !leading-4"
            />
          </span>
        ) : null}
      </div>

      {kind === 'condition' ? (
        <>
          <Handle
            type="source"
            position={Position.Right}
            id={HANDLE.CONDITION_TRUE}
            style={{ top: '40%' }}
            className={cn(HANDLE_CLASS, '!bg-emerald-500')}
          />
          <Handle
            type="source"
            position={Position.Right}
            id={HANDLE.CONDITION_FALSE}
            style={{ top: '72%' }}
            className={cn(HANDLE_CLASS, '!bg-rose-500')}
          />
        </>
      ) : kind !== 'end' ? (
        <Handle
          type="source"
          position={Position.Right}
          id={HANDLE.OUT}
          className={cn(HANDLE_CLASS, '!bg-primary')}
        />
      ) : null}
    </div>
  )
}

function StartNode({ id, data, selected }: NodeProps<WorkflowGraphNode>) {
  return (
    <WorkflowNodeCard id={id} kind="start" name={data.name} config={data.config} selected={selected} />
  )
}

function EndNode({ id, data, selected }: NodeProps<WorkflowGraphNode>) {
  return (
    <WorkflowNodeCard id={id} kind="end" name={data.name} config={data.config} selected={selected} />
  )
}

function LlmNode({ id, data, selected }: NodeProps<WorkflowGraphNode>) {
  return (
    <WorkflowNodeCard id={id} kind="llm" name={data.name} config={data.config} selected={selected} />
  )
}

function ConditionNode({ id, data, selected }: NodeProps<WorkflowGraphNode>) {
  return (
    <WorkflowNodeCard
      id={id}
      kind="condition"
      name={data.name}
      config={data.config}
      selected={selected}
    />
  )
}

function HttpNode({ id, data, selected }: NodeProps<WorkflowGraphNode>) {
  return (
    <WorkflowNodeCard id={id} kind="http" name={data.name} config={data.config} selected={selected} />
  )
}

function KnowledgeNode({ id, data, selected }: NodeProps<WorkflowGraphNode>) {
  return (
    <WorkflowNodeCard
      id={id}
      kind="knowledge"
      name={data.name}
      config={data.config}
      selected={selected}
    />
  )
}

function AgentNode({ id, data, selected }: NodeProps<WorkflowGraphNode>) {
  return (
    <WorkflowNodeCard id={id} kind="agent" name={data.name} config={data.config} selected={selected} />
  )
}

function JsonParseNode({ id, data, selected }: NodeProps<WorkflowGraphNode>) {
  return (
    <WorkflowNodeCard
      id={id}
      kind="json_parse"
      name={data.name}
      config={data.config}
      selected={selected}
    />
  )
}

function HumanApprovalNode({ id, data, selected }: NodeProps<WorkflowGraphNode>) {
  return (
    <WorkflowNodeCard
      id={id}
      kind="human_approval"
      name={data.name}
      config={data.config}
      selected={selected}
    />
  )
}

function CodeNode({ id, data, selected }: NodeProps<WorkflowGraphNode>) {
  return (
    <WorkflowNodeCard id={id} kind="code" name={data.name} config={data.config} selected={selected} />
  )
}

function UnknownNode({ id, data, selected }: NodeProps<WorkflowGraphNode>) {
  return (
    <WorkflowNodeCard
      id={id}
      kind="unknown"
      name={data.name}
      config={data.config}
      originalType={data.originalType}
      selected={selected}
    />
  )
}

/** React Flow nodeTypes（模块级常量，避免重复挂载）。 */
export const nodeTypes = {
  start: StartNode,
  end: EndNode,
  llm: LlmNode,
  condition: ConditionNode,
  http: HttpNode,
  knowledge: KnowledgeNode,
  agent: AgentNode,
  json_parse: JsonParseNode,
  human_approval: HumanApprovalNode,
  code: CodeNode,
  unknown: UnknownNode,
} as unknown as NodeTypes
