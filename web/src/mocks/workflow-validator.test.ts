import { describe, expect, it } from 'vitest'

import { createDefaultDefinition } from '@/features/workflow/definition'

import { validateDefinitionStructure, validateWorkflowDefinition } from './workflow-validator'

const ctx = { chatModelConfigIds: new Set<number>([1]), knowledgeBaseIds: new Set<number>([1]) }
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

  it('条件分支各自的 end 引用本分支内节点（支配关系）合法', () => {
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
    expect(errors).toEqual([])
  })

  it('两个分支汇入同一 end 时引用分支内节点返回 NON_ANCESTOR_REF', () => {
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
        name: '开始',
        config: { inputs: [{ name: 'query', type: 'string', required: true, description: '' }] },
      },
      {
        id: 'cond_1',
        type: 'condition',
        name: '条件',
        config: {
          expression: {
            type: 'group',
            logic: 'and',
            conditions: [{ type: 'condition', left: '{{ start_1.query }}', operator: 'is_empty' }],
          },
        },
      },
      { id: 'http_t', type: 'http', name: 'http_t', config: httpConfig },
      { id: 'http_f', type: 'http', name: 'http_f', config: httpConfig },
      {
        id: 'end_1',
        type: 'end',
        name: '汇合结束',
        config: { outputs: [{ name: 'answer', value: '{{ http_t.body }}' }] },
      },
    ] as typeof def.nodes
    def.edges = [
      { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'cond_1', targetHandle: 'in' },
      { id: 'e2', source: 'cond_1', sourceHandle: 'true', target: 'http_t', targetHandle: 'in' },
      { id: 'e3', source: 'cond_1', sourceHandle: 'false', target: 'http_f', targetHandle: 'in' },
      { id: 'e4', source: 'http_t', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
      { id: 'e5', source: 'http_f', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
    ]
    const errors = validateWorkflowDefinition(def, ctx)
    expect(errors).toHaveLength(1)
    expect(errors[0]).toMatchObject({ code: 'NON_ANCESTOR_REF', nodeId: 'end_1' })
  })

  it('分支 end 引用其他分支或分支前的非支配节点返回 NON_ANCESTOR_REF', () => {
    const def = createDefaultDefinition()
    def.nodes = [
      {
        id: 'start_1',
        type: 'start',
        config: { inputs: [{ name: 'query', type: 'string', required: true, description: '' }] },
      },
      {
        id: 'cond_1',
        type: 'condition',
        config: {
          expression: {
            type: 'group',
            logic: 'and',
            conditions: [{ type: 'condition', left: '{{ start_1.query }}', operator: 'is_empty' }],
          },
        },
      },
      { id: 'llm_1', type: 'llm', config: { modelConfigId: 1, userPrompt: '{{ start_1.query }}' } },
      { id: 'llm_2', type: 'llm', config: { modelConfigId: 1, userPrompt: '{{ start_1.query }}' } },
      {
        id: 'end_true',
        type: 'end',
        config: { outputs: [{ name: 'answer', value: '{{ llm_1.text }}{{ llm_2.text }}' }] },
      },
      { id: 'end_false', type: 'end', config: { outputs: [{ name: 'result', value: '' }] } },
    ] as typeof def.nodes
    def.edges = [
      { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'cond_1', targetHandle: 'in' },
      { id: 'e2', source: 'cond_1', sourceHandle: 'true', target: 'llm_1', targetHandle: 'in' },
      { id: 'e3', source: 'llm_1', sourceHandle: 'out', target: 'end_true', targetHandle: 'in' },
      { id: 'e4', source: 'cond_1', sourceHandle: 'false', target: 'llm_2', targetHandle: 'in' },
      { id: 'e5', source: 'llm_2', sourceHandle: 'out', target: 'end_false', targetHandle: 'in' },
    ]
    const errors = validateWorkflowDefinition(def, ctx)
    expect(errors.some((e) => e.code === 'NON_ANCESTOR_REF' && e.nodeId === 'end_true')).toBe(true)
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

  it('agent 节点：合法配置与工具引用校验通过', () => {
    const def = {
      schemaVersion: 1,
      nodes: [
        {
          id: 'start_1',
          type: 'start',
          config: { inputs: [{ name: 'question', type: 'string', required: true, description: '' }] },
        },
        {
          id: 'agent_1',
          type: 'agent',
          name: '订单助手',
          config: {
            modelConfigId: 1,
            systemPrompt: '你是订单助手',
            userPrompt: '问题：{{ start_1.question }}',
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
                query: [{ key: 'orderId', value: '{{ start_1.question }}' }],
                bodyType: 'none',
                body: null,
                failOnHttpError: true,
              },
            ],
          },
        },
        {
          id: 'end_1',
          type: 'end',
          config: { outputs: [{ name: 'answer', value: '{{ agent_1.text }}' }] },
        },
      ],
      edges: [
        { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'agent_1', targetHandle: 'in' },
        { id: 'e2', source: 'agent_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
      ],
    }
    expect(validateWorkflowDefinition(def, ctx)).toEqual([])
  })

  it('agent 节点：配置/工具错误返回 INVALID_CONFIG，资源缺失返回对应错误码', () => {
    const def = {
      schemaVersion: 1,
      nodes: [
        {
          id: 'start_1',
          type: 'start',
          config: { inputs: [{ name: 'question', type: 'string', required: true, description: '' }] },
        },
        {
          id: 'agent_1',
          type: 'agent',
          config: {
            modelConfigId: 999,
            userPrompt: 123,
            maxIterations: 11,
            tools: [
              {
                type: 'knowledge',
                name: 'dup',
                description: '',
                knowledgeBaseId: 999,
              },
              {
                type: 'http',
                name: 'dup',
                description: 'x',
                method: 'BAD',
                url: 'ftp://example.com',
              },
            ],
          },
        },
        {
          id: 'end_1',
          type: 'end',
          config: { outputs: [{ name: 'answer', value: '' }] },
        },
      ],
      edges: [
        { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'agent_1', targetHandle: 'in' },
        { id: 'e2', source: 'agent_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
      ],
    }
    const errors = validateWorkflowDefinition(def, ctx)
    expect(errors.map((e) => e.code)).toEqual(
      expect.arrayContaining(['MODEL_CONFIG_NOT_FOUND', 'INVALID_CONFIG', 'KNOWLEDGE_BASE_NOT_FOUND']),
    )
    const paths = errors.map((e) => e.path)
    expect(paths).toContain('nodes[1].config.modelConfigId')
    expect(paths).toContain('nodes[1].config.userPrompt')
    expect(paths).toContain('nodes[1].config.maxIterations')
    expect(paths).toContain('nodes[1].config.tools[0].knowledgeBaseId')
    expect(paths).toContain('nodes[1].config.tools[1].url')
    expect(errors.filter((e) => e.nodeId === 'agent_1').length).toBeGreaterThan(0)

    // 工具超过 5 项
    const tooMany = {
      ...def,
      nodes: [
        def.nodes[0],
        {
          ...def.nodes[1],
          config: {
            modelConfigId: 1,
            userPrompt: 'hi',
            tools: Array.from({ length: 6 }, (_, i) => ({
              type: 'knowledge',
              name: `tool_${i}`,
              description: 'd',
              knowledgeBaseId: 1,
            })),
          },
        },
        def.nodes[2],
      ],
    }
    expect(codes(validateWorkflowDefinition(tooMany, ctx))).toContain('INVALID_CONFIG')
  })

  it('agent 模板引用非祖先节点返回 NON_ANCESTOR_REF', () => {
    const def = createDefaultDefinition()
    def.nodes.splice(1, 0, {
      id: 'agent_1',
      type: 'agent',
      name: 'Agent',
      config: { modelConfigId: 1, userPrompt: '{{ end_1.result }}', tools: [] },
    } as (typeof def.nodes)[number])
    def.edges = [
      { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'agent_1', targetHandle: 'in' },
      { id: 'e2', source: 'agent_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
    ]
    const errors = validateWorkflowDefinition(def, ctx)
    expect(errors.some((e) => e.code === 'NON_ANCESTOR_REF' && e.nodeId === 'agent_1')).toBe(true)
  })

  it('json_parse 节点：合法配置与祖先模板引用校验通过', () => {
    const def = {
      schemaVersion: 1,
      nodes: [
        {
          id: 'start_1',
          type: 'start',
          config: { inputs: [{ name: 'query', type: 'string', required: true, description: '' }] },
        },
        {
          id: 'json_1',
          type: 'json_parse',
          name: '解析意图',
          config: { input: '{{ start_1.query }}', path: 'order.items[0].name' },
        },
        {
          id: 'end_1',
          type: 'end',
          config: { outputs: [{ name: 'answer', value: '{{ json_1.value }}' }] },
        },
      ],
      edges: [
        { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'json_1', targetHandle: 'in' },
        { id: 'e2', source: 'json_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
      ],
    }
    expect(validateWorkflowDefinition(def, ctx)).toEqual([])
  })

  it('json_parse 节点：path 非法/过长、input 过长、retry 与非祖先引用均报错', () => {
    const baseNode = {
      id: 'start_1',
      type: 'start',
      config: { inputs: [{ name: 'query', type: 'string', required: true, description: '' }] },
    }
    const endNode = {
      id: 'end_1',
      type: 'end',
      config: { outputs: [{ name: 'answer', value: '' }] },
    }
    const defWith = (parseNode: Record<string, unknown>) => ({
      schemaVersion: 1,
      nodes: [baseNode, parseNode, endNode],
      edges: [
        { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'json_1', targetHandle: 'in' },
        { id: 'e2', source: 'json_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
      ],
    })

    const pathErrors = validateWorkflowDefinition(
      defWith({
        id: 'json_1',
        type: 'json_parse',
        config: { input: '{{ start_1.query }}', path: 'order..id' },
      }),
      ctx,
    )
    expect(pathErrors.some((e) => e.code === 'INVALID_CONFIG' && e.path === 'nodes[1].config.path')).toBe(
      true,
    )

    const longPath = validateWorkflowDefinition(
      defWith({
        id: 'json_1',
        type: 'json_parse',
        config: { input: '{{ start_1.query }}', path: `a${'b'.repeat(200)}` },
      }),
      ctx,
    )
    expect(longPath.some((e) => e.code === 'INVALID_CONFIG' && e.path === 'nodes[1].config.path')).toBe(
      true,
    )

    const longInput = validateWorkflowDefinition(
      defWith({
        id: 'json_1',
        type: 'json_parse',
        config: { input: 'x'.repeat(2001), path: '' },
      }),
      ctx,
    )
    expect(longInput.some((e) => e.code === 'INVALID_CONFIG' && e.path === 'nodes[1].config.input')).toBe(
      true,
    )

    const retryErrors = validateWorkflowDefinition(
      defWith({
        id: 'json_1',
        type: 'json_parse',
        retry: { maxAttempts: 2, backoffMs: 500 },
        config: { input: '{{ start_1.query }}', path: '' },
      }),
      ctx,
    )
    expect(
      retryErrors.some((e) => e.code === 'INVALID_CONFIG' && e.path === 'nodes[1].retry'),
    ).toBe(true)

    const nonAncestor = validateWorkflowDefinition(
      defWith({
        id: 'json_1',
        type: 'json_parse',
        config: { input: '{{ end_1.answer }}', path: '' },
      }),
      ctx,
    )
    expect(
      nonAncestor.some((e) => e.code === 'NON_ANCESTOR_REF' && e.nodeId === 'json_1'),
    ).toBe(true)
  })

  it('human_approval 节点：合法模板标题/说明通过校验', () => {
    const def = {
      schemaVersion: 1,
      nodes: [
        {
          id: 'start_1',
          type: 'start',
          config: { inputs: [{ name: 'query', type: 'string', required: true, description: '' }] },
        },
        {
          id: 'approval_1',
          type: 'human_approval',
          name: '人工确认',
          config: {
            title: '确认处理：{{ start_1.query }}',
            description: '问题：{{ start_1.query }}',
          },
        },
        {
          id: 'end_1',
          type: 'end',
          config: { outputs: [{ name: 'result', value: '{{ approval_1.comment }}' }] },
        },
      ],
      edges: [
        { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'approval_1', targetHandle: 'in' },
        { id: 'e2', source: 'approval_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
      ],
    }
    expect(validateWorkflowDefinition(def, ctx)).toEqual([])
  })

  it('human_approval 节点：缺 title/超长、retry 与非祖先模板引用报错', () => {
    const baseStart = {
      id: 'start_1',
      type: 'start',
      config: { inputs: [{ name: 'query', type: 'string', required: true, description: '' }] },
    }
    const baseEnd = {
      id: 'end_1',
      type: 'end',
      config: { outputs: [{ name: 'result', value: '' }] },
    }
    const defWith = (approvalNode: Record<string, unknown>) => ({
      schemaVersion: 1,
      nodes: [baseStart, approvalNode, baseEnd],
      edges: [
        { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'approval_1', targetHandle: 'in' },
        { id: 'e2', source: 'approval_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
      ],
    })

    const missing = validateWorkflowDefinition(
      defWith({ id: 'approval_1', type: 'human_approval', config: { description: 'x' } }),
      ctx,
    )
    expect(missing.some((e) => e.code === 'INVALID_CONFIG' && e.path === 'nodes[1].config.title')).toBe(
      true,
    )

    const tooLong = validateWorkflowDefinition(
      defWith({
        id: 'approval_1',
        type: 'human_approval',
        config: { title: 'x'.repeat(201), description: 'y'.repeat(2001) },
      }),
      ctx,
    )
    const paths = tooLong.map((e) => e.path)
    expect(paths).toContain('nodes[1].config.title')
    expect(paths).toContain('nodes[1].config.description')

    const retry = validateWorkflowDefinition(
      defWith({
        id: 'approval_1',
        type: 'human_approval',
        retry: { maxAttempts: 2, backoffMs: 500 },
        config: { title: '确认' },
      }),
      ctx,
    )
    expect(retry.some((e) => e.code === 'INVALID_CONFIG' && e.path === 'nodes[1].retry')).toBe(true)

    const nonAncestor = validateWorkflowDefinition(
      defWith({
        id: 'approval_1',
        type: 'human_approval',
        config: { title: '{{ end_1.result }}' },
      }),
      ctx,
    )
    expect(nonAncestor.some((e) => e.code === 'NON_ANCESTOR_REF' && e.nodeId === 'approval_1')).toBe(
      true,
    )

    const codeNode = validateWorkflowDefinition(
      defWith({ id: 'approval_1', type: 'custom_node', config: {} }),
      ctx,
    )
    expect(codeNode.some((e) => e.code === 'UNKNOWN_NODE_TYPE' && e.nodeId === 'approval_1')).toBe(
      true,
    )
  })

  it('code 节点：合法 input 模板与代码通过校验', () => {
    const def = {
      schemaVersion: 1,
      nodes: [
        {
          id: 'start_1',
          type: 'start',
          config: { inputs: [{ name: 'query', type: 'string', required: true, description: '' }] },
        },
        {
          id: 'code_1',
          type: 'code',
          name: '格式化结果',
          config: {
            input: '{{ start_1.query }}',
            code: 'return { len: input.length };',
          },
        },
        {
          id: 'end_1',
          type: 'end',
          config: { outputs: [{ name: 'result', value: '{{ code_1.value }}' }] },
        },
      ],
      edges: [
        { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'code_1', targetHandle: 'in' },
        { id: 'e2', source: 'code_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
      ],
    }
    expect(validateWorkflowDefinition(def, ctx)).toEqual([])
  })

  it('code 节点：空白/超长 code、超长 input、retry 与非祖先模板引用报错', () => {
    const baseStart = {
      id: 'start_1',
      type: 'start',
      config: { inputs: [{ name: 'query', type: 'string', required: true, description: '' }] },
    }
    const baseEnd = {
      id: 'end_1',
      type: 'end',
      config: { outputs: [{ name: 'result', value: '' }] },
    }
    const defWith = (codeNode: Record<string, unknown>) => ({
      schemaVersion: 1,
      nodes: [baseStart, codeNode, baseEnd],
      edges: [
        { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'code_1', targetHandle: 'in' },
        { id: 'e2', source: 'code_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
      ],
    })

    const blankCode = validateWorkflowDefinition(
      defWith({ id: 'code_1', type: 'code', config: { input: '{{ start_1.query }}', code: '   ' } }),
      ctx,
    )
    expect(blankCode.some((e) => e.code === 'INVALID_CONFIG' && e.path === 'nodes[1].config.code')).toBe(
      true,
    )

    const tooLong = validateWorkflowDefinition(
      defWith({
        id: 'code_1',
        type: 'code',
        config: { input: 'x'.repeat(2001), code: 'x'.repeat(4001) },
      }),
      ctx,
    )
    const paths = tooLong.map((e) => e.path)
    expect(paths).toContain('nodes[1].config.input')
    expect(paths).toContain('nodes[1].config.code')

    const retry = validateWorkflowDefinition(
      defWith({
        id: 'code_1',
        type: 'code',
        retry: { maxAttempts: 2, backoffMs: 500 },
        config: { input: '{{ start_1.query }}', code: 'return 1;' },
      }),
      ctx,
    )
    expect(retry.some((e) => e.code === 'INVALID_CONFIG' && e.path === 'nodes[1].retry')).toBe(true)

    const nonAncestor = validateWorkflowDefinition(
      defWith({
        id: 'code_1',
        type: 'code',
        config: { input: '{{ end_1.result }}', code: 'return 1;' },
      }),
      ctx,
    )
    expect(nonAncestor.some((e) => e.code === 'NON_ANCESTOR_REF' && e.nodeId === 'code_1')).toBe(
      true,
    )

    const customNode = validateWorkflowDefinition(
      defWith({ id: 'code_1', type: 'custom_node', config: {} }),
      ctx,
    )
    expect(customNode.some((e) => e.code === 'UNKNOWN_NODE_TYPE' && e.nodeId === 'code_1')).toBe(
      true,
    )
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
