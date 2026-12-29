/**
 * MSW Mock 运行模拟器：
 * 在真实执行引擎就绪前，根据工作流定义生成一个确定性的"执行计划"（步骤 + 时间偏移），
 * 每次读取运行状态时按经过时间推进计划（advanceRun），产出节点状态、输入输出、日志与 SSE 事件。
 *
 * 说明：
 * - 仅覆盖常见节点的简化语义（顺序执行就绪节点、条件分支跳过、失败快速终止、多 end 取字典序最小者）；
 * - 模板求值与条件求值是精简实现，仅用于 Mock 演示；
 * - 真实执行语义以后端 engine 为准。
 */
import type {
  NodeRun,
  NodeRunStatus,
  RunDetail,
  RunFinishedEvent,
  RunLog,
  RunSummary,
  SseEventName,
  WorkflowDefinitionJson,
} from '@/api/types'

import type {
  MockApprovalRecord,
  MockDb,
  MockExecutionState,
  MockNodeRunRecord,
  MockRunLogRecord,
  MockRunRecord,
  MockRunStep,
  MockRunStepLog,
} from './db'
import type { MockRunEvent } from './runEvents'
import { publishRunEvents } from './runEvents'

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function cloneJson<T>(value: T): T {
  return structuredClone(value)
}

export function isTerminalRunStatus(status: string): boolean {
  return status === 'succeeded' || status === 'failed' || status === 'canceled' || status === 'timed_out'
}

// ---------------------------------------------------------------------------
// 模板 / 条件求值（精简版）
// ---------------------------------------------------------------------------

function stringifyValue(value: unknown): string {
  if (value === null || value === undefined) return ''
  if (typeof value === 'string') return value
  if (typeof value === 'number' || typeof value === 'boolean') return String(value)
  try {
    return JSON.stringify(value) ?? ''
  } catch {
    return String(value)
  }
}

function resolvePath(scope: Record<string, unknown>, rawPath: string): unknown {
  const tokens = rawPath.match(/[A-Za-z_][A-Za-z0-9_]*|\[\d+\]/g)
  if (!tokens || tokens.length === 0) return undefined
  let current: unknown = scope
  for (const token of tokens) {
    if (token.startsWith('[')) {
      if (!Array.isArray(current)) return undefined
      current = current[Number(token.slice(1, -1))]
    } else {
      if (!isRecord(current)) return undefined
      current = current[token]
    }
    if (current === undefined) return undefined
  }
  return current
}

const FULL_REF_PATTERN = /^\s*\{\{\s*([^{}]+?)\s*\}\}\s*$/
const EMBEDDED_REF_PATTERN = /\{\{\s*([^{}]+?)\s*\}\}/g

export function evalTemplate(value: unknown, scope: Record<string, unknown>): unknown {
  if (typeof value !== 'string') return value
  const full = FULL_REF_PATTERN.exec(value)
  if (full) return resolvePath(scope, (full[1] ?? '').trim())
  return value.replace(EMBEDDED_REF_PATTERN, (_match, rawPath: string) =>
    stringifyValue(resolvePath(scope, rawPath.trim())),
  )
}

function toNumber(value: unknown): number | null {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    if (Number.isFinite(parsed)) return parsed
  }
  return null
}

function looseEqual(left: unknown, right: unknown): boolean {
  if (typeof left === 'number' && typeof right === 'number') return left === right
  if (typeof left === 'boolean' && typeof right === 'boolean') return left === right
  if (typeof left === 'string' && typeof right === 'string') return left === right
  if (typeof left === 'number' && typeof right === 'string') return toNumber(right) === left
  if (typeof left === 'string' && typeof right === 'number') return toNumber(left) === right
  if (typeof left === 'object' && left !== null && typeof right === 'object' && right !== null) {
    try {
      return JSON.stringify(left) === JSON.stringify(right)
    } catch {
      return false
    }
  }
  return false
}

function isEmptyValue(value: unknown): boolean {
  if (value === null || value === undefined || value === '') return true
  if (Array.isArray(value)) return value.length === 0
  if (isRecord(value)) return Object.keys(value).length === 0
  return false
}

function evalCondition(expression: unknown, scope: Record<string, unknown>): boolean {
  if (!isRecord(expression)) return false
  if (expression.type === 'group') {
    const children = Array.isArray(expression.conditions) ? expression.conditions : []
    if (children.length === 0) return false
    const results = children.map((child) => evalCondition(child, scope))
    return expression.logic === 'or' ? results.some(Boolean) : results.every(Boolean)
  }
  if (expression.type !== 'condition') return false

  const left = evalTemplate(typeof expression.left === 'string' ? expression.left : '', scope)
  const operator = typeof expression.operator === 'string' ? expression.operator : ''
  const right = typeof expression.right === 'string' ? evalTemplate(expression.right, scope) : undefined

  switch (operator) {
    case 'eq':
      return looseEqual(left, right)
    case 'neq':
      return !looseEqual(left, right)
    case 'gt': {
      const a = toNumber(left)
      const b = toNumber(right)
      return a !== null && b !== null && a > b
    }
    case 'gte': {
      const a = toNumber(left)
      const b = toNumber(right)
      return a !== null && b !== null && a >= b
    }
    case 'lt': {
      const a = toNumber(left)
      const b = toNumber(right)
      return a !== null && b !== null && a < b
    }
    case 'lte': {
      const a = toNumber(left)
      const b = toNumber(right)
      return a !== null && b !== null && a <= b
    }
    case 'contains':
      if (typeof left === 'string') return left.includes(stringifyValue(right))
      if (Array.isArray(left)) return left.some((item) => looseEqual(item, right))
      return false
    case 'not_contains':
      if (typeof left === 'string') return !left.includes(stringifyValue(right))
      if (Array.isArray(left)) return !left.some((item) => looseEqual(item, right))
      return true
    case 'starts_with':
      return typeof left === 'string' && typeof right === 'string' && left.startsWith(right)
    case 'ends_with':
      return typeof left === 'string' && typeof right === 'string' && left.endsWith(right)
    case 'in':
      return Array.isArray(right) && right.some((item) => looseEqual(left, item))
    case 'not_in':
      return !(Array.isArray(right) && right.some((item) => looseEqual(left, item)))
    case 'is_empty':
      return isEmptyValue(left)
    case 'is_not_empty':
      return !isEmptyValue(left)
    default:
      return false
  }
}

// ---------------------------------------------------------------------------
// 节点模拟执行
// ---------------------------------------------------------------------------

interface SimNode {
  id: string
  type: string
  name: string
  config: Record<string, unknown>
  timeoutMs?: number
}

interface SimEdge {
  source: string
  sourceHandle: string
  target: string
}

interface NodeOutcome {
  ok: boolean
  input: unknown
  output: unknown
  errorCode?: string
  errorMessage?: string
  logs?: MockRunStepLog[]
}

