/**
 * 工作流定义（Workflow Definition）TypeScript 类型。
 *
 * 唯一来源：docs/workflow-engine.md（第 2、3、4、5、6 节）。
 * 与 API 的 docs/api/openapi.yaml 中的 WorkflowDefinitionJson 对应：
 * 画布编辑器读写这份结构，后端引擎与校验器消费同一份结构。
 * 禁止在此添加 workflow-engine.md 未定义的节点类型或配置字段。
 */
import type { StartInputType } from '@/api/types'

/** 当前定义 schema 版本（workflow-engine.md 第 2 节：固定为 1）。 */
export const SCHEMA_VERSION = 1

/** 支持的节点类型：第一版 6 种 + 第二版新增 agent（4.7）、json_parse（4.8）、human_approval（4.9）、code（4.10）。 */
export const NODE_TYPES = [
  'start',
  'end',
  'llm',
  'condition',
  'http',
  'knowledge',
  'agent',
  'json_parse',
  'human_approval',
  'code',
] as const
export type NodeType = (typeof NODE_TYPES)[number]

/** 后续扩展保留类型名：校验器以 UNKNOWN_NODE_TYPE 拒绝，编辑器不得创建。 */
export const RESERVED_NODE_TYPES = [] as const
export type ReservedNodeType = (typeof RESERVED_NODE_TYPES)[number]

// ---------------------------------------------------------------------------
// 节点通用结构（第 3 节）
// ---------------------------------------------------------------------------

export interface Position {
  x: number
  y: number
}

/** 节点重试配置：仅 llm / http / knowledge / agent 生效。 */
export interface RetryConfig {
  /** 1～3，默认 1 */
  maxAttempts: number
  /** 100～5000（毫秒），默认 500 */
  backoffMs: number
}

/** 所有节点共有的元信息字段（id 必填，其余可选）。 */
export interface NodeBase {
  /** 唯一节点 ID：^[a-zA-Z][a-zA-Z0-9_]{0,31}$，且不能是保留字 run / sys */
  id: string
  /** 显示名，1～50 字符；缺省按类型给默认名 */
  name?: string
  /** {x, y}，仅编辑器使用；缺省 {0, 0} */
  position?: Position
  /** 节点超时（毫秒），1000～300000；缺省取类型默认值 */
  timeoutMs?: number
}

// ---------------------------------------------------------------------------
// 各节点类型配置（第 4 节）
// ---------------------------------------------------------------------------

/** start.inputs[]（与 API StartInput 结构一致）。 */
export interface StartInputDef {
  /** ^[a-zA-Z_][a-zA-Z0-9_]{0,31}$，节点内唯一 */
  name: string
  type: StartInputType
  /** 默认 false */
  required: boolean
  /** 可选；required=true 时不允许提供非 null 的 default；提供时类型必须匹配 */
  default?: unknown
  /** 0～200 字符，作为表单提示 */
  description: string
}

/** start — 开始节点（4.1） */
export interface StartConfig {
  /** 1～20 项（第一版要求 ≥1 项） */
  inputs: StartInputDef[]
}

export interface EndOutputDef {
  /** 同 start 的命名规则，唯一 */
  name: string
  /** 模板字符串；整串为单个引用时保留原始类型，否则结果为字符串 */
  value: string
}

/** end — 结束节点（4.2） */
export interface EndConfig {
  /** 1～20 项 */
  outputs: EndOutputDef[]
}

/** llm — 大语言模型节点（4.3） */
export interface LlmConfig {
  /** 引用当前用户的 model_configs.id，且 kind=chat */
  modelConfigId: number
  /** 模板，≤ 8000 字符 */
  systemPrompt?: string
  /** 模板，≤ 8000 字符 */
  userPrompt: string
  /** 0～2，默认 0.7 */
  temperature?: number
  /** 1～8192，默认 1024 */
  maxTokens?: number
}

export const CONDITION_LOGICS = ['and', 'or'] as const
export type ConditionLogic = (typeof CONDITION_LOGICS)[number]

export const CONDITION_OPERATORS = [
  'eq',
  'neq',
  'gt',
  'gte',
  'lt',
  'lte',
  'contains',
  'not_contains',
  'starts_with',
  'ends_with',
  'in',
  'not_in',
  'is_empty',
  'is_not_empty',
] as const
export type ConditionOperator = (typeof CONDITION_OPERATORS)[number]

/** 组合条件：根节点必须是 group（6.2）。 */
export interface ConditionGroup {
  type: 'group'
  logic: ConditionLogic
  /** 1～20 项 */
  conditions: ConditionExpression[]
}

/** 叶子条件：left / right 都是模板字符串（不含 {{ 即字面量）。 */
export interface ConditionLeaf {
  type: 'condition'
  left: string
  operator: ConditionOperator
  /** is_empty / is_not_empty 不需要 right；其余运算符必填 */
  right?: string
}

