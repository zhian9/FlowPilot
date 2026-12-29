/**
 * 工作流定义常量：节点类型元信息、handle、限制、校验错误码、条件运算符。
 *
 * 唯一来源：docs/workflow-engine.md（第 3、4、5、6、8、10 节）。
 * 编辑器、变量选择器、校验错误映射都必须引用这里的常量，不得另造。
 */
import type { ConditionOperator, NodeType } from './types'

/** 边 handle 常量（第 5 节）。 */
export const HANDLE = {
  /** 所有非 start 节点的入边 handle */
  IN: 'in',
  /** 非条件节点的出边 handle */
  OUT: 'out',
  /** condition 节点 true 分支出边 handle */
  CONDITION_TRUE: 'true',
  /** condition 节点 false 分支出边 handle */
  CONDITION_FALSE: 'false',
} as const

export interface NodeTypeMeta {
  type: NodeType
  /** 中文展示名（workflow-engine.md 4.x 标题） */
  label: string
  /** 缺省节点名（第 3 节：缺省时按类型给默认名） */
  defaultName: string
  /** 缺省节点超时（毫秒） */
  defaultTimeoutMs: number
  /** 是否允许 retry 字段（仅 llm / http / knowledge / agent） */
  supportsRetry: boolean
  /** 入边 handle；start 无入边 */
  targetHandle: string | null
  /** 出边 handle 列表；end 无出边，condition 为 true/false 两个 */
  sourceHandles: readonly string[]
  /** 节点面板中的一句话说明 */
  description: string
}

export const NODE_TYPE_META: Record<NodeType, NodeTypeMeta> = {
  start: {
    type: 'start',
    label: '开始',
    defaultName: '开始',
    defaultTimeoutMs: 5000,
    supportsRetry: false,
    targetHandle: null,
    sourceHandles: [HANDLE.OUT],
    description: '定义工作流输入参数，有且仅有一个',
  },
  end: {
    type: 'end',
    label: '结束',
    defaultName: '结束',
    defaultTimeoutMs: 5000,
    supportsRetry: false,
    targetHandle: HANDLE.IN,
    sourceHandles: [],
    description: '定义工作流输出，1～10 个，条件分支各自结束',
  },
  llm: {
    type: 'llm',
    label: '大语言模型',
    defaultName: '大语言模型',
    defaultTimeoutMs: 120000,
    supportsRetry: true,
    targetHandle: HANDLE.IN,
    sourceHandles: [HANDLE.OUT],
    description: '调用对话模型，输出文本',
  },
  condition: {
    type: 'condition',
    label: '条件判断',
    defaultName: '条件判断',
    defaultTimeoutMs: 5000,
    supportsRetry: false,
    targetHandle: HANDLE.IN,
    sourceHandles: [HANDLE.CONDITION_TRUE, HANDLE.CONDITION_FALSE],
    description: '受限表达式判断，走 true / false 分支',
  },
  http: {
    type: 'http',
    label: 'HTTP 请求',
    defaultName: 'HTTP 请求',
    defaultTimeoutMs: 30000,
    supportsRetry: true,
    targetHandle: HANDLE.IN,
    sourceHandles: [HANDLE.OUT],
    description: '调用外部 HTTP 接口（含 SSRF 防护）',
  },
  knowledge: {
    type: 'knowledge',
    label: '知识库检索',
    defaultName: '知识库检索',
    defaultTimeoutMs: 30000,
    supportsRetry: true,
    targetHandle: HANDLE.IN,
    sourceHandles: [HANDLE.OUT],
    description: '在指定知识库中语义检索 Top-K 片段',
  },
  agent: {
    type: 'agent',
    label: 'Agent 工具调用',
    defaultName: 'Agent 工具调用',
    defaultTimeoutMs: 180000,
    supportsRetry: true,
    targetHandle: HANDLE.IN,
    sourceHandles: [HANDLE.OUT],
    description: '自主循环调用模型与工具（知识库 / HTTP）',
  },
  json_parse: {
    type: 'json_parse',
    label: 'JSON 解析',
    defaultName: 'JSON 解析',
    defaultTimeoutMs: 5000,
    supportsRetry: false,
    targetHandle: HANDLE.IN,
    sourceHandles: [HANDLE.OUT],
    description: '解析 JSON 字符串并按静态路径提取字段',
  },
  human_approval: {
    type: 'human_approval',
    label: '人工审批',
    defaultName: '人工审批',
    defaultTimeoutMs: 300000,
    supportsRetry: false,
    targetHandle: HANDLE.IN,
    sourceHandles: [HANDLE.OUT],
    description: '等待运行触发者审批（通过 / 拒绝）后继续',
  },
  code: {
    type: 'code',
    label: '代码执行',
    defaultName: '代码执行',
    defaultTimeoutMs: 5000,
    supportsRetry: false,
    targetHandle: HANDLE.IN,
    sourceHandles: [HANDLE.OUT],
    description: '在受限沙箱中执行 ES5.1 JavaScript 变换 JSON 数据',
  },
}