function evalKeyValues(raw: unknown, scope: Record<string, unknown>): { key: string; value: string | null }[] {
  if (!Array.isArray(raw)) return []
  const result: { key: string; value: string | null }[] = []
  for (const item of raw) {
    if (!isRecord(item) || typeof item.key !== 'string') continue
    const evaluated = evalTemplate(typeof item.value === 'string' ? item.value : '', scope)
    result.push({ key: item.key, value: evaluated === null || evaluated === undefined ? null : stringifyValue(evaluated) })
  }
  return result
}

function evalJsonTemplates(value: unknown, scope: Record<string, unknown>): unknown {
  if (typeof value === 'string') return evalTemplate(value, scope)
  if (Array.isArray(value)) return value.map((item) => evalJsonTemplates(item, scope))
  if (isRecord(value)) {
    const out: Record<string, unknown> = {}
    for (const [key, item] of Object.entries(value)) {
      out[key] = evalJsonTemplates(item, scope)
    }
    return out
  }
  return value
}

function evaluateAgentTool(
  tool: Record<string, unknown>,
  scope: Record<string, unknown>,
): Record<string, unknown> {
  const type = tool.type === 'http' ? 'http' : 'knowledge'
  const name = typeof tool.name === 'string' ? tool.name : ''
  const description = typeof tool.description === 'string' ? tool.description : ''
  if (type === 'knowledge') {
    return {
      type,
      name,
      description,
      knowledgeBaseId: typeof tool.knowledgeBaseId === 'number' ? tool.knowledgeBaseId : 0,
      topK: typeof tool.topK === 'number' ? tool.topK : 4,
      scoreThreshold: typeof tool.scoreThreshold === 'number' ? tool.scoreThreshold : 0,
    }
  }
  const bodyType = typeof tool.bodyType === 'string' ? tool.bodyType : 'none'
  let body: unknown = null
  if (bodyType === 'json') {
    body = evalJsonTemplates(tool.body ?? null, scope)
  } else if (bodyType === 'form') {
    body = evalKeyValues(tool.body, scope).map((item) => ({ key: item.key, value: item.value ?? '' }))
  } else if (bodyType === 'text') {
    body = stringifyValue(evalTemplate(tool.body ?? '', scope))
  }
  return {
    type,
    name,
    description,
    method: typeof tool.method === 'string' ? tool.method : 'GET',
    url: stringifyValue(evalTemplate(typeof tool.url === 'string' ? tool.url : '', scope)),
    headers: evalKeyValues(tool.headers, scope).map((item) => ({
      key: item.key,
      value: item.value ?? '',
    })),
    query: evalKeyValues(tool.query, scope).filter((item) => item.value !== null),
    bodyType,
    body,
    failOnHttpError: tool.failOnHttpError !== false,
  }
}

function executeAgentTool(tool: Record<string, unknown>): {
  ok: boolean
  result: string
  errorCode?: string
} {
  if (tool.type === 'http') {
    const url = typeof tool.url === 'string' ? tool.url : ''
    if (url.toLowerCase().includes('mock-fail')) {
      return {
        ok: false,
        errorCode: 'HTTP_REQUEST_FAILED',
        result: JSON.stringify({
          error: { code: 'HTTP_REQUEST_FAILED', message: 'Mock HTTP 请求失败（URL 包含 mock-fail）' },
        }),
      }
    }
    return {
      ok: true,
      result: JSON.stringify({
        statusCode: 200,
        headers: { 'content-type': 'application/json' },
        body: { ok: true, message: 'Mock HTTP 响应', url },
        truncated: false,
      }),
    }
  }
  return {
    ok: true,
    result: JSON.stringify({ chunks: [], context: '' }),
  }
}

function previewText(text: string, max = 120): string {
  return text.length > max ? `${text.slice(0, max)}…` : text
}

type JsonPathToken = { kind: 'key'; key: string } | { kind: 'index'; index: number }

function parseJsonPath(path: string): JsonPathToken[] | null {
  const keyPattern = /^[A-Za-z_][A-Za-z0-9_]*/
  const indexPattern = /^\[(\d+)\]/
  const tokens: JsonPathToken[] = []
  let cursor = 0
  let first = true
  while (cursor < path.length) {
    if (first) {
      const match = keyPattern.exec(path.slice(cursor))
      if (!match) return null
      tokens.push({ kind: 'key', key: match[0] })
      cursor += match[0].length
      first = false
      continue
    }
    const char = path[cursor]
    if (char === '.') {
      cursor += 1
      const match = keyPattern.exec(path.slice(cursor))
      if (!match) return null
      tokens.push({ kind: 'key', key: match[0] })
      cursor += match[0].length
    } else if (char === '[') {
      const match = indexPattern.exec(path.slice(cursor))
      if (!match) return null
      tokens.push({ kind: 'index', index: Number(match[1]) })
      cursor += match[0].length
    } else {
      return null
    }
  }
  return tokens
}

const FORBIDDEN_CODE_IDENTIFIER =
  /\b(eval|Function|fetch|XMLHttpRequest|WebSocket|importScripts|require|process|setTimeout|setInterval|setImmediate|clearTimeout|clearInterval|globalThis|window|self|document|global|module|exports|constructor|__proto__|Reflect|Proxy|Worker|SharedWorker|import|navigator|location|localStorage|sessionStorage|indexedDB|console|postMessage|Atomics|SharedArrayBuffer)\b/

function describeSimError(error: unknown): string {
  if (error instanceof Error) return error.message || error.name
  return String(error)
}

function cloneJsonValue(value: unknown): unknown {
  if (value === undefined) return null
  try {
    const serialized = JSON.stringify(value)
    return serialized === undefined ? null : JSON.parse(serialized)
  } catch {
    return stringifyValue(value)
  }
}

function executeCodeSandbox(
  evaluatedInput: unknown,
  code: string,
): { ok: true; input: unknown; output: { value: unknown } } | { ok: false; input: unknown; errorCode: string; errorMessage: string } {
  const inputValue = cloneJsonValue(evaluatedInput)
  const input = { input: inputValue, code }
  const forbidden = FORBIDDEN_CODE_IDENTIFIER.exec(code)
  if (forbidden) {
    return {
      ok: false,
      input,
      errorCode: 'CODE_EXECUTION_FAILED',
      errorMessage: `脚本包含受限标识符：${forbidden[1] ?? ''}`,
    }
  }
  let fn: (...args: unknown[]) => unknown
  try {
    fn = new Function('input', `"use strict";\n${code}`) as (...args: unknown[]) => unknown
  } catch (error) {
    return {
      ok: false,
      input,
      errorCode: 'CODE_EXECUTION_FAILED',
      errorMessage: `脚本语法错误：${describeSimError(error)}`,
    }
  }
  const scriptInput = cloneJsonValue(inputValue)
  let raw: unknown
  try {
    raw = fn.call(undefined, scriptInput)
  } catch (error) {
    return {
      ok: false,
      input,
      errorCode: 'CODE_EXECUTION_FAILED',
      errorMessage: `脚本执行失败：${describeSimError(error)}`,
    }
  }
  if (raw === undefined) {
    return { ok: true, input, output: { value: null } }
  }
  try {
    const serialized = JSON.stringify(raw)
    if (serialized === undefined) {
      return {
        ok: false,
        input,
        errorCode: 'CODE_EXECUTION_FAILED',
        errorMessage: '返回值不可 JSON 序列化',
      }
    }
    return { ok: true, input, output: { value: JSON.parse(serialized) } }
  } catch (error) {
    return {
      ok: false,
      input,
      errorCode: 'CODE_EXECUTION_FAILED',
      errorMessage: `返回值不可 JSON 序列化：${describeSimError(error)}`,
    }
  }
}

