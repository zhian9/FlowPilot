import { describe, expect, it } from 'vitest'

import type { ValidationError } from '@/api'

import type { WorkflowDefinition } from './types'
import {
  createEmptyValidation,
  normalizeValidation,
  resolveValidationTarget,
} from './validation'

const definition = {
  schemaVersion: 1,
  nodes: [
    {
      id: 'start_1',
      type: 'start',
      config: { inputs: [{ name: 'q', type: 'string', required: true, description: '' }] },
    },
    {
      id: 'llm_1',
      type: 'llm',
      config: { modelConfigId: 1, userPrompt: 'hi' },
    },
    {
      id: 'end_1',
      type: 'end',
      config: { outputs: [{ name: 'result', value: '' }] },
    },
  ],
  edges: [
    { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'llm_1', targetHandle: 'in' },
    { id: 'e2', source: 'llm_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
  ],
} as unknown as WorkflowDefinition

describe('resolveValidationTarget', () => {
  it('优先使用 nodeId', () => {
    const error: ValidationError = { code: 'INVALID_CONFIG', nodeId: 'llm_1', message: 'x' }
    expect(resolveValidationTarget(error, definition)).toEqual({ nodeId: 'llm_1', edgeId: null })
  })

  it('nodeId 为 null 时使用 edgeId', () => {
    const error: ValidationError = {
      code: 'INVALID_HANDLE',
      nodeId: null,
      edgeId: 'e2',
      message: 'x',
    }
    expect(resolveValidationTarget(error, definition)).toEqual({ nodeId: null, edgeId: 'e2' })
  })

  it('没有 nodeId/edgeId 时按 path 的 nodes[i] / edges[i] 解析到当前定义', () => {
    const nodeError: ValidationError = {
      code: 'NON_ANCESTOR_REF',
      nodeId: null,
      edgeId: null,
      path: 'nodes[1].config.userPrompt',
      message: 'x',
    }
    expect(resolveValidationTarget(nodeError, definition)).toEqual({
      nodeId: 'llm_1',
      edgeId: null,
    })

    const edgeError: ValidationError = {
      code: 'DUPLICATE_EDGE',
      nodeId: null,
      edgeId: null,
      path: 'edges[1]',
      message: 'x',
    }
    expect(resolveValidationTarget(edgeError, definition)).toEqual({
      nodeId: null,
      edgeId: 'e2',
    })
  })

  it('路径越界或无法解析时归为全局错误', () => {
    expect(
      resolveValidationTarget({ code: 'SIZE_EXCEEDED', path: 'nodes[99]', message: 'x' }, definition),
    ).toEqual({ nodeId: null, edgeId: null })
    expect(
      resolveValidationTarget({ code: 'MISSING_END', path: '', message: 'x' }, definition),
    ).toEqual({ nodeId: null, edgeId: null })
  })
})

describe('normalizeValidation', () => {
  it('按节点 / 边 / 全局分组并保持原顺序', () => {
    const errors: ValidationError[] = [
      { code: 'GRAPH_CYCLE', nodeId: 'llm_1', message: '存在环' },
      { code: 'INVALID_HANDLE', edgeId: 'e2', message: 'handle 不对' },
      { code: 'MISSING_END', message: '缺少结束节点' },
      { code: 'INVALID_CONFIG', nodeId: 'llm_1', message: '缺少 modelConfigId' },
      { code: 'NON_ANCESTOR_REF', nodeId: null, edgeId: null, path: 'nodes[2].config.outputs[0]', message: 'end 引用了不支配它的节点' },
    ]

    const normalized = normalizeValidation(errors, definition)

    expect(normalized.valid).toBe(false)
    expect(normalized.errors).toHaveLength(5)
    expect(normalized.nodeErrors.llm_1?.map((e) => e.code)).toEqual(['GRAPH_CYCLE', 'INVALID_CONFIG'])
    expect(normalized.nodeErrors.end_1?.map((e) => e.code)).toEqual(['NON_ANCESTOR_REF'])
    expect(normalized.edgeErrors.e2?.map((e) => e.code)).toEqual(['INVALID_HANDLE'])
    expect(normalized.globalErrors.map((e) => e.code)).toEqual(['MISSING_END'])
    expect(normalized.globalErrors[0]).toBe(errors[2])
  })

  it('没有错误时 valid=true，各分组为空', () => {
    expect(normalizeValidation([], definition)).toEqual(createEmptyValidation())
    expect(createEmptyValidation().valid).toBe(true)
    expect(createEmptyValidation().errors).toEqual([])
  })

  it('每次 createEmptyValidation 返回独立对象', () => {
    const a = createEmptyValidation()
    const b = createEmptyValidation()
    a.nodeErrors.x = [{ code: 'X', message: 'x' }]
    expect(b.nodeErrors).toEqual({})
  })
})
