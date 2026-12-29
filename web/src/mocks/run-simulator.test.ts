import { describe, expect, it } from 'vitest'

import type { WorkflowDefinitionJson } from '@/api/types'

import { buildRunPlan } from './run-simulator'

function makeDefinition(agentConfig: Record<string, unknown>): WorkflowDefinitionJson {
  return {
    schemaVersion: 1,
    nodes: [
      {
        id: 'start_1',
        type: 'start',
        name: '开始',
        config: {
          inputs: [{ name: 'query', type: 'string', required: true, description: '' }],
        },
      },
      {
        id: 'agent_1',
        type: 'agent',
        name: '订单助手',
        config: agentConfig,
      },
      {
        id: 'end_1',
        type: 'end',
        name: '结束',
        config: { outputs: [{ name: 'answer', value: '{{ agent_1.text }}' }] },
      },
    ],
    edges: [
      { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'agent_1', targetHandle: 'in' },
      { id: 'e2', source: 'agent_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
    ],
  }
}

function buildPlan(definition: WorkflowDefinitionJson) {
  let nextId = 1
  return buildRunPlan({
    definition,
    runId: 1,
    runMode: 'debug',
    triggerSource: 'web_debug',
    rawInput: { query: '订单 123 到哪了' },
    validatedInput: { query: '订单 123 到哪了' },
    chatModelIds: new Set([1]),
    allocateNodeRunId: () => {
      const id = nextId
      nextId += 1
      return id
    },
  })
}

function agentFinishedStep(result: ReturnType<typeof buildPlan>) {
  return result.plan.find((step) => step.kind === 'node.finished' && step.nodeId === 'agent_1')
}

describe('mock run simulator agent 节点', () => {
  it('带工具时确定性执行两轮并输出 text / iterations / toolCallCount 与日志', () => {
    const result = buildPlan(
      makeDefinition({
        modelConfigId: 1,
        systemPrompt: '你是订单助手',
        userPrompt: '问题：{{ start_1.query }}',
        temperature: 0.3,
        maxTokens: 1024,
        maxIterations: 5,
        tools: [
          {
            type: 'knowledge',
            name: 'search_policy',
            description: '检索售后政策知识库',
            knowledgeBaseId: 1,
            topK: 4,
            scoreThreshold: 0,
          },
          {
            type: 'http',
            name: 'query_order',
            description: '按订单号查询订单接口',
            method: 'GET',
            url: 'https://api.example.com/orders/{{ start_1.query }}',
            headers: [{ key: 'X-Trace', value: '{{ run.id }}' }],
            query: [{ key: 'orderId', value: '{{ start_1.query }}' }],
            bodyType: 'none',
            body: null,
            failOnHttpError: true,
          },
        ],
      }),
    )

    const step = agentFinishedStep(result)
    expect(step?.status).toBe('succeeded')
    const output = step?.output as Record<string, unknown>
    expect(output).toMatchObject({
      iterations: 2,
      toolCallCount: 2,
    })
    expect(String(output.text)).toContain('订单 123 到哪了')

    const input = step?.input as { tools: Record<string, unknown>[] }
    expect(input.tools).toHaveLength(2)
    expect(input.tools[1]).toMatchObject({
      type: 'http',
      url: 'https://api.example.com/orders/订单 123 到哪了',
      headers: [{ key: 'X-Trace', value: '1' }],
      query: [{ key: 'orderId', value: '订单 123 到哪了' }],
    })

    const logs = step?.logs ?? []
    expect(logs.map((log) => log.message)).toEqual([
      'Agent 第 1 轮模型调用完成',
      'Agent 工具调用完成',
      'Agent 工具调用完成',
      'Agent 第 2 轮模型调用完成',
    ])
    expect(logs[0]?.fields).toMatchObject({ iteration: 1, toolCallCount: 2 })
    expect(logs[1]?.fields).toMatchObject({ iteration: 1, tool: 'search_policy', toolType: 'knowledge' })
    expect(logs[2]?.fields).toMatchObject({ iteration: 1, tool: 'query_order', toolType: 'http' })
    expect(result.finalStatus).toBe('succeeded')
  })

  it('无工具时只进行一轮模型调用', () => {
    const result = buildPlan(
      makeDefinition({
        modelConfigId: 1,
        userPrompt: '{{ start_1.query }}',
        maxIterations: 5,
        tools: [],
      }),
    )
    const step = agentFinishedStep(result)
    expect(step?.status).toBe('succeeded')
    expect(step?.output).toMatchObject({ iterations: 1, toolCallCount: 0 })
    expect(step?.logs?.map((log) => log.message)).toEqual(['Agent 第 1 轮模型调用完成'])
  })

  it('工具调用失败以 warn 日志记录，节点本身仍成功', () => {
    const result = buildPlan(
      makeDefinition({
        modelConfigId: 1,
        userPrompt: '{{ start_1.query }}',
        maxIterations: 5,
        tools: [
          {
            type: 'http',
            name: 'query_order',
            description: '失败的请求',
            method: 'GET',
            url: 'https://api.example.com/mock-fail',
            headers: [],
            query: [],
            bodyType: 'none',
            body: null,
            failOnHttpError: true,
          },
        ],
      }),
    )
    const step = agentFinishedStep(result)
    expect(step?.status).toBe('succeeded')
    expect(step?.output).toMatchObject({ iterations: 2, toolCallCount: 1 })
    const warn = step?.logs?.find((log) => log.level === 'warn')
    expect(warn?.message).toBe('Agent 工具调用失败')
    expect(warn?.fields).toMatchObject({ tool: 'query_order', errorCode: 'HTTP_REQUEST_FAILED' })
  })

  it('maxIterations=1 且请求工具调用时节点失败 AGENT_MAX_ITERATIONS', () => {
    const result = buildPlan(
      makeDefinition({
        modelConfigId: 1,
        userPrompt: '{{ start_1.query }}',
        maxIterations: 1,
        tools: [
          {
            type: 'knowledge',
            name: 'search_policy',
            description: '检索',
            knowledgeBaseId: 1,
            topK: 4,
            scoreThreshold: 0,
          },
        ],
      }),
    )
    const step = agentFinishedStep(result)
    expect(step?.status).toBe('failed')
    expect(step?.errorCode).toBe('AGENT_MAX_ITERATIONS')
    expect(step?.logs?.map((log) => log.message)).toEqual(['Agent 第 1 轮模型调用完成'])
    expect(result.finalStatus).toBe('failed')
    expect(result.finalErrorCode).toBe('AGENT_MAX_ITERATIONS')
  })

  it('模型配置不存在时节点失败 MODEL_CONFIG_NOT_FOUND', () => {
    const result = buildPlan(
      makeDefinition({
        modelConfigId: 999,
        userPrompt: '{{ start_1.query }}',
        tools: [],
      }),
    )
    const step = agentFinishedStep(result)
    expect(step?.status).toBe('failed')
    expect(step?.errorCode).toBe('MODEL_CONFIG_NOT_FOUND')
  })
})

function makeJsonParseDefinition(config: Record<string, unknown>): WorkflowDefinitionJson {
  return {
    schemaVersion: 1,
    nodes: [
      {
        id: 'start_1',
        type: 'start',
        name: '开始',
        config: {
          inputs: [{ name: 'query', type: 'string', required: true, description: '' }],
        },
      },
      {
        id: 'json_1',
        type: 'json_parse',
        name: '解析意图',
        config,
      },
      {
        id: 'end_1',
        type: 'end',
        name: '结束',
        config: { outputs: [{ name: 'answer', value: '{{ json_1.value }}' }] },
      },
    ],
    edges: [
      { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'json_1', targetHandle: 'in' },
      { id: 'e2', source: 'json_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
    ],
  }
}

function buildJsonParsePlan(config: Record<string, unknown>, query: unknown) {
  let nextId = 1
  return buildRunPlan({
    definition: makeJsonParseDefinition(config),
    runId: 1,
    runMode: 'debug',
    triggerSource: 'web_debug',
    rawInput: { query },
    validatedInput: { query },
    chatModelIds: new Set<number>(),
    allocateNodeRunId: () => {
      const id = nextId
      nextId += 1
      return id
    },
  })
}

function jsonParseStep(result: ReturnType<typeof buildPlan>) {
  return result.plan.find((step) => step.kind === 'node.finished' && step.nodeId === 'json_1')
}

describe('mock run simulator json_parse 节点', () => {
  const jsonText = JSON.stringify({
    intent: 'refund',
    order: { id: 123, items: [{ name: 'book' }, { name: 'pen' }] },
    active: true,
    empty: null,
  })

  it('解析 JSON 字符串并按点路径与数组下标提取字段，输出 {value}', () => {
    const result = buildJsonParsePlan(
      { input: '{{ start_1.query }}', path: 'order.items[1].name' },
      jsonText,
    )
    const step = jsonParseStep(result)
    expect(step?.status).toBe('succeeded')
    expect(step?.input).toEqual({ input: jsonText, path: 'order.items[1].name' })
    expect(step?.output).toEqual({ value: 'pen' })
    expect(result.finalStatus).toBe('succeeded')
    expect(result.finalOutput).toEqual({ answer: 'pen' })
  })

  it('path 为空时输出整个解析结果（保留原始类型）', () => {
    const result = buildJsonParsePlan({ input: '{{ start_1.query }}', path: '' }, jsonText)
    const step = jsonParseStep(result)
    expect(step?.status).toBe('succeeded')
    expect(step?.output).toEqual({ value: JSON.parse(jsonText) })
    expect(result.finalOutput).toEqual({ answer: JSON.parse(jsonText) })
  })

  it('input 求值结果不是字符串或非法 JSON 时失败 JSON_PARSE_FAILED', () => {
    const nonString = buildJsonParsePlan({ input: '{{ start_1.query }}', path: '' }, { a: 1 })
    expect(jsonParseStep(nonString)?.status).toBe('failed')
    expect(jsonParseStep(nonString)?.errorCode).toBe('JSON_PARSE_FAILED')
    expect(nonString.finalErrorCode).toBe('JSON_PARSE_FAILED')

    const invalidJson = buildJsonParsePlan({ input: '{{ start_1.query }}', path: '' }, '{bad json')
    expect(jsonParseStep(invalidJson)?.status).toBe('failed')
    expect(jsonParseStep(invalidJson)?.errorCode).toBe('JSON_PARSE_FAILED')

    const empty = buildJsonParsePlan({ input: '{{ start_1.query }}', path: '' }, '')
    expect(jsonParseStep(empty)?.errorCode).toBe('JSON_PARSE_FAILED')
  })

  it('路径不存在、下标越界或类型不匹配时失败 JSON_PATH_NOT_FOUND', () => {
    for (const path of ['order.missing', 'order.items[5]', 'intent.value', 'order.items.name']) {
      const result = buildJsonParsePlan({ input: '{{ start_1.query }}', path }, jsonText)
      const step = jsonParseStep(result)
      expect(step?.status).toBe('failed')
      expect(step?.errorCode).toBe('JSON_PATH_NOT_FOUND')
      expect(result.finalErrorCode).toBe('JSON_PATH_NOT_FOUND')
    }
  })
})