function executeSimNode(
  node: SimNode,
  context: {
    scope: Record<string, unknown>
    startValidatedInput: Record<string, unknown>
    chatModelIds: ReadonlySet<number>
  },
): NodeOutcome {
  const { config, scope } = { config: node.config, scope: context.scope }

  switch (node.type) {
    case 'start': {
      const output = cloneJson(context.startValidatedInput)
      return { ok: true, input: output, output }
    }
    case 'end': {
      const outputs: Record<string, unknown> = {}
      if (Array.isArray(config.outputs)) {
        for (const item of config.outputs) {
          if (!isRecord(item) || typeof item.name !== 'string') continue
          outputs[item.name] = typeof item.value === 'string' ? evalTemplate(item.value, scope) : undefined
        }
      }
      return { ok: true, input: outputs, output: outputs }
    }
    case 'llm': {
      const modelConfigId = typeof config.modelConfigId === 'number' ? config.modelConfigId : 0
      const systemPrompt = stringifyValue(evalTemplate(config.systemPrompt ?? '', scope))
      const userPrompt = stringifyValue(evalTemplate(config.userPrompt ?? '', scope))
      const input = {
        modelConfigId,
        systemPrompt,
        userPrompt,
        temperature: typeof config.temperature === 'number' ? config.temperature : 0.7,
        maxTokens: typeof config.maxTokens === 'number' ? config.maxTokens : 1024,
      }
      if (!context.chatModelIds.has(modelConfigId)) {
        return {
          ok: false,
          input,
          output: null,
          errorCode: 'MODEL_CONFIG_NOT_FOUND',
          errorMessage: `模型配置不存在或不可用：${modelConfigId}`,
        }
      }
      const preview = userPrompt.length > 120 ? `${userPrompt.slice(0, 120)}…` : userPrompt
      return { ok: true, input, output: { text: `[Mock LLM 输出] ${preview}` } }
    }
    case 'condition': {
      const result = evalCondition(config.expression, scope)
      return { ok: true, input: { expression: cloneJson(config.expression ?? null) }, output: { result } }
    }
    case 'http': {
      const method = typeof config.method === 'string' ? config.method : 'GET'
      const url = stringifyValue(evalTemplate(typeof config.url === 'string' ? config.url : '', scope))
      const input = {
        method,
        url,
        headers: evalKeyValues(config.headers, scope),
        query: evalKeyValues(config.query, scope).filter((item) => item.value !== null),
        body: config.bodyType === 'json' ? cloneJson(config.body ?? null) : config.body ?? null,
      }
      if (url.toLowerCase().includes('mock-fail')) {
        return {
          ok: false,
          input,
          output: null,
          errorCode: 'HTTP_REQUEST_FAILED',
          errorMessage: 'Mock HTTP 请求失败（URL 包含 mock-fail）',
        }
      }
      return {
        ok: true,
        input,
        output: {
          statusCode: 200,
          headers: { 'content-type': 'application/json' },
          body: { ok: true, message: 'Mock HTTP 响应', url },
          truncated: false,
        },
      }
    }
    case 'knowledge': {
      const query = stringifyValue(evalTemplate(typeof config.query === 'string' ? config.query : '', scope))
      const input = {
        knowledgeBaseId: typeof config.knowledgeBaseId === 'number' ? config.knowledgeBaseId : 0,
        query,
        topK: typeof config.topK === 'number' ? config.topK : 4,
        scoreThreshold: typeof config.scoreThreshold === 'number' ? config.scoreThreshold : 0,
      }
      return { ok: true, input, output: { chunks: [], context: '' } }
    }
    case 'agent': {
      const modelConfigId = typeof config.modelConfigId === 'number' ? config.modelConfigId : 0
      const systemPrompt = stringifyValue(evalTemplate(config.systemPrompt ?? '', scope))
      const userPrompt = stringifyValue(evalTemplate(config.userPrompt ?? '', scope))
      const rawMaxIterations =
        typeof config.maxIterations === 'number' && Number.isFinite(config.maxIterations)
          ? Math.trunc(config.maxIterations)
          : 5
      const maxIterations = Math.max(1, rawMaxIterations)
      const rawTools = Array.isArray(config.tools)
        ? config.tools.filter((item): item is Record<string, unknown> => isRecord(item))
        : []
      const tools = rawTools.map((tool) => evaluateAgentTool(tool, scope))
      const input = {
        modelConfigId,
        systemPrompt,
        userPrompt,
        temperature: typeof config.temperature === 'number' ? config.temperature : 0.7,
        maxTokens: typeof config.maxTokens === 'number' ? config.maxTokens : 1024,
        maxIterations,
        tools,
      }
      if (!context.chatModelIds.has(modelConfigId)) {
        return {
          ok: false,
          input,
          output: null,
          errorCode: 'MODEL_CONFIG_NOT_FOUND',
          errorMessage: `模型配置不存在或不可用：${modelConfigId}`,
        }
      }
      const preview = previewText(userPrompt)
      const promptTokens = Math.max(1, Math.ceil((systemPrompt.length + userPrompt.length) / 4))
      const roundLog = (iteration: number, toolCallCount: number): MockRunStepLog => ({
        level: 'info',
        message: `Agent 第 ${iteration} 轮模型调用完成`,
        fields: { iteration, promptTokens, completionTokens: 32, toolCallCount },
      })
      if (tools.length === 0) {
        return {
          ok: true,
          input,
          output: { text: `[Mock Agent 输出] ${preview}`, iterations: 1, toolCallCount: 0 },
          logs: [roundLog(1, 0)],
        }
      }
      if (maxIterations <= 1) {
        return {
          ok: false,
          input,
          output: null,
          errorCode: 'AGENT_MAX_ITERATIONS',
          errorMessage: `已达到最大迭代轮数 ${maxIterations}，模型仍请求调用工具`,
          logs: [roundLog(1, tools.length)],
        }
      }
      const logs: MockRunStepLog[] = [roundLog(1, tools.length)]
      let toolCallCount = 0
      tools.forEach((tool, index) => {
        toolCallCount += 1
        const outcome = executeAgentTool(tool)
        const toolName = typeof tool.name === 'string' ? tool.name : ''
        const toolType = typeof tool.type === 'string' ? tool.type : 'knowledge'
        const durationMs = 40 + (index % 5) * 15
        if (outcome.ok) {
          logs.push({
            level: 'info',
            message: 'Agent 工具调用完成',
            fields: { iteration: 1, tool: toolName, toolType, durationMs },
          })
        } else {
          logs.push({
            level: 'warn',
            message: 'Agent 工具调用失败',
            fields: {
              iteration: 1,
              tool: toolName,
              toolType,
              durationMs,
              errorCode: outcome.errorCode ?? 'TOOL_EXECUTION_FAILED',
            },
          })
        }
      })
      logs.push(roundLog(2, 0))
      return {
        ok: true,
        input,
        output: {
          text: `[Mock Agent 输出] ${preview}`,
          iterations: 2,
          toolCallCount,
        },
        logs,
      }
    }
    case 'json_parse': {
      const evaluated = evalTemplate(typeof config.input === 'string' ? config.input : '', scope)
      const path = typeof config.path === 'string' ? config.path : ''
      const input = { input: evaluated, path }
      if (typeof evaluated !== 'string') {
        return {
          ok: false,
          input,
          output: null,
          errorCode: 'JSON_PARSE_FAILED',
          errorMessage: 'input 求值结果必须为字符串',
        }
      }
      let parsed: unknown
      try {
        parsed = JSON.parse(evaluated)
      } catch {
        return {
          ok: false,
          input,
          output: null,
          errorCode: 'JSON_PARSE_FAILED',
          errorMessage: 'input 不是合法的 JSON 字符串',
        }
      }
      if (path === '') {
        return { ok: true, input, output: { value: parsed } }
      }
      const tokens = parseJsonPath(path)
      if (!tokens) {
        return {
          ok: false,
          input,
          output: null,
          errorCode: 'JSON_PATH_NOT_FOUND',
          errorMessage: `路径不存在或格式不合法：${path}`,
        }
      }
      let current: unknown = parsed
      for (const token of tokens) {
        if (token.kind === 'index') {
          if (!Array.isArray(current) || token.index < 0 || token.index >= current.length) {
            return {
              ok: false,
              input,
              output: null,
              errorCode: 'JSON_PATH_NOT_FOUND',
              errorMessage: `路径不存在：${path}`,
            }
          }
          current = current[token.index]
        } else {
          if (!isRecord(current) || !Object.prototype.hasOwnProperty.call(current, token.key)) {
            return {
              ok: false,
              input,
              output: null,
              errorCode: 'JSON_PATH_NOT_FOUND',
              errorMessage: `路径不存在：${path}`,
            }
          }
          current = current[token.key]
        }
      }
      return { ok: true, input, output: { value: current } }
    }
    case 'code': {
      const evaluated = evalTemplate(typeof config.input === 'string' ? config.input : '', scope)
      const code = typeof config.code === 'string' ? config.code : ''
      const outcome = executeCodeSandbox(evaluated, code)
      if (!outcome.ok) {
        return {
          ok: false,
          input: outcome.input,
          output: null,
          errorCode: outcome.errorCode,
          errorMessage: outcome.errorMessage,
        }
      }
      return { ok: true, input: outcome.input, output: outcome.output }
    }
    default:
      return { ok: true, input: null, output: {} }
  }
}

