import { describe, expect, it } from 'vitest'

import {
  computeAncestors,
  getNodeOutputFields,
  getVariableGroups,
  type VariableGraphEdge,
  type VariableGraphNode,
} from './variables'

const nodes: VariableGraphNode[] = [
  {
    id: 'start_1',
    type: 'start',
    config: { inputs: [{ name: 'question', type: 'string' }, { name: 'orderId', type: 'string' }] },
  },
  { id: 'llm_1', type: 'llm', config: {} },
  { id: 'cond_1', type: 'condition', config: {} },
  { id: 'http_1', type: 'http', config: {} },
  { id: 'kb_1', type: 'knowledge', config: {} },
  { id: 'llm_2', type: 'llm', config: {} },
  { id: 'end_1', type: 'end', config: {} },
  { id: 'end_2', type: 'end', config: {} },
  { id: 'end_merged', type: 'end', config: {} },
]

const edges: VariableGraphEdge[] = [
  { source: 'start_1', target: 'llm_1' },
  { source: 'llm_1', target: 'cond_1' },
  // true 分支：cond_1 → http_1 → end_1
  { source: 'cond_1', target: 'http_1' },
  { source: 'http_1', target: 'end_1' },
  // false 分支：cond_1 → kb_1 → llm_2 → end_2
  { source: 'cond_1', target: 'kb_1' },
  { source: 'kb_1', target: 'llm_2' },
  { source: 'llm_2', target: 'end_2' },
  // 两个分支汇入同一个 end_merged
  { source: 'http_1', target: 'end_merged' },
  { source: 'llm_2', target: 'end_merged' },
]

describe('computeAncestors', () => {
  it('按入边反向可达计算祖先，按距离由近到远', () => {
    expect(computeAncestors('cond_1', edges)).toEqual(['llm_1', 'start_1'])
    expect(computeAncestors('start_1', edges)).toEqual([])
    expect(computeAncestors('end_1', edges)).toEqual(['http_1', 'cond_1', 'llm_1', 'start_1'])
  })

  it('不包含自身，且在存在环时能终止', () => {
    const cycleEdges: VariableGraphEdge[] = [
      { source: 'a', target: 'b' },
      { source: 'b', target: 'a' },
    ]
    expect(computeAncestors('a', cycleEdges)).toEqual(['b'])
    expect(computeAncestors('b', cycleEdges)).toEqual(['a'])
  })
})

describe('getNodeOutputFields', () => {
  it('各节点类型输出字段符合 workflow-engine.md 7.3', () => {
    expect(getNodeOutputFields('start', { inputs: [{ name: 'question' }, { name: 'orderId' }] })).toEqual([
      'question',
      'orderId',
    ])
    expect(getNodeOutputFields('llm', {})).toEqual(['text'])
    expect(getNodeOutputFields('condition', {})).toEqual(['result'])
    expect(getNodeOutputFields('http', {})).toEqual(['statusCode', 'headers', 'body', 'truncated'])
    expect(getNodeOutputFields('knowledge', {})).toEqual(['chunks', 'context'])
    expect(getNodeOutputFields('end', {})).toEqual([])
    expect(getNodeOutputFields('agent', {})).toEqual(['text', 'iterations', 'toolCallCount'])
    expect(getNodeOutputFields('json_parse', {})).toEqual(['value'])
    expect(getNodeOutputFields('human_approval', {})).toEqual(['approved', 'comment'])
    expect(getNodeOutputFields('code', {})).toEqual(['value'])
  })
})

