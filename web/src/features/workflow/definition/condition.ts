/**
 * 条件表达式树辅助函数（纯函数，docs/workflow-engine.md 6.2）。
 * 限制：根为 group；嵌套深度 ≤ 3（根 group 记为第 1 层）；叶子 ≤ 20；每个 group 1～20 个子项。
 */
import type { ConditionExpression, ConditionGroup, ConditionLeaf, ConditionLogic } from './types'

export function createConditionLeaf(): ConditionLeaf {
  return { type: 'condition', left: '', operator: 'is_empty' }
}

export function createConditionGroup(logic: ConditionLogic = 'and'): ConditionGroup {
  return { type: 'group', logic, conditions: [createConditionLeaf()] }
}

export function isConditionGroup(expression: ConditionExpression): expression is ConditionGroup {
  return expression.type === 'group'
}

export function isConditionLeaf(expression: ConditionExpression): expression is ConditionLeaf {
  return expression.type === 'condition'
}

export function countConditionLeaves(expression: ConditionExpression | null | undefined): number {
  if (!expression) return 0
  if (expression.type === 'condition') return 1
  return expression.conditions.reduce((sum, child) => sum + countConditionLeaves(child), 0)
}

/** 条件组的最大嵌套层数（根 group 为 1；叶子不计入深度）。 */
export function getConditionGroupDepth(expression: ConditionExpression | null | undefined): number {
  if (!expression || expression.type !== 'group') return 0
  let maxChildDepth = 0
  for (const child of expression.conditions) {
    if (child.type === 'group') {
      maxChildDepth = Math.max(maxChildDepth, getConditionGroupDepth(child))
    }
  }
  return 1 + maxChildDepth
}

/** 把未知的 config.expression 规整为合法的 ConditionGroup（用于表单初始化）。 */
export function normalizeConditionExpression(value: unknown): ConditionGroup {
  const isValidGroup = (candidate: unknown, depth: number): candidate is ConditionGroup => {
    if (typeof candidate !== 'object' || candidate === null) return false
    const record = candidate as Record<string, unknown>
    if (record.type !== 'group' || (record.logic !== 'and' && record.logic !== 'or')) return false
    if (depth > 3) return false
    if (!Array.isArray(record.conditions) || record.conditions.length === 0) return false
    return record.conditions.every((child) => {
      if (typeof child !== 'object' || child === null) return false
      const childRecord = child as Record<string, unknown>
      if (childRecord.type === 'group') return isValidGroup(childRecord, depth + 1)
      return (
        childRecord.type === 'condition' &&
        typeof childRecord.left === 'string' &&
        typeof childRecord.operator === 'string'
      )
    })
  }
  if (isValidGroup(value, 1)) return value
  return createConditionGroup()
}
