import { describe, expect, it } from 'vitest'

import { EDGE_ID_PATTERN, HANDLE, NODE_ID_PATTERN, NODE_TYPE_META } from './constants'
import { createDefaultDefinition, createDefaultNodeConfig, createEdgeId, createNodeId } from './defaults'
import { NODE_TYPES, SCHEMA_VERSION } from './types'

describe('createDefaultDefinition', () => {
  it('生成与契约一致的默认定义：start_1 → end_1，输入 query，输出 result', () => {
    const def = createDefaultDefinition()

    expect(def.schemaVersion).toBe(SCHEMA_VERSION)
    expect(def.nodes).toHaveLength(2)
    expect(def.edges).toHaveLength(1)

    const [start, end] = def.nodes
    expect(start?.id).toBe('start_1')
    expect(start?.type).toBe('start')
    expect(start?.config).toEqual({
      inputs: [{ name: 'query', type: 'string', required: true, description: '' }],
    })

    expect(end?.id).toBe('end_1')
    expect(end?.type).toBe('end')
    expect(end?.config).toEqual({
      outputs: [{ name: 'result', value: '{{ start_1.query }}' }],
    })

    expect(def.edges[0]).toEqual({
      id: 'e_start_1_end_1',
      source: 'start_1',
      sourceHandle: HANDLE.OUT,
      target: 'end_1',
      targetHandle: HANDLE.IN,
    })
    expect(NODE_ID_PATTERN.test(start?.id ?? '')).toBe(true)
    expect(NODE_ID_PATTERN.test(end?.id ?? '')).toBe(true)
    expect(EDGE_ID_PATTERN.test(def.edges[0]?.id ?? '')).toBe(true)
  })

  it('每次调用返回新的对象，修改返回值不影响下一次调用', () => {
    const first = createDefaultDefinition()
    const start = first.nodes[0]
    if (start?.type === 'start') {
      start.config.inputs.push({ name: 'extra', type: 'string', required: false, description: '' })
    }
    const second = createDefaultDefinition()
    expect(second.nodes[0]?.type === 'start' && second.nodes[0].config.inputs).toHaveLength(1)
  })
})

describe('createDefaultNodeConfig', () => {
  it('为 10 种节点类型返回可序列化的默认配置对象', () => {
    for (const type of NODE_TYPES) {
      const config = createDefaultNodeConfig(type)
      expect(typeof config).toBe('object')
      expect(config).not.toBeNull()
      expect(() => JSON.stringify(config)).not.toThrow()
      // 每次返回新实例
      expect(createDefaultNodeConfig(type)).not.toBe(config)
    }
  })

  it('start / condition / http / knowledge 的默认值符合字段约定', () => {
    expect(createDefaultNodeConfig('start')).toMatchObject({
      inputs: [{ name: 'query', type: 'string', required: true }],
    })
    const condition = createDefaultNodeConfig('condition') as {
      expression: { type: string; logic: string; conditions: unknown[] }
    }
    expect(condition.expression.type).toBe('group')
    expect(condition.expression.logic).toBe('and')
    expect(condition.expression.conditions).toHaveLength(1)

    expect(createDefaultNodeConfig('http')).toMatchObject({
      method: 'GET',
      bodyType: 'none',
      body: null,
      failOnHttpError: true,
    })
    expect(createDefaultNodeConfig('knowledge')).toMatchObject({
      topK: 4,
      scoreThreshold: 0,
    })
    expect(createDefaultNodeConfig('agent')).toEqual({
      modelConfigId: 0,
      systemPrompt: '',
      userPrompt: '',
      temperature: 0.7,
      maxTokens: 1024,
      maxIterations: 5,
      tools: [],
    })
    expect(createDefaultNodeConfig('json_parse')).toEqual({
      input: '',
      path: '',
    })
    expect(createDefaultNodeConfig('human_approval')).toEqual({
      title: '',
      description: '',
    })
    expect(createDefaultNodeConfig('code')).toEqual({
      input: '',
      code: '',
    })
  })

  it('code 节点元信息：默认名、默认超时 5000ms、不支持 retry', () => {
    expect(NODE_TYPE_META.code).toMatchObject({
      label: '代码执行',
      defaultName: '代码执行',
      defaultTimeoutMs: 5000,
      supportsRetry: false,
      targetHandle: 'in',
      sourceHandles: ['out'],
    })
  })

  it('human_approval 节点元信息：默认名、默认超时 300000ms、不支持 retry', () => {
    expect(NODE_TYPE_META.human_approval).toMatchObject({
      label: '人工审批',
      defaultName: '人工审批',
      defaultTimeoutMs: 300000,
      supportsRetry: false,
      targetHandle: 'in',
      sourceHandles: ['out'],
    })
  })

  it('json_parse 节点元信息：默认名、默认超时 5000ms、不支持 retry', () => {
    expect(NODE_TYPE_META.json_parse).toMatchObject({
      label: 'JSON 解析',
      defaultName: 'JSON 解析',
      defaultTimeoutMs: 5000,
      supportsRetry: false,
      targetHandle: 'in',
      sourceHandles: ['out'],
    })
  })
})

describe('createNodeId / createEdgeId', () => {
  it('节点 ID 满足 ^[a-zA-Z][a-zA-Z0-9_]{0,31}$，带类型前缀且不与已有 ID 冲突', () => {
    for (const type of NODE_TYPES) {
      const existing = new Set<string>()
      for (let i = 0; i < 50; i += 1) {
        const id = createNodeId(type, existing)
        expect(NODE_ID_PATTERN.test(id)).toBe(true)
        expect(id.startsWith(`${type}_`)).toBe(true)
        expect(id.length).toBeLessThanOrEqual(32)
        expect(existing.has(id)).toBe(false)
        expect(['run', 'sys']).not.toContain(id)
        existing.add(id)
      }
    }
  })

  it('边 ID 满足 ^[a-zA-Z0-9_-]{1,64}$ 且不重复', () => {
    const existing = new Set<string>()
    for (let i = 0; i < 50; i += 1) {
      const id = createEdgeId(existing)
      expect(EDGE_ID_PATTERN.test(id)).toBe(true)
      expect(existing.has(id)).toBe(false)
      existing.add(id)
    }
  })
})
