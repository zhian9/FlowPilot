import { describe, expect, it } from 'vitest'

import {
  assertWorkflowDefinition,
  definitionToGraph,
  graphToDefinition,
  type WorkflowNodeData,
} from './convert'
import type { WorkflowDefinition } from './types'

/** 模拟从后端拿到的 JSON（含未知字段），通过断言后被转换。 */
function parseDefinition(raw: unknown): WorkflowDefinition {
  assertWorkflowDefinition(raw)
  return raw
}

const complexRaw = {
  schemaVersion: 1,
  nodes: [
    {
      id: 'start_1',
      type: 'start',
      name: '开始',
      position: { x: 0, y: 60 },
      config: {
        inputs: [{ name: 'question', type: 'string', required: true, description: '' }],
      },
    },
    {
      id: 'llm_1',
      type: 'llm',
      name: '意图分类',
      position: { x: 220, y: 60 },
      timeoutMs: 30000,
      retry: { maxAttempts: 2, backoffMs: 500 },
      config: {
        modelConfigId: 3,
        systemPrompt: '你是分类助手',
        userPrompt: '{{ start_1.question }}',
        temperature: 0.2,
        maxTokens: 512,
      },
    },
    {
      id: 'cond_1',
      type: 'condition',
      name: '是否订单问题',
      position: { x: 440, y: 60 },
      config: {
        expression: {
          type: 'group',
          logic: 'and',
          conditions: [
            {
              type: 'condition',
              left: '{{ llm_1.text }}',
              operator: 'contains',
              right: '订单',
            },
          ],
        },
      },
    },
    {
      id: 'http_1',
      type: 'http',
      name: '查询订单',
      position: { x: 660, y: -40 },
      config: {
        method: 'GET',
        url: 'https://api.example.com/orders/{{ start_1.question }}',
        headers: [{ key: 'X-Trace', value: '{{ run.id }}' }],
        query: [],
        bodyType: 'none',
        body: null,
        failOnHttpError: true,
      },
    },
    {
      id: 'llm_2',
      type: 'llm',
      name: '通用回答',
      position: { x: 660, y: 160 },
      config: {
        modelConfigId: 3,
        userPrompt: '{{ start_1.question }}',
      },
    },
    {
      id: 'end_true',
      type: 'end',
      name: '结束（订单）',
      position: { x: 880, y: -40 },
      config: { outputs: [{ name: 'answer', value: '{{ http_1.body }}' }] },
    },
    {
      id: 'end_false',
      type: 'end',
      name: '结束（通用）',
      position: { x: 880, y: 160 },
      config: { outputs: [{ name: 'answer', value: '{{ llm_2.text }}' }] },
    },
  ],
  edges: [
    { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'llm_1', targetHandle: 'in' },
    { id: 'e2', source: 'llm_1', sourceHandle: 'out', target: 'cond_1', targetHandle: 'in' },
    { id: 'e3', source: 'cond_1', sourceHandle: 'true', target: 'http_1', targetHandle: 'in' },
    { id: 'e4', source: 'cond_1', sourceHandle: 'false', target: 'llm_2', targetHandle: 'in' },
    { id: 'e5', source: 'http_1', sourceHandle: 'out', target: 'end_true', targetHandle: 'in' },
    { id: 'e6', source: 'llm_2', sourceHandle: 'out', target: 'end_false', targetHandle: 'in' },
  ],
}