// ---------------------------------------------------------------------------
// 计划生成
// ---------------------------------------------------------------------------

interface SimEvent {
  kind: 'exec' | 'skipped' | 'approval_wait'
  nodeId: string
  ok?: boolean
  input?: unknown
  output?: unknown
  errorCode?: string | null
  errorMessage?: string | null
  logs?: MockRunStepLog[]
  /** 审批恢复后节点完成：不再重复发送 node.started */
  skipStarted?: boolean
  /** approval_wait 步骤的节点超时（毫秒） */
  timeoutMs?: number
}

export interface BuildRunPlanArgs {
  definition: WorkflowDefinitionJson
  runId: number
  runMode: 'debug' | 'published'
  triggerSource: 'web_debug' | 'web_published' | 'miniprogram'
  rawInput: Record<string, unknown>
  validatedInput: Record<string, unknown>
  chatModelIds: ReadonlySet<number>
  allocateNodeRunId: () => number
}

export interface BuildRunPlanResult {
  nodeRuns: MockNodeRunRecord[]
  plan: MockRunStep[]
  finalStatus: 'succeeded' | 'failed' | 'waiting_approval'
  finalOutput: Record<string, unknown> | null
  finalErrorCode: string | null
  finalErrorMessage: string | null
  executionState: MockExecutionState
}

interface SimGraph {
  nodes: SimNode[]
  edges: SimEdge[]
  nodeById: Map<string, SimNode>
}

function parseSimGraph(definition: WorkflowDefinitionJson): SimGraph {
  const rawNodes = Array.isArray(definition.nodes) ? definition.nodes : []
  const rawEdges = Array.isArray(definition.edges) ? definition.edges : []

  const nodes: SimNode[] = []
  for (const item of rawNodes) {
    if (!isRecord(item) || typeof item.id !== 'string' || typeof item.type !== 'string') continue
    nodes.push({
      id: item.id,
      type: item.type,
      name: typeof item.name === 'string' && item.name.trim() ? item.name : item.type,
      config: isRecord(item.config) ? item.config : {},
      timeoutMs: typeof item.timeoutMs === 'number' ? item.timeoutMs : undefined,
    })
  }
  const nodeById = new Map(nodes.map((node) => [node.id, node]))

  const edges: SimEdge[] = []
  for (const item of rawEdges) {
    if (!isRecord(item) || typeof item.source !== 'string' || typeof item.target !== 'string') continue
    if (!nodeById.has(item.source) || !nodeById.has(item.target)) continue
    edges.push({
      source: item.source,
      sourceHandle: typeof item.sourceHandle === 'string' ? item.sourceHandle : 'out',
      target: item.target,
    })
  }
  return { nodes, edges, nodeById }
}

interface SimContext {
  runId: number
  runMode: 'debug' | 'published'
  triggerSource: 'web_debug' | 'web_published' | 'miniprogram'
  startValidatedInput: Record<string, unknown>
  chatModelIds: ReadonlySet<number>
}

interface ExecuteSegmentResult {
  events: SimEvent[]
  state: MockExecutionState
  waitingApproval: { nodeId: string; input: { title: string; description: string }; timeoutMs: number } | null
  failure: { nodeId: string; code: string; message: string } | null
  finalStatus: 'succeeded' | 'failed' | null
  finalOutput: Record<string, unknown> | null
  finalErrorCode: string | null
  finalErrorMessage: string | null
}

const DEFAULT_APPROVAL_TIMEOUT_MS = 300000

