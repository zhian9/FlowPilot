/**
 * 工作流默认值：默认定义、新建节点的默认配置、节点/边 ID 生成。
 *
 * 默认定义与 docs/api/README.md 4.4 一致：
 *   start_1 → end_1，输入 query，输出 result = {{ start_1.query }}。
 */
import {
  DEFINITION_LIMITS,
  EDGE_ID_PATTERN,
  HANDLE,
  NODE_ID_PATTERN,
  NODE_TYPE_META,
} from './constants'
import {
  SCHEMA_VERSION,
  type AgentTool,
  type AgentToolType,
  type NodeType,
  type WorkflowDefinition,
} from './types'

const ID_SUFFIX_ALPHABET = 'abcdefghijklmnopqrstuvwxyz0123456789'

/** 节点 ID 最大长度（^[a-zA-Z][a-zA-Z0-9_]{0,31}$） */
const MAX_NODE_ID_LENGTH = 32

function randomSuffix(length: number): string {
  let suffix = ''
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    const bytes = new Uint8Array(length)
    crypto.getRandomValues(bytes)
    for (let i = 0; i < length; i += 1) {
      suffix += ID_SUFFIX_ALPHABET[(bytes[i] ?? 0) % ID_SUFFIX_ALPHABET.length]
    }
    return suffix
  }
  for (let i = 0; i < length; i += 1) {
    suffix += ID_SUFFIX_ALPHABET[Math.floor(Math.random() * ID_SUFFIX_ALPHABET.length)]
  }
  return suffix
}

/**
 * 为新建节点生成 ID：`${type}_${6 位短随机}`，满足 `^[a-zA-Z][a-zA-Z0-9_]{0,31}$`，
 * 且不与现有节点 ID 重复（也不会是保留字 run / sys）。
 */
export function createNodeId(type: NodeType, existingIds: Iterable<string> = []): string {
  const existing = existingIds instanceof Set ? existingIds : new Set(existingIds)
  for (let attempt = 0; attempt < 100; attempt += 1) {
    const id = `${type}_${randomSuffix(6)}`
    if (id.length <= MAX_NODE_ID_LENGTH && NODE_ID_PATTERN.test(id) && !existing.has(id)) {
      return id
    }
  }
  // 极端情况下的确定性兜底
  let counter = 1
  while (existing.has(`${type}_${counter}`)) {
    counter += 1
  }
  return `${type}_${counter}`
}

/** 为新建边生成 ID：`e_${8 位短随机}`，满足 `^[a-zA-Z0-9_-]{1,64}$` 且不重复。 */
export function createEdgeId(existingIds: Iterable<string> = []): string {
  const existing = existingIds instanceof Set ? existingIds : new Set(existingIds)
  for (let attempt = 0; attempt < 100; attempt += 1) {
    const id = `e_${randomSuffix(8)}`
    if (EDGE_ID_PATTERN.test(id) && !existing.has(id)) {
      return id
    }
  }
  let counter = 1
  while (existing.has(`e_${counter}`)) {
    counter += 1
  }
  return `e_${counter}`
}

function defaultStartConfig(): Record<string, unknown> {
  return {
    inputs: [{ name: 'query', type: 'string', required: true, description: '' }],
  }
}

function defaultEndConfig(): Record<string, unknown> {
  return {
    outputs: [{ name: 'result', value: '' }],
  }
}

function defaultLlmConfig(): Record<string, unknown> {
  return {
    systemPrompt: '',
    userPrompt: '',
    temperature: DEFINITION_LIMITS.DEFAULT_LLM_TEMPERATURE,
    maxTokens: DEFINITION_LIMITS.DEFAULT_LLM_MAX_TOKENS,
  }
}

function defaultConditionConfig(): Record<string, unknown> {
  return {
    expression: {
      type: 'group',
      logic: 'and',
      conditions: [{ type: 'condition', left: '', operator: 'is_empty' }],
    },
  }
}

