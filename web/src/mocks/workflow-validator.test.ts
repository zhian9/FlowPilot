import { describe, expect, it } from 'vitest'

import { createDefaultDefinition } from '@/features/workflow/definition'

import { validateDefinitionStructure, validateWorkflowDefinition } from './workflow-validator'

const ctx = { chatModelConfigIds: new Set<number>([1]) }
const codes = (errors: { code: string }[]) => errors.map((error) => error.code)

describe('mock workflow validator', () => {
  it('默认定义校验通过', () => {
    expect(validateWorkflowDefinition(createDefaultDefinition(), ctx)).toEqual([])
  })

  it('缺少 end 节点返回 MISSING_END', () => {
    const def = createDefaultDefinition()
    def.nodes = def.nodes.filter((node) => node.type !== 'end')
    def.edges = []
    expect(codes(validateWorkflowDefinition(def, ctx))).toContain('MISSING_END')
  })

  it('引用非祖先节点返回 NON_ANCESTOR_REF', () => {
    const def = createDefaultDefinition()
    def.nodes.push({
      id: 'llm_1',
      type: 'llm',
      name: 'LLM',
      config: { modelConfigId: 1, userPrompt: '{{ end_1.result }}' },
    } as (typeof def.nodes)[number])
    const errors = validateWorkflowDefinition(def, ctx)
    const error = errors.find((item) => item.code === 'NON_ANCESTOR_REF')
    expect(error?.nodeId).toBe('llm_1')
  })

  it('end 引用可能被跳过的节点返回 NON_ANCESTOR_REF', () => {
    const def = createDefaultDefinition()
    def.nodes = [
      {
        id: 'start_1',
        type: 'start',
        name: '开始',
        position: { x: 0, y: 0 },
        config: { inputs: [{ name: 'query', type: 'string', required: true, description: '' }] },
      },
      {
        id: 'cond_1',
        type: 'condition',
        name: '条件',
        position: { x: 200, y: 0 },
        config: {
          expression: {
            type: 'group',
            logic: 'and',
            conditions: [{ type: 'condition', left: '{{ start_1.query }}', operator: 'is_empty' }],
          },
        },
      },
      {
        id: 'llm_1',
        type: 'llm',
        name: 'LLM',
        position: { x: 400, y: -80 },
        config: { modelConfigId: 1, userPrompt: '{{ start_1.query }}' },
      },
      {
        id: 'end_true',
        type: 'end',
        name: '是',
        position: { x: 600, y: -80 },
        config: { outputs: [{ name: 'answer', value: '{{ llm_1.text }}' }] },
      },
      {
        id: 'end_false',
        type: 'end',
        name: '否',
        position: { x: 600, y: 80 },
        config: { outputs: [{ name: 'result', value: '' }] },
      },
    ] as typeof def.nodes
    def.edges = [
      { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'cond_1', targetHandle: 'in' },
      { id: 'e2', source: 'cond_1', sourceHandle: 'true', target: 'llm_1', targetHandle: 'in' },
      { id: 'e3', source: 'llm_1', sourceHandle: 'out', target: 'end_true', targetHandle: 'in' },
      { id: 'e4', source: 'cond_1', sourceHandle: 'false', target: 'end_false', targetHandle: 'in' },
    ]
    const errors = validateWorkflowDefinition(def, ctx)
    expect(errors).toHaveLength(1)
    expect(errors[0]).toMatchObject({ code: 'NON_ANCESTOR_REF', nodeId: 'end_true' })
  })

  it('存在环时返回 GRAPH_CYCLE', () => {
    const def = createDefaultDefinition()
    const httpConfig = {
      method: 'GET',
      url: 'https://example.com/orders',
      headers: [],
      query: [],
      bodyType: 'none',
      body: null,
      failOnHttpError: true,
    }
    def.nodes = [
      {
        id: 'start_1',
        type: 'start',
        config: { inputs: [{ name: 'query', type: 'string', required: true, description: '' }] },
      },
      { id: 'http_a', type: 'http', config: httpConfig },
      { id: 'http_b', type: 'http', config: httpConfig },
      {
        id: 'end_1',
        type: 'end',
        config: { outputs: [{ name: 'result', value: '' }] },
      },
    ] as typeof def.nodes
    def.edges = [
      { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'http_a', targetHandle: 'in' },
      { id: 'e2', source: 'http_a', sourceHandle: 'out', target: 'http_b', targetHandle: 'in' },
      { id: 'e3', source: 'http_b', sourceHandle: 'out', target: 'http_a', targetHandle: 'in' },
      { id: 'e4', source: 'http_b', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
    ]
    const errors = validateWorkflowDefinition(def, ctx)
    expect(codes(errors)).toContain('GRAPH_CYCLE')
  })

  it('llm 引用不存在的模型配置返回 MODEL_CONFIG_NOT_FOUND', () => {
    const def = createDefaultDefinition()
    def.nodes[1] = {
      id: 'end_1',
      type: 'end',
      name: '结束',
      position: { x: 360, y: 80 },
      config: { outputs: [{ name: 'result', value: '' }] },
    }
    def.nodes.splice(1, 0, {
      id: 'llm_1',
      type: 'llm',
      name: 'LLM',
      position: { x: 200, y: 80 },
      config: { modelConfigId: 999, userPrompt: '{{ start_1.query }}' },
    } as (typeof def.nodes)[number])
    def.edges = [
      { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'llm_1', targetHandle: 'in' },
      { id: 'e2', source: 'llm_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
    ]
    const errors = validateWorkflowDefinition(def, ctx)
    expect(errors.some((e) => e.code === 'MODEL_CONFIG_NOT_FOUND' && e.nodeId === 'llm_1')).toBe(true)
  })

  it('结构校验拒绝非法结构', () => {
    expect(validateDefinitionStructure(null)[0]?.code).toBe('SCHEMA_INVALID')
    expect(validateDefinitionStructure({ schemaVersion: 2, nodes: [], edges: [] })[0]?.code).toBe(
      'SCHEMA_INVALID',
    )
    expect(
      validateDefinitionStructure({ schemaVersion: 1, nodes: [], edges: [], extra: 1 }).some(
        (e) => e.code === 'SCHEMA_INVALID',
      ),
    ).toBe(true)
  })
})