/** 从给定状态执行节点，直到运行结束或停在 human_approval 等待审批。 */
function executeNodes(
  nodes: SimNode[],
  edges: SimEdge[],
  ctx: SimContext,
  initialState?: MockExecutionState | null,
): ExecuteSegmentResult {
  const nodeById = new Map(nodes.map((node) => [node.id, node]))
  const statusMap = new Map<string, NodeRunStatus>()
  for (const node of nodes) {
    statusMap.set(node.id, initialState?.statuses[node.id] ?? 'pending')
  }
  const outputs = new Map<string, unknown>(Object.entries(initialState?.outputs ?? {}))
  const events: SimEvent[] = []
  const runCtx = { id: ctx.runId, mode: ctx.runMode, triggerSource: ctx.triggerSource }
  const buildScope = (): Record<string, unknown> => {
    const scope: Record<string, unknown> = { run: runCtx }
    for (const [key, value] of outputs) scope[key] = value
    return scope
  }
  const serializeState = (): MockExecutionState => ({
    statuses: Object.fromEntries(statusMap) as MockExecutionState['statuses'],
    outputs: Object.fromEntries(outputs),
  })

  let failure: { nodeId: string; code: string; message: string } | null = null
  let waitingApproval: ExecuteSegmentResult['waitingApproval'] = null
  let progressed = true
  while (progressed && !failure && !waitingApproval) {
    progressed = false
    for (const node of nodes) {
      if (statusMap.get(node.id) !== 'pending') continue

      if (node.type === 'start') {
        statusMap.set(node.id, 'succeeded')
        outputs.set(node.id, cloneJson(ctx.startValidatedInput))
        events.push({
          kind: 'exec',
          nodeId: node.id,
          ok: true,
          // start 节点 input 记录归一化输入（与 workflow_runs.input 相同，workflow-engine.md 7.3）
          input: cloneJson(ctx.startValidatedInput),
          output: cloneJson(ctx.startValidatedInput),
        })
        progressed = true
        continue
      }

      const incoming = edges.filter((edge) => edge.target === node.id)
      if (incoming.length === 0) {
        statusMap.set(node.id, 'skipped')
        events.push({ kind: 'skipped', nodeId: node.id })
        progressed = true
        continue
      }

      const allResolved = incoming.every((edge) => {
        const sourceStatus = statusMap.get(edge.source)
        return sourceStatus === 'succeeded' || sourceStatus === 'skipped'
      })
      if (!allResolved) continue

      const fired = incoming.map((edge) => {
        if (statusMap.get(edge.source) !== 'succeeded') return false
        const source = nodeById.get(edge.source)
        if (source?.type === 'condition') {
          const out = outputs.get(source.id)
          const result = isRecord(out) ? out.result === true : false
          return edge.sourceHandle === (result ? 'true' : 'false')
        }
        return true
      })

      const ready = node.type === 'end' ? fired.some(Boolean) : fired.every(Boolean)
      if (!ready) {
        statusMap.set(node.id, 'skipped')
        events.push({ kind: 'skipped', nodeId: node.id })
        progressed = true
        continue
      }

      if (node.type === 'human_approval') {
        const scope = buildScope()
        const title = stringifyValue(evalTemplate(typeof node.config.title === 'string' ? node.config.title : '', scope))
        const description = stringifyValue(
          evalTemplate(typeof node.config.description === 'string' ? node.config.description : '', scope),
        )
        const input = { title, description }
        if (title.trim() === '') {
          statusMap.set(node.id, 'failed')
          events.push({
            kind: 'exec',
            nodeId: node.id,
            ok: false,
            input,
            output: null,
            errorCode: 'NODE_EXECUTION_FAILED',
            errorMessage: '审批标题不能为空',
          })
          failure = { nodeId: node.id, code: 'NODE_EXECUTION_FAILED', message: '审批标题不能为空' }
          progressed = true
          break
        }
        statusMap.set(node.id, 'running')
        const timeoutMs = node.timeoutMs ?? DEFAULT_APPROVAL_TIMEOUT_MS
        events.push({ kind: 'approval_wait', nodeId: node.id, input, timeoutMs })
        waitingApproval = { nodeId: node.id, input, timeoutMs }
        progressed = true
        break
      }

      const outcome = executeSimNode(node, {
        scope: buildScope(),
        startValidatedInput: ctx.startValidatedInput,
        chatModelIds: ctx.chatModelIds,
      })
      if (outcome.ok) {
        statusMap.set(node.id, 'succeeded')
        outputs.set(node.id, outcome.output)
        events.push({
          kind: 'exec',
          nodeId: node.id,
          ok: true,
          input: outcome.input,
          output: outcome.output,
          logs: outcome.logs,
        })
      } else {
        statusMap.set(node.id, 'failed')
        events.push({
          kind: 'exec',
          nodeId: node.id,
          ok: false,
          input: outcome.input,
          output: null,
          errorCode: outcome.errorCode ?? 'NODE_EXECUTION_FAILED',
          errorMessage: outcome.errorMessage ?? '节点执行失败',
          logs: outcome.logs,
        })
        failure = {
          nodeId: node.id,
          code: outcome.errorCode ?? 'NODE_EXECUTION_FAILED',
          message: outcome.errorMessage ?? '节点执行失败',
        }
        progressed = true
        break
      }
      progressed = true
    }
  }

  if (waitingApproval) {
    return {
      events,
      state: serializeState(),
      waitingApproval,
      failure: null,
      finalStatus: null,
      finalOutput: null,
      finalErrorCode: null,
      finalErrorMessage: null,
    }
  }

  let finalStatus: 'succeeded' | 'failed' = 'succeeded'
  let finalOutput: Record<string, unknown> | null = null
  let finalErrorCode: string | null = null
  let finalErrorMessage: string | null = null

  if (failure) {
    finalStatus = 'failed'
    const failedNode = nodeById.get(failure.nodeId)
    finalErrorCode = failure.code
    finalErrorMessage = `节点「${failedNode?.name ?? failure.nodeId}」执行失败：${failure.message}`
  } else {
    const succeededEnds = nodes
      .filter((node) => node.type === 'end' && statusMap.get(node.id) === 'succeeded')
      .map((node) => node.id)
      .sort()
    const firstEnd = succeededEnds[0]
    if (firstEnd) {
      const out = outputs.get(firstEnd)
      finalOutput = isRecord(out) ? (cloneJson(out) as Record<string, unknown>) : null
    } else {
      finalStatus = 'failed'
      finalErrorCode = 'NO_EXECUTABLE_END'
      finalErrorMessage = '没有任何结束节点成功执行'
    }
  }

  return {
    events,
    state: serializeState(),
    waitingApproval: null,
    failure,
    finalStatus,
    finalOutput,
    finalErrorCode,
    finalErrorMessage,
  }
}

/** 把执行事件转换为带时间偏移的计划步骤。 */
function buildPlanSteps(
  events: SimEvent[],
  startCursor: number,
): { steps: MockRunStep[]; cursor: number } {
  let cursor = startCursor
  const steps: MockRunStep[] = []
  events.forEach((event, index) => {
    if (event.kind === 'skipped') {
      cursor += 160
      steps.push({ at: cursor, kind: 'node.skipped', nodeId: event.nodeId, status: 'skipped', durationMs: 0 })
      return
    }
    if (event.kind === 'approval_wait') {
      cursor += 180
      steps.push({ at: cursor, kind: 'node.started', nodeId: event.nodeId })
      steps.push({
        at: cursor,
        kind: 'approval.wait',
        nodeId: event.nodeId,
        input: event.input ?? null,
        timeoutMs: event.timeoutMs,
        durationMs: 0,
      })
      return
    }
    if (!event.skipStarted) {
      cursor += 180
      steps.push({ at: cursor, kind: 'node.started', nodeId: event.nodeId })
    } else {
      cursor += 40
    }
    const durationMs = event.skipStarted ? 120 : 320 + ((index * 97) % 380)
    cursor += durationMs
    steps.push({
      at: cursor,
      kind: 'node.finished',
      nodeId: event.nodeId,
      status: event.ok ? 'succeeded' : 'failed',
      input: event.input ?? null,
      output: event.output ?? null,
      errorCode: event.errorCode ?? null,
      errorMessage: event.errorMessage ?? null,
      durationMs,
      logs: event.logs,
    })
  })
  return { steps, cursor }
}