describe('getVariableGroups', () => {
  it('第一组为 run，其后为祖先节点及其输出字段（不包含非祖先节点）', () => {
    const groups = getVariableGroups('llm_1', nodes, edges)
    expect(groups.map((group) => group.key)).toEqual(['run', 'start_1'])

    expect(groups[0]?.type).toBe('run')
    expect(groups[0]?.options.map((option) => option.ref)).toEqual([
      'run.id',
      'run.mode',
      'run.triggerSource',
    ])

    expect(groups[1]?.type).toBe('start')
    expect(groups[1]?.options.map((option) => option.ref)).toEqual([
      'start_1.question',
      'start_1.orderId',
    ])
  })

  it('普通节点可引用全部祖先节点（含分支内节点）', () => {
    const kbGroups = getVariableGroups('kb_1', nodes, edges)
    expect(kbGroups.map((group) => group.key)).toEqual(['run', 'cond_1', 'llm_1', 'start_1'])
    expect(kbGroups.find((group) => group.key === 'cond_1')?.options.map((o) => o.ref)).toEqual([
      'cond_1.result',
    ])
    expect(kbGroups.find((group) => group.key === 'llm_1')?.options.map((o) => o.ref)).toEqual([
      'llm_1.text',
    ])
  })

  it('end 节点候选 = 支配该 end 的祖先节点（分支各自的 end 可引用本分支内节点）', () => {
    const end1Groups = getVariableGroups('end_1', nodes, edges)
    // end_1 仅由 true 分支到达：start_1 / llm_1 / cond_1 / http_1 都支配 end_1
    expect(end1Groups.map((group) => group.key)).toEqual(['run', 'http_1', 'cond_1', 'llm_1', 'start_1'])
    expect(end1Groups.find((group) => group.key === 'http_1')?.options.map((o) => o.ref)).toEqual([
      'http_1.statusCode',
      'http_1.headers',
      'http_1.body',
      'http_1.truncated',
    ])
    // 其他分支与分支后的无关节点不在候选内
    expect(end1Groups.some((group) => group.key === 'kb_1')).toBe(false)
    expect(end1Groups.some((group) => group.key === 'llm_2')).toBe(false)

    const end2Groups = getVariableGroups('end_2', nodes, edges)
    expect(end2Groups.map((group) => group.key)).toEqual(['run', 'llm_2', 'kb_1', 'cond_1', 'llm_1', 'start_1'])
  })

  it('两个分支汇入同一 end 时，只保留分支前（支配该 end）的节点', () => {
    const groups = getVariableGroups('end_merged', nodes, edges)
    expect(groups.map((group) => group.key)).toEqual(['run', 'cond_1', 'llm_1', 'start_1'])
    expect(groups.some((group) => group.key === 'http_1')).toBe(false)
    expect(groups.some((group) => group.key === 'llm_2')).toBe(false)
  })

  it('无输出字段的祖先（end）与未知类型节点不产生分组', () => {
    const customNodes: VariableGraphNode[] = [
      { id: 'start_1', type: 'start', config: { inputs: [{ name: 'q' }] } },
      { id: 'end_1', type: 'end', config: {} },
      { id: 'code_1', type: 'custom_node', config: {} },
      { id: 'llm_1', type: 'llm', config: {} },
    ]
    const customEdges: VariableGraphEdge[] = [
      { source: 'start_1', target: 'end_1' },
      { source: 'end_1', target: 'llm_1' },
      { source: 'code_1', target: 'llm_1' },
    ]
    const groups = getVariableGroups('llm_1', customNodes, customEdges)
    expect(groups.map((group) => group.key)).toEqual(['run', 'start_1'])
  })

  it('agent 节点输出字段可作为下游变量引用，agent 自身可引用祖先变量', () => {
    const agentNodes: VariableGraphNode[] = [
      { id: 'start_1', type: 'start', config: { inputs: [{ name: 'question' }] } },
      { id: 'agent_1', type: 'agent', config: {} },
      { id: 'llm_1', type: 'llm', config: {} },
    ]
    const agentEdges: VariableGraphEdge[] = [
      { source: 'start_1', target: 'agent_1' },
      { source: 'agent_1', target: 'llm_1' },
    ]
    const agentGroups = getVariableGroups('agent_1', agentNodes, agentEdges)
    expect(agentGroups.map((group) => group.key)).toEqual(['run', 'start_1'])
    const downstream = getVariableGroups('llm_1', agentNodes, agentEdges)
    expect(downstream.find((group) => group.key === 'agent_1')?.options.map((o) => o.ref)).toEqual([
      'agent_1.text',
      'agent_1.iterations',
      'agent_1.toolCallCount',
    ])
  })

  it('json_parse 节点输出 value 可作为下游变量引用', () => {
    const parseNodes: VariableGraphNode[] = [
      { id: 'start_1', type: 'start', config: { inputs: [{ name: 'query' }] } },
      { id: 'json_1', type: 'json_parse', config: {} },
      { id: 'llm_1', type: 'llm', config: {} },
    ]
    const parseEdges: VariableGraphEdge[] = [
      { source: 'start_1', target: 'json_1' },
      { source: 'json_1', target: 'llm_1' },
    ]
    const inputGroups = getVariableGroups('json_1', parseNodes, parseEdges)
    expect(inputGroups.map((group) => group.key)).toEqual(['run', 'start_1'])
    const downstream = getVariableGroups('llm_1', parseNodes, parseEdges)
    expect(downstream.find((group) => group.key === 'json_1')?.options.map((o) => o.ref)).toEqual([
      'json_1.value',
    ])
  })

  it('human_approval 节点输出 approved / comment 可作为下游变量引用', () => {
    const approvalNodes: VariableGraphNode[] = [
      { id: 'start_1', type: 'start', config: { inputs: [{ name: 'query' }] } },
      { id: 'approval_1', type: 'human_approval', config: {} },
      { id: 'end_1', type: 'end', config: {} },
    ]
    const approvalEdges: VariableGraphEdge[] = [
      { source: 'start_1', target: 'approval_1' },
      { source: 'approval_1', target: 'end_1' },
    ]
    const downs = getVariableGroups('end_1', approvalNodes, approvalEdges)
    expect(downs.find((group) => group.key === 'approval_1')?.options.map((o) => o.ref)).toEqual([
      'approval_1.approved',
      'approval_1.comment',
    ])
  })

  it('code 节点输出 value 可作为下游变量引用', () => {
    const codeNodes: VariableGraphNode[] = [
      { id: 'start_1', type: 'start', config: { inputs: [{ name: 'query' }] } },
      { id: 'code_1', type: 'code', config: {} },
      { id: 'end_1', type: 'end', config: {} },
    ]
    const codeEdges: VariableGraphEdge[] = [
      { source: 'start_1', target: 'code_1' },
      { source: 'code_1', target: 'end_1' },
    ]
    const inputGroups = getVariableGroups('code_1', codeNodes, codeEdges)
    expect(inputGroups.map((group) => group.key)).toEqual(['run', 'start_1'])
    const downstream = getVariableGroups('end_1', codeNodes, codeEdges)
    expect(downstream.find((group) => group.key === 'code_1')?.options.map((o) => o.ref)).toEqual([
      'code_1.value',
    ])
  })
})
