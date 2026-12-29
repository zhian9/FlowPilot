import { describe, expect, it } from 'vitest'

import { computeDominators, strictlyDominates } from './dominance'

function domSets(
  nodes: { id: string; type?: string }[],
  edges: { source: string; target: string }[],
): Record<string, string[]> {
  const dominators = computeDominators(nodes, edges)
  const result: Record<string, string[]> = {}
  for (const [id, set] of dominators) {
    result[id] = [...set].sort()
  }
  return result
}

describe('computeDominators', () => {
  it('线性链：每个节点支配其后的所有节点', () => {
    const dom = domSets(
      [
        { id: 'start', type: 'start' },
        { id: 'a' },
        { id: 'b' },
        { id: 'end' },
      ],
      [
        { source: 'start', target: 'a' },
        { source: 'a', target: 'b' },
        { source: 'b', target: 'end' },
      ],
    )
    expect(dom).toEqual({
      start: ['start'],
      a: ['a', 'start'],
      b: ['a', 'b', 'start'],
      end: ['a', 'b', 'end', 'start'],
    })
  })

  it('菱形并行汇合：汇合点只被分支前的节点支配', () => {
    const dom = domSets(
      [
        { id: 'start', type: 'start' },
        { id: 'a' },
        { id: 'b' },
        { id: 'end' },
      ],
      [
        { source: 'start', target: 'a' },
        { source: 'start', target: 'b' },
        { source: 'a', target: 'end' },
        { source: 'b', target: 'end' },
      ],
    )
    expect(dom.end).toEqual(['end', 'start'])
    expect(dom.a).toEqual(['a', 'start'])
    expect(dom.b).toEqual(['b', 'start'])
  })

  it('条件分支各自的 end：分支内节点支配本分支的 end，不支配另一分支的 end', () => {
    const dom = domSets(
      [
        { id: 'start', type: 'start' },
        { id: 'cond', type: 'condition' },
        { id: 'http_t' },
        { id: 'llm_f' },
        { id: 'end_t' },
        { id: 'end_f' },
      ],
      [
        { source: 'start', target: 'cond' },
        { source: 'cond', target: 'http_t' },
        { source: 'http_t', target: 'end_t' },
        { source: 'cond', target: 'llm_f' },
        { source: 'llm_f', target: 'end_f' },
      ],
    )
    expect(dom.end_t).toEqual(['cond', 'end_t', 'http_t', 'start'])
    expect(dom.end_f).toEqual(['cond', 'end_f', 'llm_f', 'start'])
    expect(dom.end_t).not.toContain('llm_f')
  })

  it('两个分支汇入同一个 end：任一分支内部节点都不支配该 end', () => {
    const dom = domSets(
      [
        { id: 'start', type: 'start' },
        { id: 'cond', type: 'condition' },
        { id: 'http_t' },
        { id: 'llm_f' },
        { id: 'end' },
      ],
      [
        { source: 'start', target: 'cond' },
        { source: 'cond', target: 'http_t' },
        { source: 'cond', target: 'llm_f' },
        { source: 'http_t', target: 'end' },
        { source: 'llm_f', target: 'end' },
      ],
    )
    expect(dom.end).toEqual(['cond', 'end', 'start'])
  })

  it('存在环时能够终止并给出合理结果', () => {
    const dominators = computeDominators(
      [{ id: 'start', type: 'start' }, { id: 'a' }, { id: 'b' }],
      [
        { source: 'start', target: 'a' },
        { source: 'a', target: 'b' },
        { source: 'b', target: 'a' },
      ],
    )
    expect([...(dominators.get('a') ?? [])].sort()).toEqual(['a', 'start'])
    expect([...(dominators.get('b') ?? [])].sort()).toEqual(['a', 'b', 'start'])
  })

  it('strictlyDominates 不把节点自身视为严格支配', () => {
    const dominators = computeDominators(
      [{ id: 'start', type: 'start' }, { id: 'end' }],
      [{ source: 'start', target: 'end' }],
    )
    expect(strictlyDominates(dominators, 'start', 'end')).toBe(true)
    expect(strictlyDominates(dominators, 'end', 'end')).toBe(false)
    expect(strictlyDominates(dominators, 'end', 'start')).toBe(false)
  })
})
