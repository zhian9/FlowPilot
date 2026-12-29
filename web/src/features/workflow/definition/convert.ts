/**
 * 工作流定义 JSON ↔ React Flow 节点/边 的双向转换（纯函数）。
 *
 * 约定：
 * - 画布上一份定义以 React Flow 的 Node[] / Edge[] 形式编辑；
 * - 节点 data = { kind, originalType?, name?, timeoutMs?, retry?, config, extra? }；
 * - `extra` 保存节点/边对象上除已知字段以外的字段，保证"加载 → 保存"往返不丢未知字段；
 * - config 作为整体保留（其中的未知字段同样不丢失）；
 * - position 缺省时按 {x:0, y:0} 处理（workflow-engine.md 第 3 节）。
 */
import type { Edge, Node } from '@xyflow/react'

import {
  NODE_TYPES,
  SCHEMA_VERSION,
  type NodeType,
  type Position,
  type RetryConfig,
  type WorkflowDefinition,
  type WorkflowEdge,
  type WorkflowNode,
} from './types'

/** 节点 data（画布编辑态）。 */
export interface WorkflowNodeData extends Record<string, unknown> {
  /** 节点类型；遇到非第一版类型时为 'unknown'（原类型保存在 originalType） */
  kind: NodeType | 'unknown'
  /** kind === 'unknown' 时的原始 type 字符串 */
  originalType?: string
  /** 显示名（缺省时界面用类型默认名） */
  name?: string
  timeoutMs?: number
  retry?: RetryConfig
  /** 节点 config 原样保留（含未知字段） */
  config: Record<string, unknown>
  /** 节点对象上除已知字段外的其余字段（往返保留） */
  extra?: Record<string, unknown>
}

export type WorkflowGraphNode = Node<WorkflowNodeData>

export interface WorkflowEdgeData extends Record<string, unknown> {
  /** 边对象上除已知字段外的其余字段（往返保留） */
  extra?: Record<string, unknown>
}

export type WorkflowGraphEdge = Edge<WorkflowEdgeData>

export interface WorkflowGraph {
  nodes: WorkflowGraphNode[]
  edges: WorkflowGraphEdge[]
}

const NODE_KNOWN_KEYS = new Set(['id', 'type', 'name', 'position', 'timeoutMs', 'retry', 'config'])
const EDGE_KNOWN_KEYS = new Set(['id', 'source', 'sourceHandle', 'target', 'targetHandle'])

const KNOWN_NODE_TYPES: readonly string[] = NODE_TYPES

