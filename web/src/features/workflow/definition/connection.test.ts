import { describe, expect, it } from 'vitest'

import { checkNewConnection, type ConnectionNodeLike, type ConnectionEdgeLike } from './connection'
import { DEFINITION_LIMITS, HANDLE } from './constants'

const nodes: ConnectionNodeLike[] = [
  { id: 'start_1', type: 'start' },
  { id: 'llm_1', type: 'llm' },
  { id: 'cond_1', type: 'condition' },
  { id: 'http_1', type: 'http' },
  { id: 'end_1', type: 'end' },
]

function conn(
  source: string | null,
  sourceHandle: string | null,
  target: string | null,
  targetHandle: string | null = HANDLE.IN,
) {
  return { source, sourceHandle, target, targetHandle }
}

describe('checkNewConnection', () => {
  it('普通节点 out → in：合法', () => {
    const result = checkNewConnection(conn('llm_1', HANDLE.OUT, 'http_1'), nodes, [])
    expect(result).toEqual({
      ok: true,
      source: 'llm_1',
      sourceHandle: 'out',
      target: 'http_1',
      targetHandle: 'in',
    })
  })

  it('普通节点 sourceHandle 为 null 时按 out 处理', () => {
    const result = checkNewConnection(conn('llm_1', null, 'end_1'), nodes, [])
    expect(result.ok).toBe(true)
  })

  it('条件节点 true / false 分支合法', () => {
    expect(checkNewConnection(conn('cond_1', 'true', 'http_1'), nodes, []).ok).toBe(true)
    expect(checkNewConnection(conn('cond_1', 'false', 'llm_1'), nodes, []).ok).toBe(true)
  })

  it('条件节点未指定分支或分支名非法：拒绝', () => {
    expect(checkNewConnection(conn('cond_1', null, 'http_1'), nodes, [])).toMatchObject({
      ok: false,
      code: 'INVALID_HANDLE',
    })
    expect(checkNewConnection(conn('cond_1', 'out', 'http_1'), nodes, [])).toMatchObject({
      ok: false,
      code: 'INVALID_HANDLE',
    })
  })

  it('普通节点使用非 out 的 handle：拒绝', () => {
    expect(checkNewConnection(conn('llm_1', 'true', 'http_1'), nodes, [])).toMatchObject({
      ok: false,
      code: 'INVALID_HANDLE',
    })
  })

  it('禁止自环', () => {
    expect(checkNewConnection(conn('llm_1', 'out', 'llm_1'), nodes, [])).toMatchObject({
      ok: false,
      code: 'SELF_LOOP',
    })
  })

  it('禁止连入 start、禁止从 end 连出', () => {
    expect(checkNewConnection(conn('llm_1', 'out', 'start_1'), nodes, [])).toMatchObject({
      ok: false,
      code: 'INVALID_START_EDGE',
    })
    expect(checkNewConnection(conn('end_1', 'out', 'llm_1'), nodes, [])).toMatchObject({
      ok: false,
      code: 'INVALID_END_EDGE',
    })
  })

  it('targetHandle 必须为 in', () => {
    expect(checkNewConnection(conn('llm_1', 'out', 'end_1', 'out'), nodes, [])).toMatchObject({
      ok: false,
      code: 'INVALID_HANDLE',
    })
  })

  it('阻止重复边（source, sourceHandle, target 相同）', () => {
    const edges: ConnectionEdgeLike[] = [
      { id: 'e1', source: 'llm_1', sourceHandle: 'out', target: 'http_1' },
    ]
    expect(checkNewConnection(conn('llm_1', 'out', 'http_1'), nodes, edges)).toMatchObject({
      ok: false,
      code: 'DUPLICATE_EDGE',
    })
    // 目标不同则允许
    expect(checkNewConnection(conn('llm_1', 'out', 'end_1'), nodes, edges).ok).toBe(true)
  })

  it('条件节点的同一分支只能连出一条线，另一分支不受影响', () => {
    const edges: ConnectionEdgeLike[] = [
      { id: 'e1', source: 'cond_1', sourceHandle: 'true', target: 'http_1' },
    ]
    expect(checkNewConnection(conn('cond_1', 'true', 'end_1'), nodes, edges)).toMatchObject({
      ok: false,
      code: 'INVALID_HANDLE',
    })
    expect(checkNewConnection(conn('cond_1', 'false', 'http_1'), nodes, edges).ok).toBe(true)
    // true / false 连到同一个目标是允许的（sourceHandle 不同）
    const edges2: ConnectionEdgeLike[] = [
      { id: 'e1', source: 'cond_1', sourceHandle: 'true', target: 'end_1' },
    ]
    expect(checkNewConnection(conn('cond_1', 'false', 'end_1'), nodes, edges2).ok).toBe(true)
  })

  it('边数量达到 200 时拒绝', () => {
    const existing: ConnectionEdgeLike[] = Array.from(
      { length: DEFINITION_LIMITS.MAX_EDGES },
      (_, i) => ({ id: `e${i}`, source: `s${i}`, sourceHandle: 'out', target: 'end_1' }),
    )
    expect(checkNewConnection(conn('llm_1', 'out', 'end_1'), nodes, existing)).toMatchObject({
      ok: false,
      code: 'SIZE_EXCEEDED',
    })
  })

  it('端点不完整或节点不存在时拒绝', () => {
    expect(checkNewConnection(conn(null, 'out', 'end_1'), nodes, [])).toMatchObject({
      ok: false,
      code: 'INVALID_CONNECTION',
    })
    expect(checkNewConnection(conn('ghost', 'out', 'end_1'), nodes, [])).toMatchObject({
      ok: false,
      code: 'EDGE_ENDPOINT_NOT_FOUND',
    })
  })
})