export type ConditionExpression = ConditionGroup | ConditionLeaf

/** condition — 条件判断节点（4.4） */
export interface ConditionConfig {
  /** 根节点必须是 type=group 的组合条件 */
  expression: ConditionGroup
}

export const HTTP_METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'] as const
export type HttpMethod = (typeof HTTP_METHODS)[number]

export const HTTP_BODY_TYPES = ['none', 'json', 'text', 'form'] as const
export type HttpBodyType = (typeof HTTP_BODY_TYPES)[number]

/** headers / query / form 的键值项：key 为静态字符串，value 为模板 */
export interface KeyValueItem {
  key: string
  value: string
}

export type JsonValue =
  | string
  | number
  | boolean
  | null
  | JsonValue[]
  | { [key: string]: JsonValue }

/**
 * http.body 的可能取值（4.5）：
 * - bodyType=none：必须为 null / 省略
 * - bodyType=json：任意 JSON 值（字符串叶子可为模板）
 * - bodyType=text：模板字符串
 * - bodyType=form：{key, value} 数组
 */
export type HttpBody = JsonValue | string | KeyValueItem[] | null

/** http — HTTP 请求节点（4.5） */
export interface HttpConfig {
  method: HttpMethod
  /** 模板字符串，必须为 http:// 或 https:// 开头 */
  url: string
  /** 最多 20 项；key 1～100 字符，不能是 Host / Content-Length */
  headers?: KeyValueItem[]
  /** 最多 20 项；值为 null 时忽略该参数（模板求值结果） */
  query?: KeyValueItem[]
  /** none（默认）/ json / text / form */
  bodyType?: HttpBodyType
  body?: HttpBody
  /** 默认 true：状态码 ≥ 400 视为节点失败（HTTP_REQUEST_FAILED） */
  failOnHttpError?: boolean
}

/** knowledge — 知识库检索节点（4.6） */
export interface KnowledgeConfig {
  /** 引用当前用户的 knowledge_bases.id */
  knowledgeBaseId: number
  /** 模板，求值后不能为空串 */
  query: string
  /** 1～10，默认 4 */
  topK?: number
  /** 0～1，默认 0（不过滤） */
  scoreThreshold?: number
}

export const AGENT_TOOL_TYPES = ['knowledge', 'http'] as const
export type AgentToolType = (typeof AGENT_TOOL_TYPES)[number]

/** agent.tools[type=knowledge]（4.7） */
export interface AgentKnowledgeTool {
  type: 'knowledge'
  /** ^[a-zA-Z_][a-zA-Z0-9_]{0,31}$，节点内唯一 */
  name: string
  /** 1～200 字符 */
  description: string
  /** 引用当前用户的 knowledge_bases.id */
  knowledgeBaseId: number
  /** 1～10，默认 4 */
  topK?: number
  /** 0～1，默认 0 */
  scoreThreshold?: number
}

/** agent.tools[type=http]：复用 http 节点配置字段（4.5 / 4.7）。 */
export interface AgentHttpTool extends HttpConfig {
  type: 'http'
  /** ^[a-zA-Z_][a-zA-Z0-9_]{0,31}$，节点内唯一 */
  name: string
  /** 1～200 字符 */
  description: string
}

export type AgentTool = AgentKnowledgeTool | AgentHttpTool

/** agent — Agent 自主工具调用节点（4.7，第二版） */
export interface AgentConfig {
  /** 引用当前用户的 model_configs.id，且 kind=chat */
  modelConfigId: number
  /** 模板，≤ 8000 字符 */
  systemPrompt?: string
  /** 模板，≤ 8000 字符 */
  userPrompt: string
  /** 0～2，默认 0.7 */
  temperature?: number
  /** 1～8192，默认 1024 */
  maxTokens?: number
  /** 1～10，默认 5 */
  maxIterations?: number
  /** 0～5 项，缺省 [] */
  tools?: AgentTool[]
}

/** json_parse — JSON 解析与字段提取节点（4.8，第二版） */
export interface JSONParseConfig {
  /** 模板字符串，≤ 2000 字符；求值结果必须为字符串 */
  input: string
  /** 静态路径字符串（非模板），≤ 200 字符；空串表示取整个 JSON 文档 */
  path?: string
}

/** human_approval — 人工审批节点（4.9，第二版） */
export interface HumanApprovalConfig {
  /** 审批标题，模板字符串，≤ 200 字符；求值转字符串去空白不能为空 */
  title: string
  /** 审批说明，模板字符串，≤ 2000 字符，默认空串 */
  description?: string
}

