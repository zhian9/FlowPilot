/**
 * 连线规则（纯函数）：在写入新边之前检查 workflow-engine.md 第 5 节的约束。
 * 后端校验器仍是最终权威；这里的检查用于编辑器即时反馈。
 */
import { DEFINITION_LIMITS, HANDLE } from './constants'

export interface ConnectionLike {
  source: string | null
  target: string | null
  sourceHandle: string | null
  targetHandle: string | null
}

export interface ConnectionNodeLike {
  id: string
  type: string
}

export interface ConnectionEdgeLike {
  id?: string
  source: string
  sourceHandle?: string | null
  target: string
}

export type ConnectionCheckResult =
  | {
      ok: true
      source: string
      sourceHandle: string
      target: string
      targetHandle: string
    }
  | {
      ok: false
      code: string
      message: string
    }

function reject(code: string, message: string): ConnectionCheckResult {
  return { ok: false, code, message }
}

/**
 * 检查一条新连线是否合法：
 * - 禁止自环；
 * - start 不能有入边，end 不能有出边；
 * - 非条件节点出边 handle 必须为 out，condition 只能为 true / false；
 * - 入边 handle 必须为 in；
 * - 禁止重复 (source, sourceHandle, target)；
 * - 条件节点的 true / false 各自只能连出一条边；
 * - 边数不超过 200。
 */
export function checkNewConnection(
  connection: ConnectionLike,
  nodes: readonly ConnectionNodeLike[],
  edges: readonly ConnectionEdgeLike[],
): ConnectionCheckResult {
  const { source, target } = connection
  if (!source || !target) {
    return reject('INVALID_CONNECTION', '连线端点不完整，请从节点的出边圆点拖到目标节点的入边圆点')
  }
  if (source === target) {
    return reject('SELF_LOOP', '不能将节点连接到自身')
  }

  const sourceNode = nodes.find((node) => node.id === source)
  const targetNode = nodes.find((node) => node.id === target)
  if (!sourceNode || !targetNode) {
    return reject('EDGE_ENDPOINT_NOT_FOUND', '连线引用的节点不存在')
  }

  if (sourceNode.type === 'end') {
    return reject('INVALID_END_EDGE', '结束节点不能连出')
  }
  if (targetNode.type === 'start') {
    return reject('INVALID_START_EDGE', '开始节点不能连入')
  }

  const isCondition = sourceNode.type === 'condition'
  const sourceHandle =
    connection.sourceHandle ?? (isCondition ? null : HANDLE.OUT)

  if (isCondition) {
    if (sourceHandle !== HANDLE.CONDITION_TRUE && sourceHandle !== HANDLE.CONDITION_FALSE) {
      return reject('INVALID_HANDLE', '条件节点只能从「是（true）」或「否（false）」分支连出')
    }
  } else if (sourceHandle !== HANDLE.OUT) {
    return reject('INVALID_HANDLE', '该节点的出边 handle 必须为 out')
  }

  const targetHandle = connection.targetHandle ?? HANDLE.IN
  if (targetHandle !== HANDLE.IN) {
    return reject('INVALID_HANDLE', '入边 handle 必须为 in')
  }

  if (edges.length >= DEFINITION_LIMITS.MAX_EDGES) {
    return reject('SIZE_EXCEEDED', `连线数量已达上限（${DEFINITION_LIMITS.MAX_EDGES}）`)
  }

  const duplicated = edges.some(
    (edge) =>
      edge.source === source &&
      (edge.sourceHandle ?? null) === sourceHandle &&
      edge.target === target,
  )
  if (duplicated) {
    return reject('DUPLICATE_EDGE', '已存在相同的连线')
  }

  if (
    isCondition &&
    edges.some((edge) => edge.source === source && edge.sourceHandle === sourceHandle)
  ) {
    const branchLabel = sourceHandle === HANDLE.CONDITION_TRUE ? '是' : '否'
    return reject('INVALID_HANDLE', `条件节点的「${branchLabel}」分支只能连出一条线`)
  }

  return {
    ok: true,
    source,
    sourceHandle,
    target,
    targetHandle,
  }
}