export function buildRunPlan(args: BuildRunPlanArgs): BuildRunPlanResult {
  const graph = parseSimGraph(args.definition)
  const { nodes } = graph
  const result = executeNodes(graph.nodes, graph.edges, {
    runId: args.runId,
    runMode: args.runMode,
    triggerSource: args.triggerSource,
    startValidatedInput: args.validatedInput,
    chatModelIds: args.chatModelIds,
  })

  let cursor = 150
  const plan: MockRunStep[] = [{ at: cursor, kind: 'run.started' }]
  const built = buildPlanSteps(result.events, cursor)
  plan.push(...built.steps)
  cursor = built.cursor

  if (!result.waitingApproval) {
    cursor += 180
    plan.push({
      at: cursor,
      kind: 'run.finished',
      status: result.finalStatus ?? 'succeeded',
      output: result.finalOutput,
      errorCode: result.finalErrorCode,
      errorMessage: result.finalErrorMessage,
      durationMs: cursor,
    })
  }

  const nodeRuns: MockNodeRunRecord[] = nodes.map((node) => ({
    id: args.allocateNodeRunId(),
    nodeId: node.id,
    nodeType: node.type,
    nodeName: node.name,
    status: 'pending',
    attempt: 0,
    input: null,
    output: null,
    outputTruncated: false,
    errorCode: null,
    errorMessage: null,
    startedAt: null,
    finishedAt: null,
    durationMs: null,
  }))

  return {
    nodeRuns,
    plan,
    finalStatus: result.waitingApproval
      ? 'waiting_approval'
      : (result.finalStatus ?? 'succeeded'),
    finalOutput: result.finalOutput,
    finalErrorCode: result.finalErrorCode,
    finalErrorMessage: result.finalErrorMessage,
    executionState: result.state,
  }
}

function stateFromRun(run: MockRunRecord): MockExecutionState {
  if (run.executionState) return run.executionState
  return {
    statuses: Object.fromEntries(run.nodeRuns.map((item) => [item.nodeId, item.status])) as MockExecutionState['statuses'],
    outputs: Object.fromEntries(
      run.nodeRuns
        .filter((item) => item.status === 'succeeded' && item.output !== null && item.output !== undefined)
        .map((item) => [item.nodeId, item.output]),
    ),
  }
}

function chatModelIdsForOwner(db: MockDb, ownerId: number): Set<number> {
  return new Set(
    db.modelConfigs
      .filter((config) => config.userId === ownerId && config.kind === 'chat')
      .map((config) => config.id),
  )
}

/**
 * 审批决定后恢复运行：approved 完成节点并继续执行后续节点；rejected 以 APPROVAL_REJECTED 失败终止。
 * 修改 approval / run.plan / run.executionState；调用方负责持久化并推进/广播事件。
 */
export function resumeRunAfterApproval(
  db: MockDb,
  run: MockRunRecord,
  approval: MockApprovalRecord,
  decision: 'approved' | 'rejected',
  comment: string,
  nowMs: number,
): void {
  const nowIso = new Date(nowMs).toISOString()
  approval.status = decision
  approval.decisionComment = comment
  approval.decidedAt = nowIso
  run.waitingApproval = null

  const elapsed = Math.max(0, nowMs - run.planStartedAt)
  const nodeRun = run.nodeRuns.find((item) => item.nodeId === approval.nodeId)
  const nodeName = nodeRun?.nodeName ?? approval.nodeId
  const input = { title: approval.title, description: approval.description }
  const state = stateFromRun(run)

  if (decision === 'rejected') {
    const message = comment ? `人工审批被拒绝：${comment}` : '人工审批被拒绝'
    state.statuses[approval.nodeId] = 'failed'
    run.executionState = state
    const built = buildPlanSteps(
      [
        {
          kind: 'exec',
          nodeId: approval.nodeId,
          ok: false,
          input,
          output: null,
          errorCode: 'APPROVAL_REJECTED',
          errorMessage: message,
          skipStarted: true,
        },
      ],
      elapsed,
    )
    const finishCursor = built.cursor + 180
    run.plan.push(...built.steps, {
      at: finishCursor,
      kind: 'run.finished',
      status: 'failed',
      output: null,
      errorCode: 'APPROVAL_REJECTED',
      errorMessage: `节点「${nodeName}」执行失败：${message}`,
      durationMs: finishCursor,
    })
    return
  }

  state.statuses[approval.nodeId] = 'succeeded'
  state.outputs[approval.nodeId] = { approved: true, comment }
  run.executionState = state

  if (!run.definition) {
    const built = buildPlanSteps(
      [
        {
          kind: 'exec',
          nodeId: approval.nodeId,
          ok: true,
          input,
          output: { approved: true, comment },
          skipStarted: true,
        },
      ],
      elapsed,
    )
    run.plan.push(...built.steps)
    return
  }

  const graph = parseSimGraph(run.definition)
  const result = executeNodes(graph.nodes, graph.edges, {
    runId: run.id,
    runMode: run.runMode,
    triggerSource: run.triggerSource,
    startValidatedInput: run.input,
    chatModelIds: chatModelIdsForOwner(db, run.workflowOwnerId),
  }, state)
  run.executionState = result.state
  const events: SimEvent[] = [
    {
      kind: 'exec',
      nodeId: approval.nodeId,
      ok: true,
      input,
      output: { approved: true, comment },
      skipStarted: true,
    },
    ...result.events,
  ]
  const built = buildPlanSteps(events, elapsed)
  run.plan.push(...built.steps)
  if (!result.waitingApproval) {
    const finishCursor = built.cursor + 180
    run.plan.push({
      at: finishCursor,
      kind: 'run.finished',
      status: result.finalStatus ?? 'succeeded',
      output: result.finalOutput,
      errorCode: result.finalErrorCode,
      errorMessage: result.finalErrorMessage,
      durationMs: finishCursor,
    })
  }
}

// ---------------------------------------------------------------------------
// 推进计划 / 事件
// ---------------------------------------------------------------------------

export function nextRunEvent(run: MockRunRecord, event: SseEventName, data: unknown): MockRunEvent {
  run.eventSeq += 1
  return { id: run.eventSeq, event, data }
}