/** 支持重试配置的节点类型。 */
export const RETRYABLE_NODE_TYPES: readonly NodeType[] = ['llm', 'http', 'knowledge', 'agent']

/** 节点 ID 规则与保留字（第 3 节）。 */
export const NODE_ID_PATTERN = /^[a-zA-Z][a-zA-Z0-9_]{0,31}$/
export const RESERVED_NODE_IDS = ['run', 'sys'] as const
export const EDGE_ID_PATTERN = /^[a-zA-Z0-9_-]{1,64}$/
export const START_INPUT_NAME_PATTERN = /^[a-zA-Z_][a-zA-Z0-9_]{0,31}$/
/** agent 工具函数名（workflow-engine.md 4.7） */
export const AGENT_TOOL_NAME_PATTERN = /^[a-zA-Z_][a-zA-Z0-9_]{0,31}$/
/** json_parse.path 静态路径格式（workflow-engine.md 4.8；空串由校验单独允许） */
export const JSON_PARSE_PATH_PATTERN =
  /^[a-zA-Z_][a-zA-Z0-9_]*(\.[a-zA-Z_][a-zA-Z0-9_]*|\[\d+\])*$/
/** start inputs[].name 不能是 run（workflow-engine.md 第 8 节说明）。 */
export const RESERVED_INPUT_NAMES = ['run'] as const

/** 各类限制（第 4、10 节）。 */
export const DEFINITION_LIMITS = {
  MAX_DEFINITION_BYTES: 512 * 1024,
  MIN_NODES: 1,
  MAX_NODES: 100,
  MAX_EDGES: 200,
  MIN_START_NODES: 1,
  MAX_START_NODES: 1,
  MIN_END_NODES: 1,
  MAX_END_NODES: 10,
  MAX_NODE_NAME_LENGTH: 50,
  MAX_START_INPUTS: 20,
  MIN_START_INPUTS: 1,
  MAX_END_OUTPUTS: 20,
  MIN_END_OUTPUTS: 1,
  MAX_INPUT_DESCRIPTION_LENGTH: 200,
  MAX_PROMPT_LENGTH: 8000,
  MAX_TEMPLATE_LENGTH: 2000,
  MIN_TIMEOUT_MS: 1000,
  MAX_TIMEOUT_MS: 300000,
  MIN_RETRY_ATTEMPTS: 1,
  MAX_RETRY_ATTEMPTS: 3,
  MIN_RETRY_BACKOFF_MS: 100,
  MAX_RETRY_BACKOFF_MS: 5000,
  MAX_CONDITION_DEPTH: 3,
  MAX_CONDITION_LEAVES: 20,
  MIN_CONDITION_CHILDREN: 1,
  MAX_CONDITION_CHILDREN: 20,
  MAX_HTTP_HEADERS: 20,
  MAX_HTTP_QUERY: 20,
  MAX_HTTP_KEY_LENGTH: 100,
  MIN_LLM_TEMPERATURE: 0,
  MAX_LLM_TEMPERATURE: 2,
  DEFAULT_LLM_TEMPERATURE: 0.7,
  MIN_LLM_MAX_TOKENS: 1,
  MAX_LLM_MAX_TOKENS: 8192,
  DEFAULT_LLM_MAX_TOKENS: 1024,
  MIN_KNOWLEDGE_TOPK: 1,
  MAX_KNOWLEDGE_TOPK: 10,
  DEFAULT_KNOWLEDGE_TOPK: 4,
  MIN_KNOWLEDGE_SCORE_THRESHOLD: 0,
  MAX_KNOWLEDGE_SCORE_THRESHOLD: 1,
  DEFAULT_KNOWLEDGE_SCORE_THRESHOLD: 0,
  MAX_AGENT_TOOLS: 5,
  MIN_AGENT_MAX_ITERATIONS: 1,
  MAX_AGENT_MAX_ITERATIONS: 10,
  DEFAULT_AGENT_MAX_ITERATIONS: 5,
  MAX_AGENT_TOOL_DESCRIPTION_LENGTH: 200,
  MAX_JSON_PARSE_PATH_LENGTH: 200,
  MAX_APPROVAL_TITLE_LENGTH: 200,
  MAX_APPROVAL_DESCRIPTION_LENGTH: 2000,
  MAX_CODE_SOURCE_LENGTH: 4000,
  DEFAULT_RETRY_MAX_ATTEMPTS: 1,
  DEFAULT_RETRY_BACKOFF_MS: 500,
  /** http 请求禁用请求头 */
  FORBIDDEN_HTTP_HEADERS: ['host', 'content-length'],
} as const