function defaultHttpConfig(): Record<string, unknown> {
  return {
    method: 'GET',
    url: '',
    headers: [],
    query: [],
    bodyType: 'none',
    body: null,
    failOnHttpError: true,
  }
}

function defaultKnowledgeConfig(): Record<string, unknown> {
  return {
    knowledgeBaseId: 0,
    query: '',
    topK: DEFINITION_LIMITS.DEFAULT_KNOWLEDGE_TOPK,
    scoreThreshold: DEFINITION_LIMITS.DEFAULT_KNOWLEDGE_SCORE_THRESHOLD,
  }
}

function defaultJsonParseConfig(): Record<string, unknown> {
  return {
    input: '',
    path: '',
  }
}

function defaultCodeConfig(): Record<string, unknown> {
  return {
    input: '',
    code: '',
  }
}

function defaultHumanApprovalConfig(): Record<string, unknown> {
  return {
    title: '',
    description: '',
  }
}

function defaultAgentConfig(): Record<string, unknown> {
  return {
    modelConfigId: 0,
    systemPrompt: '',
    userPrompt: '',
    temperature: DEFINITION_LIMITS.DEFAULT_LLM_TEMPERATURE,
    maxTokens: DEFINITION_LIMITS.DEFAULT_LLM_MAX_TOKENS,
    maxIterations: DEFINITION_LIMITS.DEFAULT_AGENT_MAX_ITERATIONS,
    tools: [],
  }
}

const DEFAULT_CONFIG_FACTORIES: Record<NodeType, () => Record<string, unknown>> = {
  start: defaultStartConfig,
  end: defaultEndConfig,
  llm: defaultLlmConfig,
  condition: defaultConditionConfig,
  http: defaultHttpConfig,
  knowledge: defaultKnowledgeConfig,
  agent: defaultAgentConfig,
  json_parse: defaultJsonParseConfig,
  human_approval: defaultHumanApprovalConfig,
  code: defaultCodeConfig,
}

/** 新建节点时按类型生成一份默认 config（每次返回新对象，可安全修改）。 */
export function createDefaultNodeConfig(type: NodeType): Record<string, unknown> {
  return DEFAULT_CONFIG_FACTORIES[type]()
}

/** 新建工具时的默认配置（workflow-engine.md 4.7；name / description 由调用方填写）。 */
export function createDefaultAgentTool(type: AgentToolType, name = ''): AgentTool {
  if (type === 'knowledge') {
    return {
      type: 'knowledge',
      name,
      description: '',
      knowledgeBaseId: 0,
      topK: DEFINITION_LIMITS.DEFAULT_KNOWLEDGE_TOPK,
      scoreThreshold: DEFINITION_LIMITS.DEFAULT_KNOWLEDGE_SCORE_THRESHOLD,
    }
  }
  return {
    type: 'http',
    name,
    description: '',
    ...defaultHttpConfig(),
  } as AgentTool
}

/** 节点的默认显示名（workflow-engine.md 第 3 节：缺省时按类型给默认名）。 */
export function getDefaultNodeName(type: NodeType): string {
  return NODE_TYPE_META[type].defaultName
}

/** 后端在创建工作流未提供 definition 时生成的默认定义：start_1 → end_1。 */
export function createDefaultDefinition(): WorkflowDefinition {
  return {
    schemaVersion: SCHEMA_VERSION,
    nodes: [
      {
        id: 'start_1',
        type: 'start',
        name: getDefaultNodeName('start'),
        position: { x: 0, y: 80 },
        config: {
          inputs: [{ name: 'query', type: 'string', required: true, description: '' }],
        },
      },
      {
        id: 'end_1',
        type: 'end',
        name: getDefaultNodeName('end'),
        position: { x: 360, y: 80 },
        config: {
          outputs: [{ name: 'result', value: '{{ start_1.query }}' }],
        },
      },
    ],
    edges: [
      {
        id: 'e_start_1_end_1',
        source: 'start_1',
        sourceHandle: HANDLE.OUT,
        target: 'end_1',
        targetHandle: HANDLE.IN,
      },
    ],
  }
}
