/**
 * MSW Mock 专用的轻量工作流校验器。
 *
 * 目的：在后端校验器就绪前，让前端能以契约一致的 ValidationError 结构
 * （{ code, nodeId, edgeId, path, message }）演示校验、错误定位与 40002。
 * 它不是后端校验器的完整实现：仅覆盖常见规则（结构、节点/边基础规则、图连通性/环、
 * 模板引用祖先检查、模型配置引用），后端校验器是最终权威。
 */
import { START_INPUT_TYPES } from '@/api/types'
import type { ValidationError } from '@/api/types'
import {
  AGENT_TOOL_NAME_PATTERN,
  AGENT_TOOL_TYPES,
  CONDITION_OPERATORS,
  DEFINITION_LIMITS,
  computeDominators,
  strictlyDominates,
  EDGE_ID_PATTERN,
  HANDLE,
  HTTP_BODY_TYPES,
  HTTP_METHODS,
  JSON_PARSE_PATH_PATTERN,
  NODE_ID_PATTERN,
  NODE_TYPES,
  RESERVED_NODE_IDS,
  RESERVED_TEMPLATE_ROOTS,
  START_INPUT_NAME_PATTERN,
} from '@/features/workflow/definition'

export interface MockValidationContext {
  /** 当前用户拥有的 kind=chat 模型配置 ID */
  chatModelConfigIds: ReadonlySet<number>
  /** 当前用户拥有的知识库 ID（agent 的 knowledge 工具校验归属） */
  knowledgeBaseIds: ReadonlySet<number>
}