/** 条件运算符（6.2）：requiresRight=false 的运算符不需要 right。 */
export interface ConditionOperatorMeta {
  operator: ConditionOperator
  label: string
  requiresRight: boolean
}

export const CONDITION_OPERATOR_META: readonly ConditionOperatorMeta[] = [
  { operator: 'eq', label: '等于', requiresRight: true },
  { operator: 'neq', label: '不等于', requiresRight: true },
  { operator: 'gt', label: '大于', requiresRight: true },
  { operator: 'gte', label: '大于等于', requiresRight: true },
  { operator: 'lt', label: '小于', requiresRight: true },
  { operator: 'lte', label: '小于等于', requiresRight: true },
  { operator: 'contains', label: '包含', requiresRight: true },
  { operator: 'not_contains', label: '不包含', requiresRight: true },
  { operator: 'starts_with', label: '以…开头', requiresRight: true },
  { operator: 'ends_with', label: '以…结尾', requiresRight: true },
  { operator: 'in', label: '在列表中', requiresRight: true },
  { operator: 'not_in', label: '不在列表中', requiresRight: true },
  { operator: 'is_empty', label: '为空', requiresRight: false },
  { operator: 'is_not_empty', label: '不为空', requiresRight: false },
]

export const CONDITION_OPERATOR_MAP: Record<ConditionOperator, ConditionOperatorMeta> = Object.fromEntries(
  CONDITION_OPERATOR_META.map((meta) => [meta.operator, meta]),
) as Record<ConditionOperator, ConditionOperatorMeta>

/** 校验错误码（第 8 节）—— ValidationError.code 的取值。 */
export const VALIDATION_ERROR_CODES = [
  'SCHEMA_INVALID',
  'SIZE_EXCEEDED',
  'INVALID_NODE_ID',
  'DUPLICATE_NODE_ID',
  'UNKNOWN_NODE_TYPE',
  'INVALID_CONFIG',
  'INVALID_HANDLE',
  'EDGE_ENDPOINT_NOT_FOUND',
  'DUPLICATE_EDGE',
  'SELF_LOOP',
  'INVALID_EDGE_ID',
  'DUPLICATE_EDGE_ID',
  'MISSING_START',
  'MULTIPLE_START',
  'MISSING_END',
  'TOO_MANY_END',
  'INVALID_START_EDGE',
  'INVALID_END_EDGE',
  'MISSING_INCOMING',
  'MISSING_OUTGOING',
  'GRAPH_CYCLE',
  'UNREACHABLE_NODE',
  'CANNOT_REACH_END',
  'TEMPLATE_SYNTAX',
  'NON_ANCESTOR_REF',
  'INVALID_VARIABLE_REF',
  'MODEL_CONFIG_NOT_FOUND',
  'KNOWLEDGE_BASE_NOT_FOUND',
  'INVALID_CONDITION',
] as const
export type ValidationErrorCode = (typeof VALIDATION_ERROR_CODES)[number]

