/**
 * 校验错误映射（纯函数）：把后端 ValidationError[] 映射到画布节点 / 边 / 全局错误列表。
 *
 * 规则（docs/api/README.md 2、docs/workflow-engine.md 8）：
 * - 有 nodeId → 归属该节点；
 * - 否则有 edgeId → 归属该边；
 * - 否则尝试按 path 的 `nodes[i]` / `edges[i]` 解析到当前定义中的第 i 个节点 / 边；
 * - 仍无法归属 → 全局错误。
 */
import type { ValidationError } from '@/api'

import type { WorkflowDefinition } from './types'

export interface NormalizedValidation {
  valid: boolean
  errors: ValidationError[]
  nodeErrors: Record<string, ValidationError[]>
  edgeErrors: Record<string, ValidationError[]>
  globalErrors: ValidationError[]
}

export interface ValidationTarget {
  nodeId: string | null
  edgeId: string | null
}

export type DefinitionIndex = Pick<WorkflowDefinition, 'nodes' | 'edges'>

const NODE_PATH_PATTERN = /^nodes\[(\d+)\]/
const EDGE_PATH_PATTERN = /^edges\[(\d+)\]/

export function createEmptyValidation(): NormalizedValidation {
  return {
    valid: true,
    errors: [],
    nodeErrors: {},
    edgeErrors: {},
    globalErrors: [],
  }
}

export function resolveValidationTarget(
  error: ValidationError,
  definition?: DefinitionIndex | null,
): ValidationTarget {
  if (typeof error.nodeId === 'string' && error.nodeId.length > 0) {
    return { nodeId: error.nodeId, edgeId: null }
  }
  if (typeof error.edgeId === 'string' && error.edgeId.length > 0) {
    return { nodeId: null, edgeId: error.edgeId }
  }

  const path = typeof error.path === 'string' ? error.path : ''

  const nodeMatch = NODE_PATH_PATTERN.exec(path)
  if (nodeMatch && definition) {
    const index = Number(nodeMatch[1])
    const node = definition.nodes[index]
    if (node) return { nodeId: node.id, edgeId: null }
  }

  const edgeMatch = EDGE_PATH_PATTERN.exec(path)
  if (edgeMatch && definition) {
    const index = Number(edgeMatch[1])
    const edge = definition.edges[index]
    if (edge) return { nodeId: null, edgeId: edge.id }
  }

  return { nodeId: null, edgeId: null }
}

export function normalizeValidation(
  errors: readonly ValidationError[],
  definition?: DefinitionIndex | null,
): NormalizedValidation {
  const nodeErrors: Record<string, ValidationError[]> = {}
  const edgeErrors: Record<string, ValidationError[]> = {}
  const globalErrors: ValidationError[] = []

  for (const error of errors) {
    const target = resolveValidationTarget(error, definition)
    if (target.nodeId) {
      ;(nodeErrors[target.nodeId] ??= []).push(error)
    } else if (target.edgeId) {
      ;(edgeErrors[target.edgeId] ??= []).push(error)
    } else {
      globalErrors.push(error)
    }
  }

  return {
    valid: errors.length === 0,
    errors: [...errors],
    nodeErrors,
    edgeErrors,
    globalErrors,
  }
}

/**
 * 从 40002（WORKFLOW_INVALID）错误信封的 data 中提取校验错误列表。
 * 结构不是 { errors: ValidationError[] } 时返回空数组。
 */
export function extractValidationErrors(data: unknown): ValidationError[] {
  if (typeof data !== 'object' || data === null) return []
  const raw = (data as { errors?: unknown }).errors
  if (!Array.isArray(raw)) return []
  return raw.filter((item): item is ValidationError => {
    if (typeof item !== 'object' || item === null) return false
    const candidate = item as { code?: unknown; message?: unknown }
    return typeof candidate.code === 'string' && typeof candidate.message === 'string'
  })
}