describe('definitionToGraph / graphToDefinition', () => {
  it('往返转换不丢字段：多 end、条件 true/false 分支边、timeoutMs/retry 均保留', () => {
    const definition = parseDefinition(structuredClone(complexRaw))
    const graph = definitionToGraph(definition)

    expect(graph.nodes).toHaveLength(7)
    expect(graph.edges).toHaveLength(6)

    // React Flow 节点：id / type / position / data
    const llmNode = graph.nodes.find((node) => node.id === 'llm_1')
    expect(llmNode?.type).toBe('llm')
    expect(llmNode?.position).toEqual({ x: 220, y: 60 })
    expect(llmNode?.data.kind).toBe('llm')
    expect(llmNode?.data.name).toBe('意图分类')
    expect(llmNode?.data.timeoutMs).toBe(30000)
    expect(llmNode?.data.retry).toEqual({ maxAttempts: 2, backoffMs: 500 })
    expect(llmNode?.data.config).toEqual(complexRaw.nodes[1]?.config)

    // 条件节点两条出边分别保留 true / false handle
    const condEdges = graph.edges.filter((edge) => edge.source === 'cond_1')
    expect(condEdges.map((edge) => edge.sourceHandle).sort()).toEqual(['false', 'true'])
    expect(condEdges.every((edge) => edge.targetHandle === 'in')).toBe(true)
    expect(condEdges.every((edge) => edge.type === 'workflow')).toBe(true)

    // 多个 end 节点
    const endIds = graph.nodes.filter((node) => node.data.kind === 'end').map((node) => node.id)
    expect(endIds.sort()).toEqual(['end_false', 'end_true'])

    // 往返
    const back = graphToDefinition(graph.nodes, graph.edges)
    expect(back).toEqual(definition)
  })

  it('未知字段保留：节点未知字段、config 未知字段、边未知字段', () => {
    const raw = {
      schemaVersion: 1,
      nodes: [
        {
          id: 'start_1',
          type: 'start',
          name: '开始',
          position: { x: 5, y: 6 },
          customMeta: { owner: 'alice', tags: ['a', 'b'] },
          config: {
            inputs: [{ name: 'q', type: 'string', required: true, description: '' }],
            futureOption: { enabled: true },
          },
        },
        {
          id: 'end_1',
          type: 'end',
          name: '结束',
          position: { x: 300, y: 6 },
          config: {
            outputs: [{ name: 'result', value: '{{ start_1.q }}' }],
            futureOutputFlag: 1,
          },
        },
      ],
      edges: [
        {
          id: 'e1',
          source: 'start_1',
          sourceHandle: 'out',
          target: 'end_1',
          targetHandle: 'in',
          note: '主链路',
          weight: 2,
        },
      ],
    }
    const definition = parseDefinition(raw)
    const graph = definitionToGraph(definition)

    const startNode = graph.nodes[0]
    expect(startNode?.data.extra).toEqual({ customMeta: { owner: 'alice', tags: ['a', 'b'] } })
    expect(startNode?.data.config.futureOption).toEqual({ enabled: true })
    expect(graph.edges[0]?.data?.extra).toEqual({ note: '主链路', weight: 2 })

    const back = graphToDefinition(graph.nodes, graph.edges)
    expect(back).toEqual(raw)
  })

  it('position 缺省时按 {0,0} 处理；未提供的可选字段不凭空生成', () => {
    const raw = {
      schemaVersion: 1,
      nodes: [
        {
          id: 'start_1',
          type: 'start',
          config: { inputs: [{ name: 'q', type: 'string', required: true, description: '' }] },
        },
        {
          id: 'end_1',
          type: 'end',
          config: { outputs: [{ name: 'result', value: '{{ start_1.q }}' }] },
        },
      ],
      edges: [
        { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
      ],
    }
    const definition = parseDefinition(raw)
    const graph = definitionToGraph(definition)

    expect(graph.nodes[0]?.position).toEqual({ x: 0, y: 0 })
    expect(graph.nodes[0]?.data).not.toHaveProperty('name')
    expect(graph.nodes[0]?.data).not.toHaveProperty('timeoutMs')
    expect(graph.nodes[0]?.data).not.toHaveProperty('retry')
    expect(graph.nodes[0]?.data).not.toHaveProperty('extra')
    expect(graph.nodes[0]?.data).not.toHaveProperty('originalType')

    const back = graphToDefinition(graph.nodes, graph.edges)
    const backStart = back.nodes[0] as unknown as Record<string, unknown>
    expect(backStart.position).toEqual({ x: 0, y: 0 })
    expect(backStart).not.toHaveProperty('name')
    expect(backStart).not.toHaveProperty('timeoutMs')
    expect(backStart).not.toHaveProperty('retry')
    expect(backStart).not.toHaveProperty('originalType')
  })

  it('画布上的编辑（位置、名称、config）会反映到导出的定义，其余字段保持', () => {
    const definition = parseDefinition(structuredClone(complexRaw))
    const graph = definitionToGraph(definition)

    const llmNode = graph.nodes.find((node) => node.id === 'llm_1')
    expect(llmNode).toBeDefined()
    if (!llmNode) return

    llmNode.position = { x: 999, y: 888 }
    const data = llmNode.data as WorkflowNodeData
    data.name = '重命名后的 LLM'
    data.config = { ...data.config, temperature: 0.9 }

    const back = graphToDefinition(graph.nodes, graph.edges)
    const backLlm = back.nodes.find((node) => node.id === 'llm_1') as unknown as {
      name?: string
      position?: { x: number; y: number }
      timeoutMs?: number
      retry?: unknown
      config?: Record<string, unknown>
    }
    expect(backLlm.position).toEqual({ x: 999, y: 888 })
    expect(backLlm.name).toBe('重命名后的 LLM')
    expect(backLlm.config?.temperature).toBe(0.9)
    expect(backLlm.config?.modelConfigId).toBe(3)
    expect(backLlm.timeoutMs).toBe(30000)
    expect(backLlm.retry).toEqual({ maxAttempts: 2, backoffMs: 500 })
  })

  it('agent 节点作为已知类型加载与导出（可编辑 tools 等配置）', () => {
    const raw = {
      schemaVersion: 1,
      nodes: [
        {
          id: 'agent_1',
          type: 'agent',
          name: '订单助手',
          position: { x: 1, y: 2 },
          timeoutMs: 180000,
          retry: { maxAttempts: 2, backoffMs: 1000 },
          config: {
            modelConfigId: 3,
            systemPrompt: '你是订单助手',
            userPrompt: '{{ start_1.question }}',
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
                url: 'https://api.example.com/orders',
                headers: [],
                query: [{ key: 'orderId', value: '{{ start_1.orderId }}' }],
                bodyType: 'none',
                body: null,
                failOnHttpError: true,
              },
            ],
          },
        },
      ],
      edges: [],
    }
    const definition = parseDefinition(raw)
    const graph = definitionToGraph(definition)

    expect(graph.nodes[0]?.type).toBe('agent')
    expect(graph.nodes[0]?.data.kind).toBe('agent')
    expect(graph.nodes[0]?.data.originalType).toBeUndefined()
    expect(graph.nodes[0]?.data.config).toEqual(raw.nodes[0]?.config)

    const back = graphToDefinition(graph.nodes, graph.edges)
    expect(back).toEqual(raw)
  })

  it('保留类型（如 human_approval / code）映射为 unknown 节点并在导出时还原原 type', () => {
    const raw = {
      schemaVersion: 1,
      nodes: [
        {
          id: 'code_1',
          type: 'code',
          name: '代码节点',
          position: { x: 1, y: 2 },
          config: { goal: 'x' },
        },
      ],
      edges: [],
    }
    const definition = parseDefinition(raw)
    const graph = definitionToGraph(definition)

    expect(graph.nodes[0]?.type).toBe('unknown')
    expect(graph.nodes[0]?.data.kind).toBe('unknown')
    expect(graph.nodes[0]?.data.originalType).toBe('code')
    expect(graph.nodes[0]?.data.config).toEqual({ goal: 'x' })

    const back = graphToDefinition(graph.nodes, graph.edges)
    expect(back).toEqual(raw)
  })

  it('转换结果为深拷贝：修改画布数据不影响原定义对象', () => {
    const definition = parseDefinition(structuredClone(complexRaw))
    const graph = definitionToGraph(definition)
    graph.nodes[1]!.data.config.modelConfigId = 99
    expect((definition.nodes[1]?.config as { modelConfigId?: number }).modelConfigId).toBe(3)

    const back = graphToDefinition(graph.nodes, graph.edges)
    ;(back.nodes[1] as { config: unknown }).config = {}
    expect(graph.nodes[1]?.data.config.modelConfigId).toBe(99)
  })
})

describe('assertWorkflowDefinition', () => {
  it('接受合法结构', () => {
    expect(() => assertWorkflowDefinition(structuredClone(complexRaw))).not.toThrow()
  })

  it('拒绝非法结构并给出可读错误', () => {
    expect(() => assertWorkflowDefinition(null)).toThrow(/格式不正确/)
    expect(() => assertWorkflowDefinition({ schemaVersion: 1, nodes: [] })).toThrow(/nodes 或 edges/)
    expect(() =>
      assertWorkflowDefinition({ schemaVersion: 1, nodes: [{ id: 'a', type: 'start' }], edges: [] }),
    ).toThrow(/config/)
    expect(() =>
      assertWorkflowDefinition({
        schemaVersion: 1,
        nodes: [],
        edges: [{ id: 'e1', source: 'a' }],
      }),
    ).toThrow(/edges\[0\]/)
  })
})