export function runFinishedEventData(run: MockRunRecord): RunFinishedEvent {
  return {
    runId: run.id,
    status: run.status,
    errorCode: run.errorCode,
    errorMessage: run.errorMessage,
    durationMs: run.durationMs ?? 0,
    finishedAt: run.finishedAt ?? new Date().toISOString(),
    output: run.output,
  }
}

function pushLog(
  db: MockDb,
  run: MockRunRecord,
  entry: Omit<MockRunLogRecord, 'id' | 'runId'>,
  events: MockRunEvent[],
): MockRunLogRecord {
  const log: MockRunLogRecord = { id: db.nextId.runLog, runId: run.id, ...entry }
  db.nextId.runLog += 1
  db.runLogs.push(log)
  events.push({ id: log.id, event: 'run.log', data: { ...log } satisfies RunLog })
  return log
}

function applyStep(
  db: MockDb,
  run: MockRunRecord,
  step: MockRunStep,
  atIso: string,
): MockRunEvent[] {
  const events: MockRunEvent[] = []
  const nodeRun = step.nodeId ? run.nodeRuns.find((item) => item.nodeId === step.nodeId) : undefined

  switch (step.kind) {
    case 'run.started': {
      run.status = 'running'
      run.startedAt = atIso
      events.push(nextRunEvent(run, 'run.started', { runId: run.id, startedAt: atIso, at: atIso }))
      pushLog(
        db,
        run,
        { nodeRunId: null, nodeId: '', level: 'info', message: '运行开始', fields: null, createdAt: atIso },
        events,
      )
      break
    }
    case 'node.started': {
      if (!nodeRun) break
      nodeRun.status = 'running'
      nodeRun.attempt = 1
      nodeRun.startedAt = atIso
      events.push(
        nextRunEvent(run, 'node.started', {
          runId: run.id,
          nodeId: nodeRun.nodeId,
          nodeType: nodeRun.nodeType,
          nodeName: nodeRun.nodeName,
          attempt: 1,
          at: atIso,
        }),
      )
      pushLog(
        db,
        run,
        {
          nodeRunId: nodeRun.id,
          nodeId: nodeRun.nodeId,
          level: 'info',
          message: `${nodeRun.nodeName} 开始执行`,
          fields: { attempt: 1 },
          createdAt: atIso,
        },
        events,
      )
      break
    }
    case 'approval.wait': {
      if (!nodeRun) break
      const input = isRecord(step.input) ? step.input : {}
      const title = typeof input.title === 'string' ? input.title : ''
      const description = typeof input.description === 'string' ? input.description : ''
      nodeRun.input = { title, description }
      let approval = db.approvals.find(
        (item) => item.runId === run.id && item.nodeId === nodeRun.nodeId,
      )
      if (!approval) {
        approval = {
          id: db.nextId.approval,
          runId: run.id,
          workflowId: run.workflowId,
          workflowName: run.workflowName,
          nodeId: nodeRun.nodeId,
          approverUserId: run.triggeredBy,
          title,
          description,
          status: 'pending',
          decisionComment: '',
          decidedAt: null,
          createdAt: atIso,
        }
        db.nextId.approval += 1
        db.approvals.push(approval)
      } else if (approval.status === 'canceled') {
        approval.status = 'pending'
        approval.title = title
        approval.description = description
        approval.decisionComment = ''
        approval.decidedAt = null
      }
      run.waitingApproval = {
        nodeId: nodeRun.nodeId,
        approvalId: approval.id,
        deadlineAt: run.planStartedAt + step.at + (step.timeoutMs ?? DEFAULT_APPROVAL_TIMEOUT_MS),
      }
      break
    }
    case 'node.finished': {
      if (!nodeRun) break
      const status = step.status ?? 'succeeded'
      nodeRun.status = status
      nodeRun.attempt = 1
      nodeRun.input = step.input ?? null
      nodeRun.output = step.output ?? null
      nodeRun.errorCode = step.errorCode ?? null
      nodeRun.errorMessage = step.errorMessage ?? null
      nodeRun.durationMs = step.durationMs ?? 0
      nodeRun.finishedAt = atIso
      if (step.logs && step.logs.length > 0) {
        for (const log of step.logs) {
          pushLog(
            db,
            run,
            {
              nodeRunId: nodeRun.id,
              nodeId: nodeRun.nodeId,
              level: log.level,
              message: log.message,
              fields: log.fields,
              createdAt: atIso,
            },
            events,
          )
        }
      }
      events.push(
        nextRunEvent(run, 'node.finished', {
          runId: run.id,
          nodeId: nodeRun.nodeId,
          nodeType: nodeRun.nodeType,
          nodeName: nodeRun.nodeName,
          status,
          attempt: 1,
          durationMs: nodeRun.durationMs,
          errorCode: nodeRun.errorCode,
          errorMessage: nodeRun.errorMessage,
          at: atIso,
        }),
      )
      pushLog(
        db,
        run,
        {
          nodeRunId: nodeRun.id,
          nodeId: nodeRun.nodeId,
          level: status === 'failed' ? 'error' : 'info',
          message:
            status === 'failed'
              ? `${nodeRun.nodeName} 执行失败：${nodeRun.errorMessage ?? '未知错误'}`
              : `${nodeRun.nodeName} 执行完成`,
          fields: { attempt: 1, durationMs: nodeRun.durationMs },
          createdAt: atIso,
        },
        events,
      )
      break
    }
    case 'node.skipped': {
      if (!nodeRun) break
      nodeRun.status = 'skipped'
      nodeRun.attempt = 0
      events.push(
        nextRunEvent(run, 'node.finished', {
          runId: run.id,
          nodeId: nodeRun.nodeId,
          nodeType: nodeRun.nodeType,
          nodeName: nodeRun.nodeName,
          status: 'skipped',
          attempt: 0,
          durationMs: 0,
          errorCode: null,
          errorMessage: null,
          at: atIso,
        }),
      )
      pushLog(
        db,
        run,
        {
          nodeRunId: nodeRun.id,
          nodeId: nodeRun.nodeId,
          level: 'info',
          message: `${nodeRun.nodeName} 被跳过（分支未命中）`,
          fields: null,
          createdAt: atIso,
        },
        events,
      )
      break
    }
    case 'run.finished': {
      run.status =
        step.status === 'failed' ? 'failed' : step.status === 'canceled' ? 'canceled' : 'succeeded'
      run.output = (step.output as Record<string, unknown> | null | undefined) ?? null
      run.errorCode = step.errorCode ?? null
      run.errorMessage = step.errorMessage ?? null
      run.durationMs = step.durationMs ?? 0
      run.finishedAt = atIso
      pushLog(
        db,
        run,
        {
          nodeRunId: null,
          nodeId: '',
          level: run.status === 'failed' ? 'warn' : 'info',
          message: `运行结束：${run.status}${run.errorCode ? `（${run.errorCode}）` : ''}`,
          fields: { durationMs: run.durationMs },
          createdAt: atIso,
        },
        events,
      )
      events.push(nextRunEvent(run, 'run.finished', runFinishedEventData(run)))
      break
    }
  }
  return events
}

