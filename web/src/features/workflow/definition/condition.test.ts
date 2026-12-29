import { describe, expect, it } from 'vitest'

import {
  countConditionLeaves,
  createConditionGroup,
  createConditionLeaf,
  getConditionGroupDepth,
  normalizeConditionExpression,
} from './condition'
import type { ConditionGroup } from './types'

describe('condition helpers', () => {
  it('默认叶子与默认组合满足结构约束', () => {
    const leaf = createConditionLeaf()
    expect(leaf).toEqual({ type: 'condition', left: '', operator: 'is_empty' })
    const group = createConditionGroup('or')
    expect(group.type).toBe('group')
    expect(group.logic).toBe('or')
    expect(group.conditions).toHaveLength(1)
  })

  it('统计叶子数与嵌套深度', () => {
    const expression: ConditionGroup = {
      type: 'group',
      logic: 'and',
      conditions: [
        createConditionLeaf(),
        {
          type: 'group',
          logic: 'or',
          conditions: [
            createConditionLeaf(),
            { type: 'group', logic: 'and', conditions: [createConditionLeaf()] },
          ],
        },
      ],
    }
    expect(countConditionLeaves(expression)).toBe(3)
    expect(getConditionGroupDepth(expression)).toBe(3)
    expect(getConditionGroupDepth(createConditionGroup())).toBe(1)
    expect(countConditionLeaves(null)).toBe(0)
  })

  it('normalizeConditionExpression：合法表达式原样返回，非法时回退到默认组合', () => {
    const valid: ConditionGroup = createConditionGroup()
    expect(normalizeConditionExpression(valid)).toBe(valid)

    const fallback = normalizeConditionExpression({ type: 'condition', left: 'x', operator: 'eq' })
    expect(fallback).toEqual(createConditionGroup())

    const tooDeep: unknown = {
      type: 'group',
      logic: 'and',
      conditions: [
        {
          type: 'group',
          logic: 'and',
          conditions: [
            { type: 'group', logic: 'and', conditions: [{ type: 'group', logic: 'and', conditions: [createConditionLeaf()] }] },
          ],
        },
      ],
    }
    expect(normalizeConditionExpression(tooDeep)).toEqual(createConditionGroup())
    expect(normalizeConditionExpression(undefined)).toEqual(createConditionGroup())
  })
})
