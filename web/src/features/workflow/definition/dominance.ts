/**
 * 支配（dominance）计算（纯函数）。
 *
 * 规则（docs/workflow-engine.md 7.2，2026-12 修订）：
 * - end.outputs 引用的节点必须**支配**该 end：从 start 到该 end 的每条路径都经过被引用节点；
 * - dom(start) = { start }；其他节点 n：dom(n) = { n } ∪ ⋂ dom(p)（p 为 n 的全部前驱）。
 *
 * 用于：end 节点的变量引用候选（编辑器变量选择器）与 Mock 校验器（真实校验在后端）。
 */
export interface DominanceNode {
  id: string
  /** 可选：节点类型；用于识别 start 节点（未传 startId 时） */
  type?: string
}

export interface DominanceEdge {
  source: string
  target: string
}

function setsEqual(a: ReadonlySet<string>, b: ReadonlySet<string>): boolean {
  if (a.size !== b.size) return false
  for (const item of a) {
    if (!b.has(item)) return false
  }
  return true
}

/**
 * 计算所有节点的支配集合（dom(n) 包含节点自身）。
 * - start 节点取 nodes 中第一个 type === 'start' 的节点（若调用方提供）；
 * - 图中有环时通过不动点迭代收敛，不会死循环。
 */
export function computeDominators(
  nodes: readonly DominanceNode[],
  edges: readonly DominanceEdge[],
  startId?: string | null,
): Map<string, Set<string>> {
  const nodeIds = nodes.map((node) => node.id)
  const idSet = new Set(nodeIds)

  const predecessors = new Map<string, string[]>()
  for (const id of nodeIds) predecessors.set(id, [])
  for (const edge of edges) {
    if (!idSet.has(edge.source) || !idSet.has(edge.target) || edge.source === edge.target) continue
    const list = predecessors.get(edge.target)
    if (list && !list.includes(edge.source)) list.push(edge.source)
  }

  const resolvedStartId =
    startId !== undefined ? startId : (nodes.find((node) => node.type === 'start')?.id ?? null)

  const dominators = new Map<string, Set<string>>()
  for (const id of nodeIds) {
    dominators.set(id, id === resolvedStartId ? new Set([id]) : new Set(nodeIds))
  }

  let changed = true
  let guard = 0
  const maxIterations = Math.max(1, nodeIds.length * nodeIds.length + 10)
  while (changed && guard < maxIterations) {
    changed = false
    guard += 1
    for (const id of nodeIds) {
      if (id === resolvedStartId) continue
      const preds = predecessors.get(id) ?? []
      let next: Set<string>
      if (preds.length === 0) {
        next = new Set([id])
      } else {
        const first = dominators.get(preds[0] as string) ?? new Set<string>()
        next = new Set<string>()
        for (const candidate of first) {
          if (preds.every((pred) => dominators.get(pred)?.has(candidate))) {
            next.add(candidate)
          }
        }
        next.add(id)
      }
      const current = dominators.get(id)
      if (!current || !setsEqual(current, next)) {
        dominators.set(id, next)
        changed = true
      }
    }
  }

  return dominators
}

/**
 * candidate 是否严格支配 target（candidate 是 target 的祖先且位于从 start 到 target 的每条路径上）。
 */
export function strictlyDominates(
  dominators: ReadonlyMap<string, ReadonlySet<string>>,
  candidateId: string,
  targetId: string,
): boolean {
  if (candidateId === targetId) return false
  return dominators.get(targetId)?.has(candidateId) ?? false
}