/** 按当前时间推进运行计划，返回本次产生的事件（调用方负责持久化与广播）。 */
export function advanceRun(db: MockDb, run: MockRunRecord): MockRunEvent[] {
  const events: MockRunEvent[] = []
  if (isTerminalRunStatus(run.status)) return events
  if (run.waitingApproval && Date.now() >= run.waitingApproval.deadlineAt) {
    const waiting = run.waitingApproval
    const currentElapsed = Math.max(0, Date.now() - run.planStartedAt)
    const approval = db.approvals.find((item) => item.id === waiting.approvalId)
    if (approval && approval.status === 'pending') approval.status = 'canceled'
    const nodeRun = run.nodeRuns.find((item) => item.nodeId === waiting.nodeId)
    run.waitingApproval = null
    run.plan.push(
      {
        at: currentElapsed,
        kind: 'node.finished',
        nodeId: waiting.nodeId,
        status: 'failed',
        input: nodeRun?.input ?? null,
        output: null,
        errorCode: 'NODE_TIMEOUT',
        errorMessage: '节点执行超时',
        durationMs: currentElapsed,
      },
      {
        at: currentElapsed,
        kind: 'run.finished',
        status: 'failed',
        output: null,
        errorCode: 'NODE_TIMEOUT',
        errorMessage: `节点「${nodeRun?.nodeName ?? waiting.nodeId}」执行失败：节点执行超时`,
        durationMs: currentElapsed,
      },
    )
  }
  const elapsed = Date.now() - run.planStartedAt
  while (run.nextStepIndex < run.plan.length) {
    const step = run.plan[run.nextStepIndex]
    if (!step || step.at > elapsed) break
    run.nextStepIndex += 1
    const atIso = new Date(run.planStartedAt + step.at).toISOString()
    events.push(...applyStep(db, run, step, atIso))
    if (isTerminalRunStatus(run.status)) break
  }
  return events
}

/** 推进并广播事件（供查询/列表/SSE 处理器复用）。 */
export function advanceAndPublish(db: MockDb, run: MockRunRecord): MockRunEvent[] {
  const events = advanceRun(db, run)
  if (events.length > 0) publishRunEvents(run.id, events)
  return events
}

// ---------------------------------------------------------------------------
// 序列化为 API 结构
// ---------------------------------------------------------------------------

function compareNodeRuns(a: MockNodeRunRecord, b: MockNodeRunRecord): number {
  const aStarted = a.startedAt !== null
  const bStarted = b.startedAt !== null
  if (aStarted !== bStarted) return aStarted ? -1 : 1
  if (a.startedAt && b.startedAt && a.startedAt !== b.startedAt) {
    return a.startedAt < b.startedAt ? -1 : 1
  }
  return a.nodeId.localeCompare(b.nodeId)
}

export function toRunSummary(run: MockRunRecord): RunSummary {
  return {
    id: run.id,
    workflowId: run.workflowId,
    workflowName: run.workflowName,
    runMode: run.runMode,
    triggerSource: run.triggerSource,
    triggeredBy: run.triggeredBy,
    status: run.status,
    errorCode: run.errorCode,
    errorMessage: run.errorMessage,
    cancelRequested: run.cancelRequested,
    startedAt: run.startedAt,
    finishedAt: run.finishedAt,
    durationMs: run.durationMs,
    createdAt: run.createdAt,
  }
}

export function toRunDetail(run: MockRunRecord): RunDetail {
  const nodeRuns: NodeRun[] = [...run.nodeRuns].sort(compareNodeRuns).map((item) => ({
    id: item.id,
    nodeId: item.nodeId,
    nodeType: item.nodeType,
    nodeName: item.nodeName,
    status: item.status,
    attempt: item.attempt,
    input: item.input ?? null,
    output: item.output ?? null,
    outputTruncated: item.outputTruncated,
    errorCode: item.errorCode,
    errorMessage: item.errorMessage,
    startedAt: item.startedAt,
    finishedAt: item.finishedAt,
    durationMs: item.durationMs,
  }))
  return {
    ...toRunSummary(run),
    workflowVersionId: run.workflowVersionId,
    input: run.input,
    output: run.output,
    nodeRuns,
  }
}

/** 把未知的 definition 中的 start.inputs 提取为校验错误用（供运行创建时检查输入）。 */
export function extractStartInputs(definition: WorkflowDefinitionJson): {
  name: string
  type: string
  required: boolean
  default?: unknown
  description: string
}[] {
  const nodes = Array.isArray(definition.nodes) ? definition.nodes : []
  const startNode = nodes.find((node) => isRecord(node) && node.type === 'start')
  if (!isRecord(startNode) || !isRecord(startNode.config)) return []
  const inputs = Array.isArray(startNode.config.inputs) ? startNode.config.inputs : []
  const result: {
    name: string
    type: string
    required: boolean
    default?: unknown
    description: string
  }[] = []
  for (const input of inputs) {
    if (!isRecord(input) || typeof input.name !== 'string') continue
    const item: {
      name: string
      type: string
      required: boolean
      default?: unknown
      description: string
    } = {
      name: input.name,
      type: typeof input.type === 'string' ? input.type : 'string',
      required: input.required === true,
      description: typeof input.description === 'string' ? input.description : '',
    }
    if (input.default !== undefined) item.default = input.default
    result.push(item)
  }
  return result
}

export type StartInputSchema = ReturnType<typeof extractStartInputs>[number]

/** 按 start.inputs 校验并补默认值（对应 workflow-engine.md 4.1 的运行输入校验）。 */
export function validateRunInputAgainstSchema(
  schema: StartInputSchema[],
  rawInput: Record<string, unknown>,
):
  | { ok: true; value: Record<string, unknown> }
  | { ok: false; message: string } {
  const value: Record<string, unknown> = {}
  for (const input of schema) {
    const provided = Object.prototype.hasOwnProperty.call(rawInput, input.name)
      ? rawInput[input.name]
      : undefined
    if (provided === undefined || provided === null) {
      if (input.required) return { ok: false, message: `缺少必填参数：${input.name}` }
      value[input.name] = input.default !== undefined ? input.default : null
      continue
    }
    switch (input.type) {
      case 'string':
        if (typeof provided !== 'string') {
          return { ok: false, message: `参数 ${input.name} 类型应为 string` }
        }
        break
      case 'number':
        if (typeof provided !== 'number' || !Number.isFinite(provided)) {
          return { ok: false, message: `参数 ${input.name} 类型应为 number` }
        }
        break
      case 'boolean':
        if (typeof provided !== 'boolean') {
          return { ok: false, message: `参数 ${input.name} 类型应为 boolean` }
        }
        break
      case 'object':
        if (!isRecord(provided)) {
          return { ok: false, message: `参数 ${input.name} 类型应为 object` }
        }
        break
      case 'array':
        if (!Array.isArray(provided)) {
          return { ok: false, message: `参数 ${input.name} 类型应为 array` }
        }
        break
      default:
        break
    }
    value[input.name] = provided
  }
  return { ok: true, value }
}

