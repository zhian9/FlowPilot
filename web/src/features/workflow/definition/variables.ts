/**
 * 变量引用候选计算（纯函数）。
 *
 * 规则（docs/workflow-engine.md 6.1、7.2）：
 * - 普通节点：只能引用祖先节点（沿入边反向可达）或保留根 run；
 * - end 节点：只能引用**支配**（dominate）该 end 的祖先节点（从 start 到 end 的每条路径都必经该节点），
 *   例如条件分支各自的 end 可引用本分支内的节点；两分支汇入同一 end 时只能引用分支前的节点；
 * - 输出字段按节点类型给出：start 为 config.inputs[].name；llm.text；condition.result；
 *   http.statusCode/headers/body/truncated；knowledge.chunks/context；
 *   agent.text/iterations/toolCallCount；json_parse.value；
 *   human_approval.approved/comment；code.value；end 无输出。
 */
import { computeDominators, strictlyDominates } from './dominance'
import { NODE_OUTPUT_FIELDS, RUN_TEMPLATE_FIELDS, type NodeType } from './types'

export interface VariableGraphNode {
  id: string
  /** 节点类型（可能是非第一版类型字符串） */
  type: string
  config: Record<string, unknown>
}

export interface VariableGraphEdge {
  source: string
  target: string
}

export interface VariableOption {
  /** 模板引用路径（不含花括号），例如 start_1.question、run.id */
  ref: string
  /** 展示名 */
  label: string
  /** 不可选时的原因（保留字段；end 节点候选已按支配关系过滤） */
  disabledReason?: string
}

export interface VariableGroup {
  /** 节点 ID，或保留根 'run' */
  key: string
  label: string
  /** 'run' 表示保留根；否则为节点类型（未知类型为 'unknown'） */
  type: NodeType | 'unknown' | 'run'
  options: VariableOption[]
}

const KNOWN_NODE_TYPES: readonly string[] = [
  'start',
  'end',
  'llm',
  'condition',
  'http',
  'knowledge',
  'agent',
  'json_parse',
  'human_approval',
  'code',
]

function toNodeType(type: string): NodeType | null {
  return KNOWN_NODE_TYPES.includes(type) ? (type as NodeType) : null
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/** 计算节点的全部祖先节点（反向 BFS，按距离由近到远排序，不包含自身）。 */
export function computeAncestors(
  nodeId: string,
  edges: readonly VariableGraphEdge[],
): string[] {
  const incoming = new Map<string, string[]>()
  for (const edge of edges) {
    const list = incoming.get(edge.target) ?? []
    list.push(edge.source)
    incoming.set(edge.target, list)
  }

  const distances = new Map<string, number>()
  const queue: string[] = []
  for (const source of incoming.get(nodeId) ?? []) {
    if (source !== nodeId && !distances.has(source)) {
      distances.set(source, 1)
      queue.push(source)
    }
  }
  while (queue.length > 0) {
    const current = queue.shift() as string
    const currentDistance = distances.get(current) ?? 0
    for (const prev of incoming.get(current) ?? []) {
      if (prev === nodeId || distances.has(prev)) continue
      distances.set(prev, currentDistance + 1)
      queue.push(prev)
    }
  }

  return [...distances.entries()]
    .sort((a, b) => a[1] - b[1] || a[0].localeCompare(b[0]))
    .map(([id]) => id)
}

/** 某节点的可选输出字段名（start 取 inputs[].name；其他类型按固定表；未知类型返回空）。 */
export function getNodeOutputFields(
  type: string,
  config: Record<string, unknown>,
): string[] {
  const known = toNodeType(type)
  if (!known) return []
  if (known === 'start') {
    const inputs = Array.isArray(config.inputs) ? config.inputs : []
    const names: string[] = []
    for (const input of inputs) {
      if (isRecord(input) && typeof input.name === 'string' && input.name && !names.includes(input.name)) {
        names.push(input.name)
      }
    }
    return names
  }
  return [...NODE_OUTPUT_FIELDS[known]]
}

const TYPE_DISPLAY: Record<NodeType | 'unknown', string> = {
  start: '开始',
  end: '结束',
  llm: '大语言模型',
  condition: '条件判断',
  http: 'HTTP 请求',
  knowledge: '知识库检索',
  agent: 'Agent 工具调用',
  json_parse: 'JSON 解析',
  human_approval: '人工审批',
  code: '代码执行',
  unknown: '未知类型',
}

const RUN_FIELD_LABELS: Record<string, string> = {
  id: '运行 ID',
  mode: '运行模式（debug / published）',
  triggerSource: '触发来源',
}

const HTTP_FIELD_LABELS: Record<string, string> = {
  statusCode: '状态码',
  headers: '响应头',
  body: '响应体',
  truncated: '是否被截断',
}

/**
 * 计算某个节点在模板输入框中可引用的变量分组：
 * 第一组为保留根 run，其后为祖先节点（由近到远）。
 * 当目标节点是 end 时，只保留支配该 end 的祖先节点（变量引用规则按支配关系判定）。
 */
export function getVariableGroups(
  nodeId: string,
  nodes: readonly VariableGraphNode[],
  edges: readonly VariableGraphEdge[],
): VariableGroup[] {
  const nodeById = new Map(nodes.map((node) => [node.id, node]))
  const targetNode = nodeById.get(nodeId)
  const targetType = targetNode?.type
  const dom = targetType === 'end' ? computeDominators(nodes, edges) : null

  const groups: VariableGroup[] = [
    {
      key: 'run',
      label: 'run（运行信息）',
      type: 'run',
      options: RUN_TEMPLATE_FIELDS.map((field) => ({
        ref: `run.${field}`,
        label: `${RUN_FIELD_LABELS[field] ?? field}（run.${field}）`,
      })),
    },
  ]

  const ancestors = computeAncestors(nodeId, edges)

  for (const ancestorId of ancestors) {
    if (dom && !strictlyDominates(dom, ancestorId, nodeId)) continue
    const ancestor = nodeById.get(ancestorId)
    if (!ancestor) continue
    const fields = getNodeOutputFields(ancestor.type, ancestor.config)
    if (fields.length === 0) continue

    const knownType = toNodeType(ancestor.type)
    const typeLabel = knownType ? TYPE_DISPLAY[knownType] : TYPE_DISPLAY.unknown

    groups.push({
      key: ancestorId,
      label: `${ancestorId}（${typeLabel}）`,
      type: knownType ?? 'unknown',
      options: fields.map((field) => ({
        ref: `${ancestorId}.${field}`,
        label: `${field}${knownType === 'http' ? `（${HTTP_FIELD_LABELS[field] ?? field}）` : ''}`,
      })),
    })
  }

  return groups
}