function makeError(
  code: string,
  message: string,
  target: { nodeId?: string | null; edgeId?: string | null; path?: string } = {},
): ValidationError {
  return {
    code,
    nodeId: target.nodeId ?? null,
    edgeId: target.edgeId ?? null,
    path: target.path ?? '',
    message,
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

const TOP_LEVEL_KEYS = new Set(['schemaVersion', 'nodes', 'edges'])
const KNOWN_TYPES = new Set<string>(NODE_TYPES)
const RETRYABLE_TYPES = new Set<string>(['llm', 'http', 'knowledge', 'agent'])

/** 结构校验（保存草稿 / 创建工作流时使用）：只检查 schema 与类型，不检查业务规则。 */
export function validateDefinitionStructure(definition: unknown): ValidationError[] {
  const errors: ValidationError[] = []

  if (!isRecord(definition)) {
    return [makeError('SCHEMA_INVALID', '工作流定义必须是 JSON 对象')]
  }
  if (definition.schemaVersion !== 1) {
    errors.push(
      makeError('SCHEMA_INVALID', 'schemaVersion 必须为 1', { path: 'schemaVersion' }),
    )
  }
  for (const key of Object.keys(definition)) {
    if (!TOP_LEVEL_KEYS.has(key)) {
      errors.push(makeError('SCHEMA_INVALID', `未知的顶层字段：${key}`, { path: key }))
    }
  }
  if (!Array.isArray(definition.nodes)) {
    errors.push(makeError('SCHEMA_INVALID', 'nodes 必须为数组', { path: 'nodes' }))
  }
  if (!Array.isArray(definition.edges)) {
    errors.push(makeError('SCHEMA_INVALID', 'edges 必须为数组', { path: 'edges' }))
  }
  if (errors.length > 0) return errors

  const nodes = definition.nodes as unknown[]
  const edges = definition.edges as unknown[]

  nodes.forEach((node, index) => {
    const path = `nodes[${index}]`
    if (!isRecord(node)) {
      errors.push(makeError('SCHEMA_INVALID', '节点必须为对象', { path }))
      return
    }
    if (typeof node.id !== 'string' || typeof node.type !== 'string') {
      errors.push(makeError('SCHEMA_INVALID', '节点缺少 id 或 type', { path }))
    }
    if (!isRecord(node.config)) {
      errors.push(makeError('SCHEMA_INVALID', '节点缺少 config 对象', { path: `${path}.config` }))
    }
  })

  edges.forEach((edge, index) => {
    const path = `edges[${index}]`
    if (!isRecord(edge)) {
      errors.push(makeError('SCHEMA_INVALID', '边必须为对象', { path }))
      return
    }
    for (const field of ['id', 'source', 'sourceHandle', 'target', 'targetHandle']) {
      if (typeof edge[field] !== 'string') {
        errors.push(makeError('SCHEMA_INVALID', `边缺少字符串字段 ${field}`, { path: `${path}.${field}` }))
      }
    }
  })

  return errors
}

interface TemplateRef {
  path: string
  value: string
}

/** 收集一个节点配置中的所有模板字符串（仅 workflow-engine.md 6.1 列出的模板字段）。 */
function collectTemplateStrings(node: Record<string, unknown>): TemplateRef[] {
  const config = isRecord(node.config) ? node.config : {}
  const refs: TemplateRef[] = []
  const push = (path: string, value: unknown) => {
    if (typeof value === 'string') refs.push({ path, value })
  }
  const collectJsonStrings = (value: unknown, basePath: string) => {
    if (typeof value === 'string') {
      refs.push({ path: basePath, value })
    } else if (Array.isArray(value)) {
      value.forEach((item, index) => collectJsonStrings(item, `${basePath}[${index}]`))
    } else if (isRecord(value)) {
      for (const [key, item] of Object.entries(value)) {
        collectJsonStrings(item, `${basePath}.${key}`)
      }
    }
  }
  const collectKeyValues = (value: unknown, basePath: string) => {
    if (!Array.isArray(value)) return
    value.forEach((item, index) => {
      if (isRecord(item)) push(`${basePath}[${index}].value`, item.value)
    })
  }

  switch (node.type) {
    case 'end': {
      const outputs = config.outputs
      if (Array.isArray(outputs)) {
        outputs.forEach((output, index) => {
          if (isRecord(output)) push(`.config.outputs[${index}].value`, output.value)
        })
      }
      break
    }
    case 'llm': {
      push('.config.systemPrompt', config.systemPrompt)
      push('.config.userPrompt', config.userPrompt)
      break
    }
    case 'condition': {
      const walk = (expression: unknown, path: string) => {
        if (!isRecord(expression)) return
        if (expression.type === 'group' && Array.isArray(expression.conditions)) {
          expression.conditions.forEach((child, index) =>
            walk(child, `${path}.conditions[${index}]`),
          )
        } else if (expression.type === 'condition') {
          push(`${path}.left`, expression.left)
          push(`${path}.right`, expression.right)
        }
      }
      walk(config.expression, '.config.expression')
      break
    }
    case 'http': {
      push('.config.url', config.url)
      collectKeyValues(config.headers, '.config.headers')
      collectKeyValues(config.query, '.config.query')
      if (config.bodyType === 'text') {
        push('.config.body', config.body)
      } else if (config.bodyType === 'json') {
        collectJsonStrings(config.body, '.config.body')
      } else if (config.bodyType === 'form') {
        collectKeyValues(config.body, '.config.body')
      }
      break
    }
    case 'knowledge': {
      push('.config.query', config.query)
      break
    }
    case 'json_parse': {
      push('.config.input', config.input)
      break
    }
    case 'human_approval': {
      push('.config.title', config.title)
      push('.config.description', config.description)
      break
    }
    case 'code': {
      push('.config.input', config.input)
      break
    }
    case 'agent': {
      push('.config.systemPrompt', config.systemPrompt)
      push('.config.userPrompt', config.userPrompt)
      if (Array.isArray(config.tools)) {
        config.tools.forEach((tool, index) => {
          if (!isRecord(tool) || tool.type !== 'http') return
          const base = `.config.tools[${index}]`
          push(`${base}.url`, tool.url)
          collectKeyValues(tool.headers, `${base}.headers`)
          collectKeyValues(tool.query, `${base}.query`)
          if (tool.bodyType === 'text') {
            push(`${base}.body`, tool.body)
          } else if (tool.bodyType === 'json') {
            collectJsonStrings(tool.body, `${base}.body`)
          } else if (tool.bodyType === 'form') {
            collectKeyValues(tool.body, `${base}.body`)
          }
        })
      }
      break
    }
    default:
      break
  }
  return refs
}

const TEMPLATE_REF_PATTERN = /\{\{\s*([^{}]*?)\s*\}\}/g
const VARIABLE_PATH_PATTERN =
  /^[A-Za-z_][A-Za-z0-9_]*((\.[A-Za-z_][A-Za-z0-9_]*)|(\[\d+\]))*$/
const RUN_FIELDS = new Set(['id', 'mode', 'triggerSource'])

interface ParsedNode {
  id: string
  type: string
  index: number
  config: Record<string, unknown>
}

interface ParsedEdge {
  id: string
  source: string
  sourceHandle: string
  target: string
  targetHandle: string
  index: number
}

function validateConditionExpression(
  expression: unknown,
  node: ParsedNode,
  path: string,
  errors: ValidationError[],
): void {
  let leafCount = 0
  let invalid = false
  const fail = (message: string) => {
    if (!invalid) {
      invalid = true
      errors.push(
        makeError('INVALID_CONDITION', message, {
          nodeId: node.id,
          path: `nodes[${node.index}].config.expression`,
        }),
      )
    }
  }

  const walk = (value: unknown, depth: number): void => {
    if (invalid) return
    if (!isRecord(value)) {
      fail('条件表达式节点必须为对象')
      return
    }
    if (value.type === 'group') {
      if (depth > DEFINITION_LIMITS.MAX_CONDITION_DEPTH) {
        fail(`条件表达式嵌套深度不能超过 ${DEFINITION_LIMITS.MAX_CONDITION_DEPTH}`)
        return
      }
      if (value.logic !== 'and' && value.logic !== 'or') {
        fail('条件组合的 logic 只能为 and 或 or')
        return
      }
      if (
        !Array.isArray(value.conditions) ||
        value.conditions.length < DEFINITION_LIMITS.MIN_CONDITION_CHILDREN ||
        value.conditions.length > DEFINITION_LIMITS.MAX_CONDITION_CHILDREN
      ) {
        fail('条件组合的 conditions 数量需为 1～20')
        return
      }
      for (const child of value.conditions) {
        walk(child, depth + 1)
        if (invalid) return
      }
      return
    }
    if (value.type === 'condition') {
      leafCount += 1
      if (leafCount > DEFINITION_LIMITS.MAX_CONDITION_LEAVES) {
        fail(`条件叶子数量不能超过 ${DEFINITION_LIMITS.MAX_CONDITION_LEAVES}`)
        return
      }
      if (typeof value.operator !== 'string' || !CONDITION_OPERATORS.includes(value.operator as never)) {
        fail('条件运算符不受支持')
        return
      }
      if (typeof value.left !== 'string' || value.left.length === 0) {
        fail('条件缺少 left 模板')
        return
      }
      const requiresRight = value.operator !== 'is_empty' && value.operator !== 'is_not_empty'
      if (requiresRight && typeof value.right !== 'string') {
        fail('该运算符需要 right')
      }
      return
    }
    fail('条件表达式节点类型必须为 group 或 condition')
  }

  if (!isRecord(expression) || expression.type !== 'group') {
    errors.push(
      makeError('INVALID_CONDITION', '条件表达式根节点必须为 group', {
        nodeId: node.id,
        path: `nodes[${node.index}].config.expression`,
      }),
    )
    return
  }
  walk(expression, 1)
  void path
}

/** 按 workflow-engine.md 第 8 节的主要规则执行 Mock 校验，返回错误列表（最多 100 条）。 */
export function validateWorkflowDefinition(
  definition: unknown,
  ctx: MockValidationContext,
): ValidationError[] {
  const errors: ValidationError[] = []
  const limit = () => errors.length >= 100

  const push = (error: ValidationError) => {
    if (!limit()) errors.push(error)
  }

  // 1. 结构
  const structureErrors = validateDefinitionStructure(definition)
  if (structureErrors.length > 0) {
    return structureErrors.slice(0, 100)
  }
  const def = definition as Record<string, unknown>
  const rawNodes = def.nodes as Record<string, unknown>[]
  const rawEdges = def.edges as Record<string, unknown>[]

  // 2. 大小
  const bytes = new TextEncoder().encode(JSON.stringify(definition)).length
  if (bytes > DEFINITION_LIMITS.MAX_DEFINITION_BYTES) {
    push(makeError('SIZE_EXCEEDED', `定义大小超过 ${DEFINITION_LIMITS.MAX_DEFINITION_BYTES} 字节`))
  }
  if (rawNodes.length > DEFINITION_LIMITS.MAX_NODES) {
    push(makeError('SIZE_EXCEEDED', `节点数量不能超过 ${DEFINITION_LIMITS.MAX_NODES}`))
  }
  if (rawEdges.length > DEFINITION_LIMITS.MAX_EDGES) {
    push(makeError('SIZE_EXCEEDED', `边数量不能超过 ${DEFINITION_LIMITS.MAX_EDGES}`))
  }

  // 3. 节点
  const nodeIds = new Set<string>()
  const nodes: ParsedNode[] = []
  rawNodes.forEach((raw, index) => {
    const path = `nodes[${index}]`
    const id = typeof raw.id === 'string' ? raw.id : ''
    const type = typeof raw.type === 'string' ? raw.type : ''
    const nodeIdForError = id || null

    if (!id || !NODE_ID_PATTERN.test(id) || (RESERVED_NODE_IDS as readonly string[]).includes(id)) {
      push(makeError('INVALID_NODE_ID', `节点 ID 不合法：${id || '(空)'}`, { nodeId: nodeIdForError, path: `${path}.id` }))
    } else if (nodeIds.has(id)) {
      push(makeError('DUPLICATE_NODE_ID', `节点 ID 重复：${id}`, { nodeId: id, path: `${path}.id` }))
    } else {
      nodeIds.add(id)
    }

    if (!KNOWN_TYPES.has(type)) {
      push(makeError('UNKNOWN_NODE_TYPE', `不支持的节点类型：${type || '(空)'}`, { nodeId: nodeIdForError, path: `${path}.type` }))
    }

    if (raw.retry !== undefined && !RETRYABLE_TYPES.has(type)) {
      push(makeError('INVALID_CONFIG', `节点类型 ${type} 不支持 retry 配置`, { nodeId: nodeIdForError, path: `${path}.retry` }))
    }

    const config = isRecord(raw.config) ? raw.config : {}

    switch (type) {
      case 'start': {
        const inputs = config.inputs
        if (
          !Array.isArray(inputs) ||
          inputs.length < DEFINITION_LIMITS.MIN_START_INPUTS ||
          inputs.length > DEFINITION_LIMITS.MAX_START_INPUTS
        ) {
          push(makeError('INVALID_CONFIG', 'start.inputs 需为 1～20 项', { nodeId: nodeIdForError, path: `${path}.config.inputs` }))
        } else {
          const names = new Set<string>()
          inputs.forEach((input, inputIndex) => {
            if (!isRecord(input)) {
              push(makeError('INVALID_CONFIG', 'start.inputs 项必须为对象', { nodeId: nodeIdForError, path: `${path}.config.inputs[${inputIndex}]` }))
              return
            }
            const name = typeof input.name === 'string' ? input.name : ''
            if (!START_INPUT_NAME_PATTERN.test(name) || name === 'run') {
              push(makeError('INVALID_CONFIG', `输入参数名不合法：${name || '(空)'}`, { nodeId: nodeIdForError, path: `${path}.config.inputs[${inputIndex}].name` }))
            } else if (names.has(name)) {
              push(makeError('INVALID_CONFIG', `输入参数名重复：${name}`, { nodeId: nodeIdForError, path: `${path}.config.inputs[${inputIndex}].name` }))
            } else {
              names.add(name)
            }
            if (typeof input.type !== 'string' || !(START_INPUT_TYPES as readonly string[]).includes(input.type)) {
              push(makeError('INVALID_CONFIG', '输入参数 type 不合法', { nodeId: nodeIdForError, path: `${path}.config.inputs[${inputIndex}].type` }))
            }
            if (input.required === true && input.default !== undefined && input.default !== null) {
              push(makeError('INVALID_CONFIG', `必填参数 ${name || '(空)'} 不能设置默认值`, { nodeId: nodeIdForError, path: `${path}.config.inputs[${inputIndex}].default` }))
            }
          })
        }
        break
      }
      case 'end': {
        const outputs = config.outputs
        if (
          !Array.isArray(outputs) ||
          outputs.length < DEFINITION_LIMITS.MIN_END_OUTPUTS ||
          outputs.length > DEFINITION_LIMITS.MAX_END_OUTPUTS
        ) {
          push(makeError('INVALID_CONFIG', 'end.outputs 需为 1～20 项', { nodeId: nodeIdForError, path: `${path}.config.outputs` }))
        } else {
          const names = new Set<string>()
          outputs.forEach((output, outputIndex) => {
            if (!isRecord(output)) {
              push(makeError('INVALID_CONFIG', 'end.outputs 项必须为对象', { nodeId: nodeIdForError, path: `${path}.config.outputs[${outputIndex}]` }))
              return
            }
            const name = typeof output.name === 'string' ? output.name : ''
            if (!START_INPUT_NAME_PATTERN.test(name)) {
              push(makeError('INVALID_CONFIG', `输出参数名不合法：${name || '(空)'}`, { nodeId: nodeIdForError, path: `${path}.config.outputs[${outputIndex}].name` }))
            } else if (names.has(name)) {
              push(makeError('INVALID_CONFIG', `输出参数名重复：${name}`, { nodeId: nodeIdForError, path: `${path}.config.outputs[${outputIndex}].name` }))
            } else {
              names.add(name)
            }
            if (typeof output.value !== 'string') {
              push(makeError('INVALID_CONFIG', '输出 value 必须为模板字符串', { nodeId: nodeIdForError, path: `${path}.config.outputs[${outputIndex}].value` }))
            }
          })
        }
        break
      }
      case 'llm': {
        const modelConfigId = config.modelConfigId
        if (typeof modelConfigId !== 'number' || !Number.isInteger(modelConfigId) || modelConfigId <= 0) {
          push(makeError('INVALID_CONFIG', 'llm 节点缺少 modelConfigId', { nodeId: nodeIdForError, path: `${path}.config.modelConfigId` }))
        } else if (!ctx.chatModelConfigIds.has(modelConfigId)) {
          push(makeError('MODEL_CONFIG_NOT_FOUND', `模型配置不存在或不可用：${modelConfigId}`, { nodeId: nodeIdForError, path: `${path}.config.modelConfigId` }))
        }
        if (typeof config.userPrompt !== 'string') {
          push(makeError('INVALID_CONFIG', 'llm 节点缺少 userPrompt', { nodeId: nodeIdForError, path: `${path}.config.userPrompt` }))
        }
        break
      }
      case 'condition': {
        validateConditionExpression(config.expression, { id, type, index, config }, `${path}.config.expression`, errors)
        break
      }
      case 'http': {
        if (typeof config.method !== 'string' || !(HTTP_METHODS as readonly string[]).includes(config.method)) {
          push(makeError('INVALID_CONFIG', 'http.method 不合法', { nodeId: nodeIdForError, path: `${path}.config.method` }))
        }
        if (
          typeof config.url !== 'string' ||
          config.url.length === 0 ||
          !/^https?:\/\//.test(config.url)
        ) {
          push(makeError('INVALID_CONFIG', 'http.url 必须以 http:// 或 https:// 开头', { nodeId: nodeIdForError, path: `${path}.config.url` }))
        }
        if (config.bodyType !== undefined && (typeof config.bodyType !== 'string' || !(HTTP_BODY_TYPES as readonly string[]).includes(config.bodyType))) {
          push(makeError('INVALID_CONFIG', 'http.bodyType 不合法', { nodeId: nodeIdForError, path: `${path}.config.bodyType` }))
        }
        for (const field of ['headers', 'query'] as const) {
          const list = config[field]
          if (list !== undefined && !Array.isArray(list)) {
            push(makeError('INVALID_CONFIG', `http.${field} 必须为数组`, { nodeId: nodeIdForError, path: `${path}.config.${field}` }))
          } else if (Array.isArray(list) && list.length > DEFINITION_LIMITS.MAX_HTTP_HEADERS) {
            push(makeError('INVALID_CONFIG', `http.${field} 最多 20 项`, { nodeId: nodeIdForError, path: `${path}.config.${field}` }))
          }
        }
        break
      }
      case 'knowledge': {
        const kbId = config.knowledgeBaseId
        if (typeof kbId !== 'number' || !Number.isInteger(kbId) || kbId <= 0) {
          push(makeError('INVALID_CONFIG', 'knowledge 节点缺少 knowledgeBaseId', { nodeId: nodeIdForError, path: `${path}.config.knowledgeBaseId` }))
        }
        if (typeof config.query !== 'string') {
          push(makeError('INVALID_CONFIG', 'knowledge 节点缺少 query', { nodeId: nodeIdForError, path: `${path}.config.query` }))
        }
        if (typeof config.topK === 'number' && (config.topK < 1 || config.topK > 10)) {
          push(makeError('INVALID_CONFIG', 'knowledge.topK 需为 1～10', { nodeId: nodeIdForError, path: `${path}.config.topK` }))
        }
        break
      }
      case 'agent': {
        const modelConfigId = config.modelConfigId
        if (typeof modelConfigId !== 'number' || !Number.isInteger(modelConfigId) || modelConfigId <= 0) {
          push(makeError('INVALID_CONFIG', 'agent 节点缺少 modelConfigId', { nodeId: nodeIdForError, path: `${path}.config.modelConfigId` }))
        } else if (!ctx.chatModelConfigIds.has(modelConfigId)) {
          push(makeError('MODEL_CONFIG_NOT_FOUND', `模型配置不存在或不可用：${modelConfigId}`, { nodeId: nodeIdForError, path: `${path}.config.modelConfigId` }))
        }
        if (config.systemPrompt !== undefined && config.systemPrompt !== null) {
          if (typeof config.systemPrompt !== 'string') {
            push(makeError('INVALID_CONFIG', 'agent.systemPrompt 必须是字符串', { nodeId: nodeIdForError, path: `${path}.config.systemPrompt` }))
          } else if (config.systemPrompt.length > DEFINITION_LIMITS.MAX_PROMPT_LENGTH) {
            push(makeError('INVALID_CONFIG', `agent.systemPrompt 长度不能超过 ${DEFINITION_LIMITS.MAX_PROMPT_LENGTH} 个字符`, { nodeId: nodeIdForError, path: `${path}.config.systemPrompt` }))
          }
        }
        if (typeof config.userPrompt !== 'string') {
          push(makeError('INVALID_CONFIG', 'agent 节点缺少 userPrompt', { nodeId: nodeIdForError, path: `${path}.config.userPrompt` }))
        } else if (config.userPrompt.length > DEFINITION_LIMITS.MAX_PROMPT_LENGTH) {
          push(makeError('INVALID_CONFIG', `agent.userPrompt 长度不能超过 ${DEFINITION_LIMITS.MAX_PROMPT_LENGTH} 个字符`, { nodeId: nodeIdForError, path: `${path}.config.userPrompt` }))
        }
        if (config.temperature !== undefined && config.temperature !== null) {
          if (
            typeof config.temperature !== 'number' ||
            !Number.isFinite(config.temperature) ||
            config.temperature < DEFINITION_LIMITS.MIN_LLM_TEMPERATURE ||
            config.temperature > DEFINITION_LIMITS.MAX_LLM_TEMPERATURE
          ) {
            push(makeError('INVALID_CONFIG', 'agent.temperature 取值范围为 0～2', { nodeId: nodeIdForError, path: `${path}.config.temperature` }))
          }
        }
        if (config.maxTokens !== undefined && config.maxTokens !== null) {
          if (
            typeof config.maxTokens !== 'number' ||
            !Number.isInteger(config.maxTokens) ||
            config.maxTokens < DEFINITION_LIMITS.MIN_LLM_MAX_TOKENS ||
            config.maxTokens > DEFINITION_LIMITS.MAX_LLM_MAX_TOKENS
          ) {
            push(makeError('INVALID_CONFIG', 'agent.maxTokens 取值范围为 1～8192', { nodeId: nodeIdForError, path: `${path}.config.maxTokens` }))
          }
        }
        if (config.maxIterations !== undefined && config.maxIterations !== null) {
          if (
            typeof config.maxIterations !== 'number' ||
            !Number.isInteger(config.maxIterations) ||
            config.maxIterations < DEFINITION_LIMITS.MIN_AGENT_MAX_ITERATIONS ||
            config.maxIterations > DEFINITION_LIMITS.MAX_AGENT_MAX_ITERATIONS
          ) {
            push(makeError('INVALID_CONFIG', 'agent.maxIterations 取值范围为 1～10', { nodeId: nodeIdForError, path: `${path}.config.maxIterations` }))
          }
        }
        if (config.tools !== undefined && config.tools !== null) {
          if (!Array.isArray(config.tools)) {
            push(makeError('INVALID_CONFIG', 'agent.tools 必须为数组', { nodeId: nodeIdForError, path: `${path}.config.tools` }))
          } else {
            if (config.tools.length > DEFINITION_LIMITS.MAX_AGENT_TOOLS) {
              push(makeError('INVALID_CONFIG', `agent.tools 最多 ${DEFINITION_LIMITS.MAX_AGENT_TOOLS} 项`, { nodeId: nodeIdForError, path: `${path}.config.tools` }))
            }
            const toolNames = new Set<string>()
            config.tools.forEach((tool, toolIndex) => {
              const toolPath = `${path}.config.tools[${toolIndex}]`
              if (!isRecord(tool)) {
                push(makeError('INVALID_CONFIG', 'agent.tools 项必须为对象', { nodeId: nodeIdForError, path: toolPath }))
                return
              }
              const toolType = typeof tool.type === 'string' ? tool.type : ''
              if (!(AGENT_TOOL_TYPES as readonly string[]).includes(toolType)) {
                push(makeError('INVALID_CONFIG', 'agent 工具 type 必须为 knowledge 或 http', { nodeId: nodeIdForError, path: `${toolPath}.type` }))
              }
              const toolName = typeof tool.name === 'string' ? tool.name : ''
              if (!AGENT_TOOL_NAME_PATTERN.test(toolName)) {
                push(makeError('INVALID_CONFIG', `agent 工具名称不合法：${toolName || '(空)'}`, { nodeId: nodeIdForError, path: `${toolPath}.name` }))
              } else if (toolNames.has(toolName)) {
                push(makeError('INVALID_CONFIG', `agent 工具名称重复：${toolName}`, { nodeId: nodeIdForError, path: `${toolPath}.name` }))
              } else {
                toolNames.add(toolName)
              }
              const description = typeof tool.description === 'string' ? tool.description : ''
              if (
                typeof tool.description !== 'string' ||
                description.length < 1 ||
                description.length > DEFINITION_LIMITS.MAX_AGENT_TOOL_DESCRIPTION_LENGTH
              ) {
                push(makeError('INVALID_CONFIG', `agent 工具 description 需为 1～${DEFINITION_LIMITS.MAX_AGENT_TOOL_DESCRIPTION_LENGTH} 个字符`, { nodeId: nodeIdForError, path: `${toolPath}.description` }))
              }
              if (toolType === 'knowledge') {
                const kbId = tool.knowledgeBaseId
                if (typeof kbId !== 'number' || !Number.isInteger(kbId) || kbId <= 0) {
                  push(makeError('INVALID_CONFIG', '知识库工具缺少 knowledgeBaseId', { nodeId: nodeIdForError, path: `${toolPath}.knowledgeBaseId` }))
                } else if (!ctx.knowledgeBaseIds.has(kbId)) {
                  push(makeError('KNOWLEDGE_BASE_NOT_FOUND', `知识库不存在或不可用：${kbId}`, { nodeId: nodeIdForError, path: `${toolPath}.knowledgeBaseId` }))
                }
                if (
                  tool.topK !== undefined &&
                  tool.topK !== null &&
                  (typeof tool.topK !== 'number' ||
                    !Number.isInteger(tool.topK) ||
                    tool.topK < DEFINITION_LIMITS.MIN_KNOWLEDGE_TOPK ||
                    tool.topK > DEFINITION_LIMITS.MAX_KNOWLEDGE_TOPK)
                ) {
                  push(makeError('INVALID_CONFIG', '知识库工具 topK 需为 1～10', { nodeId: nodeIdForError, path: `${toolPath}.topK` }))
                }
                if (
                  tool.scoreThreshold !== undefined &&
                  tool.scoreThreshold !== null &&
                  (typeof tool.scoreThreshold !== 'number' ||
                    !Number.isFinite(tool.scoreThreshold) ||
                    tool.scoreThreshold < DEFINITION_LIMITS.MIN_KNOWLEDGE_SCORE_THRESHOLD ||
                    tool.scoreThreshold > DEFINITION_LIMITS.MAX_KNOWLEDGE_SCORE_THRESHOLD)
                ) {
                  push(makeError('INVALID_CONFIG', '知识库工具 scoreThreshold 需为 0～1', { nodeId: nodeIdForError, path: `${toolPath}.scoreThreshold` }))
                }
              } else if (toolType === 'http') {
                if (typeof tool.method !== 'string' || !(HTTP_METHODS as readonly string[]).includes(tool.method)) {
                  push(makeError('INVALID_CONFIG', 'HTTP 工具 method 不合法', { nodeId: nodeIdForError, path: `${toolPath}.method` }))
                }
                if (typeof tool.url !== 'string' || tool.url.length === 0 || !/^https?:\/\//.test(tool.url)) {
                  push(makeError('INVALID_CONFIG', 'HTTP 工具 url 必须以 http:// 或 https:// 开头', { nodeId: nodeIdForError, path: `${toolPath}.url` }))
                }
                if (
                  tool.bodyType !== undefined &&
                  (typeof tool.bodyType !== 'string' || !(HTTP_BODY_TYPES as readonly string[]).includes(tool.bodyType))
                ) {
                  push(makeError('INVALID_CONFIG', 'HTTP 工具 bodyType 不合法', { nodeId: nodeIdForError, path: `${toolPath}.bodyType` }))
                }
                for (const field of ['headers', 'query'] as const) {
                  const list = tool[field]
                  if (list !== undefined && !Array.isArray(list)) {
                    push(makeError('INVALID_CONFIG', `HTTP 工具 ${field} 必须为数组`, { nodeId: nodeIdForError, path: `${toolPath}.${field}` }))
                  } else if (Array.isArray(list) && list.length > DEFINITION_LIMITS.MAX_HTTP_HEADERS) {
                    push(makeError('INVALID_CONFIG', `HTTP 工具 ${field} 最多 20 项`, { nodeId: nodeIdForError, path: `${toolPath}.${field}` }))
                  }
                }
              }
            })
          }
        }
        break
      }
      case 'json_parse': {
        if (typeof config.input !== 'string') {
          push(makeError('INVALID_CONFIG', 'json_parse 节点缺少 input', { nodeId: nodeIdForError, path: `${path}.config.input` }))
        } else if (config.input.length > DEFINITION_LIMITS.MAX_TEMPLATE_LENGTH) {
          push(makeError('INVALID_CONFIG', `json_parse.input 长度不能超过 ${DEFINITION_LIMITS.MAX_TEMPLATE_LENGTH} 个字符`, { nodeId: nodeIdForError, path: `${path}.config.input` }))
        }
        if (config.path !== undefined && config.path !== null) {
          if (typeof config.path !== 'string') {
            push(makeError('INVALID_CONFIG', 'json_parse.path 必须是字符串', { nodeId: nodeIdForError, path: `${path}.config.path` }))
          } else if (config.path.length > DEFINITION_LIMITS.MAX_JSON_PARSE_PATH_LENGTH) {
            push(makeError('INVALID_CONFIG', `json_parse.path 长度不能超过 ${DEFINITION_LIMITS.MAX_JSON_PARSE_PATH_LENGTH} 个字符`, { nodeId: nodeIdForError, path: `${path}.config.path` }))
          } else if (config.path !== '' && !JSON_PARSE_PATH_PATTERN.test(config.path)) {
            push(makeError('INVALID_CONFIG', `json_parse.path 格式不合法：${config.path}`, { nodeId: nodeIdForError, path: `${path}.config.path` }))
          }
        }
        break
      }
      case 'human_approval': {
        if (typeof config.title !== 'string') {
          push(makeError('INVALID_CONFIG', 'human_approval 节点缺少 title', { nodeId: nodeIdForError, path: `${path}.config.title` }))
        } else if (config.title.length > DEFINITION_LIMITS.MAX_APPROVAL_TITLE_LENGTH) {
          push(makeError('INVALID_CONFIG', `human_approval.title 长度不能超过 ${DEFINITION_LIMITS.MAX_APPROVAL_TITLE_LENGTH} 个字符`, { nodeId: nodeIdForError, path: `${path}.config.title` }))
        }
        if (config.description !== undefined && config.description !== null) {
          if (typeof config.description !== 'string') {
            push(makeError('INVALID_CONFIG', 'human_approval.description 必须是字符串', { nodeId: nodeIdForError, path: `${path}.config.description` }))
          } else if (config.description.length > DEFINITION_LIMITS.MAX_APPROVAL_DESCRIPTION_LENGTH) {
            push(makeError('INVALID_CONFIG', `human_approval.description 长度不能超过 ${DEFINITION_LIMITS.MAX_APPROVAL_DESCRIPTION_LENGTH} 个字符`, { nodeId: nodeIdForError, path: `${path}.config.description` }))
          }
        }
        break
      }
      case 'code': {
        if (typeof config.input !== 'string') {
          push(makeError('INVALID_CONFIG', 'code 节点缺少 input', { nodeId: nodeIdForError, path: `${path}.config.input` }))
        } else if (config.input.length > DEFINITION_LIMITS.MAX_TEMPLATE_LENGTH) {
          push(makeError('INVALID_CONFIG', `code.input 长度不能超过 ${DEFINITION_LIMITS.MAX_TEMPLATE_LENGTH} 个字符`, { nodeId: nodeIdForError, path: `${path}.config.input` }))
        }
        if (typeof config.code !== 'string') {
          push(makeError('INVALID_CONFIG', 'code 节点缺少 code', { nodeId: nodeIdForError, path: `${path}.config.code` }))
        } else if (config.code.trim() === '') {
          push(makeError('INVALID_CONFIG', 'code 节点 code 不能为空', { nodeId: nodeIdForError, path: `${path}.config.code` }))
        } else if (config.code.length > DEFINITION_LIMITS.MAX_CODE_SOURCE_LENGTH) {
          push(makeError('INVALID_CONFIG', `code.code 长度不能超过 ${DEFINITION_LIMITS.MAX_CODE_SOURCE_LENGTH} 个字符`, { nodeId: nodeIdForError, path: `${path}.config.code` }))
        }
        break
      }
      default:
        break
    }

    nodes.push({ id, type, index, config })
  })

  // 4. 边
  const edges: ParsedEdge[] = []
  const edgeIds = new Set<string>()
  const edgeKeys = new Set<string>()
  const nodeById = new Map(nodes.filter((node) => node.id).map((node) => [node.id, node]))

  rawEdges.forEach((raw, index) => {
    const path = `edges[${index}]`
    const id = typeof raw.id === 'string' ? raw.id : ''
    const source = typeof raw.source === 'string' ? raw.source : ''
    const sourceHandle = typeof raw.sourceHandle === 'string' ? raw.sourceHandle : ''
    const target = typeof raw.target === 'string' ? raw.target : ''
    const targetHandle = typeof raw.targetHandle === 'string' ? raw.targetHandle : ''

    if (!EDGE_ID_PATTERN.test(id)) {
      push(makeError('INVALID_EDGE_ID', `边 ID 不合法：${id || '(空)'}`, { edgeId: id || null, path: `${path}.id` }))
    } else if (edgeIds.has(id)) {
      push(makeError('DUPLICATE_EDGE_ID', `边 ID 重复：${id}`, { edgeId: id, path: `${path}.id` }))
    } else {
      edgeIds.add(id)
    }

    const sourceNode = nodeById.get(source)
    const targetNode = nodeById.get(target)
    if (!sourceNode || !targetNode) {
      push(makeError('EDGE_ENDPOINT_NOT_FOUND', `边引用了不存在的节点：${source || '(空)'} → ${target || '(空)'}`, { edgeId: id || null, path }))
      return
    }

    if (source === target) {
      push(makeError('SELF_LOOP', '不允许自环边', { nodeId: source, edgeId: id || null, path }))
    }
    if (sourceNode.type === 'end') {
      push(makeError('INVALID_END_EDGE', 'end 节点不能有出边', { nodeId: source, edgeId: id || null, path }))
    }
    if (targetNode.type === 'start') {
      push(makeError('INVALID_START_EDGE', 'start 节点不能有入边', { nodeId: target, edgeId: id || null, path }))
    }

    if (sourceNode.type === 'condition') {
      if (sourceHandle !== HANDLE.CONDITION_TRUE && sourceHandle !== HANDLE.CONDITION_FALSE) {
        push(makeError('INVALID_HANDLE', 'condition 节点的出边 handle 必须为 true 或 false', { nodeId: source, edgeId: id || null, path: `${path}.sourceHandle` }))
      }
    } else if (sourceHandle !== HANDLE.OUT) {
      push(makeError('INVALID_HANDLE', '非条件节点的出边 handle 必须为 out', { nodeId: source, edgeId: id || null, path: `${path}.sourceHandle` }))
    }
    if (targetHandle !== HANDLE.IN) {
      push(makeError('INVALID_HANDLE', '入边 handle 必须为 in', { nodeId: target, edgeId: id || null, path: `${path}.targetHandle` }))
    }

    const key = `${source}\u0000${sourceHandle}\u0000${target}`
    if (edgeKeys.has(key)) {
      push(makeError('DUPLICATE_EDGE', `重复的边：${source} → ${target}`, { edgeId: id || null, path }))
    } else {
      edgeKeys.add(key)
    }

    edges.push({ id, source, sourceHandle, target, targetHandle, index })
  })

  // 5. 图规则
  const starts = nodes.filter((node) => node.type === 'start')
  const ends = nodes.filter((node) => node.type === 'end')

  if (starts.length === 0) {
    push(makeError('MISSING_START', '工作流必须包含一个 start 节点'))
  } else if (starts.length > 1) {
    push(
      makeError('MULTIPLE_START', '工作流只能包含一个 start 节点', {
        nodeId: starts[1]?.id ?? null,
      }),
    )
  }
  if (ends.length === 0) {
    push(makeError('MISSING_END', '工作流至少需要一个 end 节点'))
  } else if (ends.length > DEFINITION_LIMITS.MAX_END_NODES) {
    push(makeError('TOO_MANY_END', `end 节点不能超过 ${DEFINITION_LIMITS.MAX_END_NODES} 个`))
  }

  const validEdges = edges.filter(
    (edge) => nodeById.has(edge.source) && nodeById.has(edge.target),
  )

  for (const node of nodes) {
    if (!node.id || !KNOWN_TYPES.has(node.type)) continue
    const incoming = validEdges.filter((edge) => edge.target === node.id)
    const outgoing = validEdges.filter((edge) => edge.source === node.id)
    if (node.type !== 'start' && incoming.length === 0) {
      push(makeError('MISSING_INCOMING', `节点 ${node.id} 缺少入边`, { nodeId: node.id }))
    }
    if (node.type !== 'end' && outgoing.length === 0) {
      push(makeError('MISSING_OUTGOING', `节点 ${node.id} 缺少出边`, { nodeId: node.id }))
    }
    if (node.type === 'condition') {
      const trueEdges = outgoing.filter((edge) => edge.sourceHandle === HANDLE.CONDITION_TRUE)
      const falseEdges = outgoing.filter((edge) => edge.sourceHandle === HANDLE.CONDITION_FALSE)
      if (trueEdges.length !== 1 || falseEdges.length !== 1) {
        push(
          makeError('INVALID_HANDLE', '条件节点的 true、false 句柄必须各恰有一条出边', {
            nodeId: node.id,
          }),
        )
      }
    }
  }

  // 环检测（DFS 三色）
  const adjacency = new Map<string, string[]>()
  for (const edge of validEdges) {
    const list = adjacency.get(edge.source) ?? []
    list.push(edge.target)
    adjacency.set(edge.source, list)
  }
  const color = new Map<string, 0 | 1 | 2>()
  const stack: string[] = []
  let cycleReported = false
  const dfs = (nodeId: string): void => {
    if (cycleReported) return
    color.set(nodeId, 1)
    stack.push(nodeId)
    for (const next of adjacency.get(nodeId) ?? []) {
      const state = color.get(next) ?? 0
      if (state === 0) {
        dfs(next)
      } else if (state === 1) {
        const startIndex = stack.indexOf(next)
        const cycle = [...stack.slice(startIndex), next]
        push(
          makeError('GRAPH_CYCLE', `工作流中存在环：${cycle.join(' → ')}`, {
            nodeId: next,
          }),
        )
        cycleReported = true
        return
      }
    }
    stack.pop()
    color.set(nodeId, 2)
  }
  for (const node of nodes) {
    if (node.id && (color.get(node.id) ?? 0) === 0) {
      dfs(node.id)
      if (cycleReported) break
    }
  }

  // 可达性：从 start 出发
  if (starts.length >= 1 && starts[0]?.id) {
    const startId = starts[0].id
    const reachable = new Set<string>([startId])
    const queue = [startId]
    while (queue.length > 0) {
      const current = queue.shift() as string
      for (const next of adjacency.get(current) ?? []) {
        if (!reachable.has(next)) {
          reachable.add(next)
          queue.push(next)
        }
      }
    }
    for (const node of nodes) {
      if (node.id && !reachable.has(node.id)) {
        push(makeError('UNREACHABLE_NODE', `节点 ${node.id} 从 start 节点不可达`, { nodeId: node.id }))
      }
    }
  }

  // 反向可达：能到达某个 end
  if (ends.length >= 1) {
    const reverse = new Map<string, string[]>()
    for (const edge of validEdges) {
      const list = reverse.get(edge.target) ?? []
      list.push(edge.source)
      reverse.set(edge.target, list)
    }
    const canReachEnd = new Set<string>(ends.map((node) => node.id).filter(Boolean))
    const queue = [...canReachEnd]
    while (queue.length > 0) {
      const current = queue.shift() as string
      for (const prev of reverse.get(current) ?? []) {
        if (!canReachEnd.has(prev)) {
          canReachEnd.add(prev)
          queue.push(prev)
        }
      }
    }
    for (const node of nodes) {
      if (node.id && !canReachEnd.has(node.id)) {
        push(makeError('CANNOT_REACH_END', `节点 ${node.id} 无法到达任何 end 节点`, { nodeId: node.id }))
      }
    }
  }

  // 6. 模板与引用：只允许引用祖先节点或 run；end 只能引用支配它的祖先节点
  // 支配关系（end.outputs 引用要求）：dom(start)={start}；dom(n)={n} ∪ ⋂ dom(p)
  const dominators = computeDominators(
    nodes.filter((node) => node.id).map((node) => ({ id: node.id, type: node.type })),
    validEdges.map((edge) => ({ source: edge.source, target: edge.target })),
  )

  const ancestorCache = new Map<string, Set<string>>()
  const reverseAdj = new Map<string, string[]>()
  for (const edge of validEdges) {
    const list = reverseAdj.get(edge.target) ?? []
    list.push(edge.source)
    reverseAdj.set(edge.target, list)
  }
  const getAncestors = (nodeId: string): Set<string> => {
    const cached = ancestorCache.get(nodeId)
    if (cached) return cached
    const ancestors = new Set<string>()
    const stack2 = [...(reverseAdj.get(nodeId) ?? [])]
    while (stack2.length > 0) {
      const current = stack2.pop() as string
      if (ancestors.has(current)) continue
      ancestors.add(current)
      for (const prev of reverseAdj.get(current) ?? []) {
        if (!ancestors.has(prev)) stack2.push(prev)
      }
    }
    ancestorCache.set(nodeId, ancestors)
    return ancestors
  }

  for (const raw of rawNodes) {
    const type = typeof raw.type === 'string' ? raw.type : ''
    const id = typeof raw.id === 'string' ? raw.id : ''
    if (!id || !KNOWN_TYPES.has(type)) continue
    const nodeIndex = nodes.find((node) => node.id === id)?.index ?? 0

    for (const template of collectTemplateStrings(raw)) {
      const fullPath = `nodes[${nodeIndex}]${template.path}`
      TEMPLATE_REF_PATTERN.lastIndex = 0
      let match: RegExpExecArray | null
      let foundAny = false
      while ((match = TEMPLATE_REF_PATTERN.exec(template.value)) !== null) {
        foundAny = true
        const rawPath = (match[1] ?? '').trim()
        if (!VARIABLE_PATH_PATTERN.test(rawPath)) {
          push(
            makeError('TEMPLATE_SYNTAX', `模板语法错误：{{ ${rawPath} }}`, {
              nodeId: id,
              path: fullPath,
            }),
          )
          continue
        }
        const root = rawPath.split(/[.[]/, 1)[0] ?? ''
        const rest = rawPath.slice(root.length)
        if ((RESERVED_TEMPLATE_ROOTS as readonly string[]).includes(root)) {
          if (root === 'run') {
            const field = rest.startsWith('.') ? rest.slice(1) : ''
            if (!RUN_FIELDS.has(field)) {
              push(
                makeError('INVALID_VARIABLE_REF', `run 不存在字段：${rawPath}`, {
                  nodeId: id,
                  path: fullPath,
                }),
              )
            }
          } else {
            push(
              makeError('INVALID_VARIABLE_REF', `无效的变量引用：${rawPath}`, {
                nodeId: id,
                path: fullPath,
              }),
            )
          }
          continue
        }
        const refNode = nodeById.get(root)
        if (!refNode) {
          push(
            makeError('INVALID_VARIABLE_REF', `引用了不存在的节点：${root}`, {
              nodeId: id,
              path: fullPath,
            }),
          )
          continue
        }
        const ancestors = getAncestors(id)
        if (!ancestors.has(root)) {
          push(
            makeError('NON_ANCESTOR_REF', `只能引用祖先节点的输出：${root} 不是 ${id} 的祖先`, {
              nodeId: id,
              path: fullPath,
            }),
          )
          continue
        }
        if (type === 'end' && !strictlyDominates(dominators, root, id)) {
          push(
            makeError('NON_ANCESTOR_REF', `结束节点只能引用支配它的祖先节点：${root} 不支配 ${id}`, {
              nodeId: id,
              path: fullPath,
            }),
          )
        }
      }
      // 未被合法语法匹配的 "{{" 视为语法错误
      if (!foundAny && template.value.includes('{{')) {
        push(
          makeError('TEMPLATE_SYNTAX', '模板语法错误：存在未闭合或不完整的 {{ }}', {
            nodeId: id,
            path: fullPath,
          }),
        )
      } else if (foundAny) {
        const leftover = template.value.replace(TEMPLATE_REF_PATTERN, '')
        if (leftover.includes('{{')) {
          push(
            makeError('TEMPLATE_SYNTAX', '模板语法错误：存在未闭合或不完整的 {{ }}', {
              nodeId: id,
              path: fullPath,
            }),
          )
        }
      }
    }
  }

  return errors.slice(0, 100)
}