/** 校验错误码的中文说明（用于编辑器错误面板的辅助展示；message 仍以后端返回为准）。 */
export const VALIDATION_ERROR_LABELS: Record<ValidationErrorCode, string> = {
  SCHEMA_INVALID: '定义结构不符合 Schema',
  SIZE_EXCEEDED: '定义超出大小/节点数/边数限制',
  INVALID_NODE_ID: '节点 ID 不合法',
  DUPLICATE_NODE_ID: '节点 ID 重复',
  UNKNOWN_NODE_TYPE: '不支持的节点类型',
  INVALID_CONFIG: '节点配置不合法',
  INVALID_HANDLE: '边 handle 与节点类型不匹配',
  EDGE_ENDPOINT_NOT_FOUND: '边引用了不存在的节点',
  DUPLICATE_EDGE: '重复的边',
  SELF_LOOP: '不允许自环',
  INVALID_EDGE_ID: '边 ID 不合法',
  DUPLICATE_EDGE_ID: '边 ID 重复',
  MISSING_START: '缺少开始节点',
  MULTIPLE_START: '开始节点只能有一个',
  MISSING_END: '缺少结束节点',
  TOO_MANY_END: '结束节点超过 10 个',
  INVALID_START_EDGE: '开始节点不能有入边',
  INVALID_END_EDGE: '结束节点不能有出边',
  MISSING_INCOMING: '节点缺少入边',
  MISSING_OUTGOING: '节点缺少出边',
  GRAPH_CYCLE: '工作流中存在环',
  UNREACHABLE_NODE: '节点从开始节点不可达',
  CANNOT_REACH_END: '节点无法到达任何结束节点',
  TEMPLATE_SYNTAX: '模板语法错误',
  NON_ANCESTOR_REF: '引用了非祖先节点，或 end 引用了不支配它的节点',
  INVALID_VARIABLE_REF: '无效的变量引用',
  MODEL_CONFIG_NOT_FOUND: '引用的模型配置不存在',
  KNOWLEDGE_BASE_NOT_FOUND: '引用的知识库不存在',
  INVALID_CONDITION: '条件表达式不合法',
}

/** 运行时错误码中文说明（7.5，用于运行详情/调试面板展示）。 */
export const RUNTIME_ERROR_LABELS: Record<string, string> = {
  TEMPLATE_SYNTAX: '模板语法错误',
  TEMPLATE_RESOLVE_ERROR: '模板引用求值失败',
  NODE_TIMEOUT: '节点执行超时',
  NODE_EXECUTION_FAILED: '节点执行失败',
  MODEL_CONFIG_NOT_FOUND: '模型配置不存在',
  LLM_CALL_FAILED: '模型调用失败',
  AGENT_MAX_ITERATIONS: 'Agent 达到最大迭代轮数',
  JSON_PARSE_FAILED: 'JSON 解析失败',
  JSON_PATH_NOT_FOUND: 'JSON 路径不存在',
  APPROVAL_REJECTED: '人工审批被拒绝',
  CODE_EXECUTION_FAILED: '代码执行失败',
  HTTP_REQUEST_FAILED: 'HTTP 请求失败',
  SSRF_BLOCKED: '目标地址被安全策略拒绝',
  KNOWLEDGE_BASE_NOT_FOUND: '知识库不存在',
  KNOWLEDGE_RETRIEVE_FAILED: '知识库检索失败',
  RUN_TIMEOUT: '运行超时',
  RUN_CANCELED: '运行已取消',
  NO_EXECUTABLE_END: '没有可执行的结束节点',
  INTERNAL_ERROR: '引擎内部错误',
}