/** code — 受限 JavaScript 代码节点（4.10，第二版） */
export interface CodeConfig {
  /** 模板字符串，≤ 2000 字符；求值结果作为脚本全局 input（非 JSON 值先按模板规则转换） */
  input: string
  /** JavaScript 函数体源码（ES5.1，非模板），≤ 4000 字符，顶层 return 返回 JSON 可序列化值 */
  code: string
}

// ---------------------------------------------------------------------------
// 节点（按 type 判别联合）
// ---------------------------------------------------------------------------

export interface StartNode extends NodeBase {
  type: 'start'
  config: StartConfig
}

export interface EndNode extends NodeBase {
  type: 'end'
  config: EndConfig
}

export interface LlmNode extends NodeBase {
  type: 'llm'
  config: LlmConfig
  retry?: RetryConfig
}

export interface ConditionNode extends NodeBase {
  type: 'condition'
  config: ConditionConfig
}

export interface HttpNode extends NodeBase {
  type: 'http'
  config: HttpConfig
  retry?: RetryConfig
}

export interface KnowledgeNode extends NodeBase {
  type: 'knowledge'
  config: KnowledgeConfig
  retry?: RetryConfig
}

export interface AgentNode extends NodeBase {
  type: 'agent'
  config: AgentConfig
  retry?: RetryConfig
}

export interface JsonParseNode extends NodeBase {
  type: 'json_parse'
  config: JSONParseConfig
}

export interface HumanApprovalNode extends NodeBase {
  type: 'human_approval'
  config: HumanApprovalConfig
}

export interface CodeNode extends NodeBase {
  type: 'code'
  config: CodeConfig
}

export type WorkflowNode =
  | StartNode
  | EndNode
  | LlmNode
  | ConditionNode
  | HttpNode
  | KnowledgeNode
  | AgentNode
  | JsonParseNode
  | HumanApprovalNode
  | CodeNode

// ---------------------------------------------------------------------------
// 边与顶层结构（第 2、5 节）
// ---------------------------------------------------------------------------

/** 边：sourceHandle / targetHandle 的取值见 constants.ts 的 HANDLE 与 NODE_TYPE_META。 */
export interface WorkflowEdge {
  /** 唯一，^[a-zA-Z0-9_-]{1,64}$ */
  id: string
  source: string
  /** 非条件节点固定 "out"；condition 节点为 "true" 或 "false" */
  sourceHandle: string
  target: string
  /** 固定 "in" */
  targetHandle: string
}

export interface WorkflowDefinition {
  schemaVersion: typeof SCHEMA_VERSION
  /** 1～100 个 */
  nodes: WorkflowNode[]
  /** 0～200 条 */
  edges: WorkflowEdge[]
}

// ---------------------------------------------------------------------------
// 运行时输出结构（第 4、7.3 节）—— 供后续变量选择器 / 运行详情使用
// ---------------------------------------------------------------------------

/** 各节点类型输出的顶层字段（start 的输出字段来自其 config.inputs[].name）。 */
export const NODE_OUTPUT_FIELDS: Record<NodeType, readonly string[]> = {
  start: [],
  end: [],
  llm: ['text'],
  condition: ['result'],
  http: ['statusCode', 'headers', 'body', 'truncated'],
  knowledge: ['chunks', 'context'],
  agent: ['text', 'iterations', 'toolCallCount'],
  json_parse: ['value'],
  human_approval: ['approved', 'comment'],
  code: ['value'],
}

/** 模板保留根 run 的可用字段（6.1）。 */
export const RUN_TEMPLATE_FIELDS = ['id', 'mode', 'triggerSource'] as const

/** 保留根名：不能作为节点 ID。 */
export const RESERVED_TEMPLATE_ROOTS = ['run', 'sys'] as const

/** 运行时错误码（7.5）—— run.errorCode / nodeRun.errorCode 的取值。 */
export const RUNTIME_ERROR_CODES = [
  'TEMPLATE_SYNTAX',
  'TEMPLATE_RESOLVE_ERROR',
  'NODE_TIMEOUT',
  'NODE_EXECUTION_FAILED',
  'MODEL_CONFIG_NOT_FOUND',
  'LLM_CALL_FAILED',
  'AGENT_MAX_ITERATIONS',
  'JSON_PARSE_FAILED',
  'JSON_PATH_NOT_FOUND',
  'APPROVAL_REJECTED',
  'CODE_EXECUTION_FAILED',
  'HTTP_REQUEST_FAILED',
  'SSRF_BLOCKED',
  'KNOWLEDGE_BASE_NOT_FOUND',
  'KNOWLEDGE_RETRIEVE_FAILED',
  'RUN_TIMEOUT',
  'RUN_CANCELED',
  'NO_EXECUTABLE_END',
  'INTERNAL_ERROR',
] as const
export type RuntimeErrorCode = (typeof RUNTIME_ERROR_CODES)[number]