export function isKnownNodeType(value: unknown): value is NodeType {
  return typeof value === 'string' && KNOWN_NODE_TYPES.includes(value)
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/** 深拷贝 JSON 值（定义中的值均为 JSON 可序列化数据）。 */
function cloneValue<T>(value: T): T {
  if (value === null || typeof value !== 'object') return value
  return structuredClone(value)
}

function extractExtra(
  record: Record<string, unknown>,
  knownKeys: ReadonlySet<string>,
): Record<string, unknown> | undefined {
  let extra: Record<string, unknown> | undefined
  for (const [key, value] of Object.entries(record)) {
    if (knownKeys.has(key)) continue
    extra ??= {}
    extra[key] = cloneValue(value)
  }
  return extra
}

function parsePosition(value: unknown): Position {
  if (isPlainObject(value) && typeof value.x === 'number' && typeof value.y === 'number') {
    return { x: value.x, y: value.y }
  }
  return { x: 0, y: 0 }
}

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

/**
 * 运行时校验：definition 至少应具备 nodes/edges 数组且节点/边具备基本字段。
 * 不满足时抛出 Error（由调用方展示错误状态），不尝试修复数据结构。
 */
export function assertWorkflowDefinition(value: unknown): asserts value is WorkflowDefinition {
  if (!isPlainObject(value)) {
    throw new Error('工作流定义格式不正确：应为 JSON 对象')
  }
  if (!Array.isArray(value.nodes) || !Array.isArray(value.edges)) {
    throw new Error('工作流定义格式不正确：缺少 nodes 或 edges 数组')
  }
  for (const [index, node] of value.nodes.entries()) {
    if (!isPlainObject(node) || typeof node.id !== 'string' || typeof node.type !== 'string') {
      throw new Error(`工作流定义格式不正确：nodes[${index}] 缺少 id 或 type`)
    }
    if (!isPlainObject(node.config)) {
      throw new Error(`工作流定义格式不正确：nodes[${index}] 缺少 config 对象`)
    }
  }
  for (const [index, edge] of value.edges.entries()) {
    if (
      !isPlainObject(edge) ||
      typeof edge.id !== 'string' ||
      typeof edge.source !== 'string' ||
      typeof edge.target !== 'string'
    ) {
      throw new Error(`工作流定义格式不正确：edges[${index}] 缺少 id / source / target`)
    }
  }
}

/** 定义 JSON → React Flow nodes/edges。 */
export function definitionToGraph(definition: WorkflowDefinition): WorkflowGraph {
  const nodes: WorkflowGraphNode[] = definition.nodes.map((node) => {
    const record = node as unknown as Record<string, unknown>
    const typeValue = typeof record.type === 'string' ? record.type : ''
    const known = isKnownNodeType(typeValue)
    const extra = extractExtra(record, NODE_KNOWN_KEYS)

    const data: WorkflowNodeData = {
      kind: known ? typeValue : 'unknown',
      config: isPlainObject(record.config) ? cloneValue(record.config) : {},
    }
    if (!known) {
      data.originalType = typeValue
    }
    if (typeof record.name === 'string') {
      data.name = record.name
    }
    if (isFiniteNumber(record.timeoutMs)) {
      data.timeoutMs = record.timeoutMs
    }
    if (isPlainObject(record.retry)) {
      data.retry = cloneValue(record.retry) as unknown as RetryConfig
    }
    if (extra) {
      data.extra = extra
    }

    return {
      id: String(record.id ?? ''),
      type: known ? typeValue : 'unknown',
      position: parsePosition(record.position),
      data,
      selected: false,
    }
  })

  const edges: WorkflowGraphEdge[] = definition.edges.map((edge) => {
    const record = edge as unknown as Record<string, unknown>
    const extra = extractExtra(record, EDGE_KNOWN_KEYS)
    const graphEdge: WorkflowGraphEdge = {
      id: String(record.id ?? ''),
      source: String(record.source ?? ''),
      sourceHandle: typeof record.sourceHandle === 'string' ? record.sourceHandle : null,
      target: String(record.target ?? ''),
      targetHandle: typeof record.targetHandle === 'string' ? record.targetHandle : null,
      type: 'workflow',
    }
    if (extra) {
      graphEdge.data = { extra }
    }
    return graphEdge
  })

  return { nodes, edges }
}

/**
 * React Flow nodes/edges → 定义 JSON。
 * 输出只包含 workflow-engine.md 定义的字段 + 原样保留的未知字段（extra）。
 */
export function graphToDefinition(
  nodes: readonly WorkflowGraphNode[],
  edges: readonly WorkflowGraphEdge[],
): WorkflowDefinition {
  const definitionNodes = nodes.map((node) => {
    const data = node.data
    const typeValue = data.kind === 'unknown' ? (data.originalType ?? '') : data.kind

    const known: Record<string, unknown> = {
      id: node.id,
      type: typeValue,
      ...(data.name !== undefined ? { name: data.name } : {}),
      position: { x: node.position.x, y: node.position.y },
      ...(data.timeoutMs !== undefined ? { timeoutMs: data.timeoutMs } : {}),
      ...(data.retry !== undefined ? { retry: cloneValue(data.retry) } : {}),
      config: cloneValue(isPlainObject(data.config) ? data.config : {}),
    }

    // 未知字段原样保留；已知字段以编辑态为准
    const merged: Record<string, unknown> = {
      ...(data.extra ? cloneValue(data.extra) : {}),
      ...known,
    }
    return merged as unknown as WorkflowNode
  })

  const definitionEdges = edges.map((edge) => {
    const known: Record<string, unknown> = {
      id: edge.id,
      source: edge.source,
      sourceHandle: edge.sourceHandle ?? '',
      target: edge.target,
      targetHandle: edge.targetHandle ?? '',
    }
    const merged: Record<string, unknown> = {
      ...(edge.data?.extra ? cloneValue(edge.data.extra) : {}),
      ...known,
    }
    return merged as unknown as WorkflowEdge
  })

  return {
    schemaVersion: SCHEMA_VERSION,
    nodes: definitionNodes,
    edges: definitionEdges,
  }
}

/** 读取节点的显示名（未设置时回退到类型默认名）。 */
export function getNodeDisplayName(node: WorkflowGraphNode, fallback: string): string {
  const name = node.data.name?.trim()
  return name ? name : fallback
}
