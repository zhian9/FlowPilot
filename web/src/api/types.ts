/**
 * FlowPilot API 类型定义。
 *
 * 唯一来源：docs/api/openapi.yaml（字段级契约）与 docs/api/README.md（约定、SSE、错误码）。
 * 修改接口契约时：先改 docs/api/openapi.yaml，再同步本文件。
 * 字段名、枚举值、可空性必须与契约保持一致；禁止在此添加契约外字段。
 */

// ---------------------------------------------------------------------------
// 通用信封与分页
// ---------------------------------------------------------------------------

/** 所有 /api/v1 接口的统一响应信封（成功时 code=0，data 为业务数据）。 */
export interface Envelope<T> {
  code: number
  message: string
  data: T
  requestId: string
}

/** 统一响应信封（错误形态，data 为可选的结构化详情）。 */
export interface ErrorEnvelope {
  code: number
  message: string
  /** 结构化错误详情（可选；OpenAPI 中为 nullable） */
  data?: unknown
  requestId: string
}

/** 业务错误码（docs/api/README.md 2.1）。 */
export const ERROR_CODES = {
  OK: 0,
  VALIDATION_FAILED: 40001,
  WORKFLOW_INVALID: 40002,
  UNAUTHENTICATED: 40101,
  TOKEN_EXPIRED: 40102,
  FORBIDDEN: 40301,
  NOT_FOUND: 40401,
  CONFLICT: 40901,
  REVISION_CONFLICT: 40902,
  RATE_LIMITED: 42901,
  INTERNAL_ERROR: 50001,
  DEPENDENCY_UNAVAILABLE: 50301,
} as const

export type ErrorCode = (typeof ERROR_CODES)[keyof typeof ERROR_CODES]

/** 统一分页响应：{ items, total, page, pageSize }。 */
export interface Page<T> {
  items: T[]
  total: number
  page: number
  pageSize: number
}

/** 分页查询参数：page 从 1 开始；pageSize 1～100，默认 20。 */
export interface PageQuery {
  page?: number
  pageSize?: number
}

// ---------------------------------------------------------------------------
// 健康检查（不套信封）
// ---------------------------------------------------------------------------

export interface HealthStatus {
  status: 'ok'
}

export interface ReadyzStatus {
  status: 'ok' | 'unavailable'
  checks: {
    mysql: string
    redis: string
    qdrant: string
    minio: string
  }
}

// ---------------------------------------------------------------------------
// 用户与认证
// ---------------------------------------------------------------------------

export const USER_ROLES = ['user', 'admin'] as const
export type UserRole = (typeof USER_ROLES)[number]

export interface User {
  id: number
  username: string
  email: string | null
  nickname: string
  avatarUrl: string
  role: UserRole
  createdAt: string
}

export interface TokenPair {
  accessToken: string
  refreshToken: string
  tokenType: 'Bearer'
  /** Access Token 有效秒数（如 1800） */
  expiresIn: number
  user: User
}

export interface RegisterRequest {
  /** ^[a-zA-Z0-9_]{4,32}$ */
  username: string
  /** 8～64 位 */
  password: string
  /** 1～64 字符；缺省等于 username */
  nickname?: string
}

export interface LoginRequest {
  username: string
  password: string
}

export interface RefreshRequest {
  refreshToken: string
}

export interface WechatLoginRequest {
  /** wx.login / Taro.login 返回的临时登录凭证（小程序暂缓，契约保留） */
  code: string
}

export interface UpdateMeRequest {
  /** 1～64 字符 */
  nickname?: string
  /** ≤ 512 字符 */
  avatarUrl?: string
}

// ---------------------------------------------------------------------------
// 模型配置
// ---------------------------------------------------------------------------

export const MODEL_KINDS = ['chat', 'embedding'] as const
export type ModelKind = (typeof MODEL_KINDS)[number]

export const MODEL_PROVIDERS = ['deepseek', 'openai_compatible', 'opencode_go'] as const
export type ModelProvider = (typeof MODEL_PROVIDERS)[number]

export interface ModelConfig {
  id: number
  name: string
  kind: ModelKind
  provider: ModelProvider
  baseUrl: string
  model: string
  /** 掩码，形如 sk-****abcd；任何接口都不返回明文 */
  apiKeyMasked: string
  apiKeyLast4: string
  /** kind=embedding 时为整数；kind=chat 时为 null */
  dimensions: number | null
  isDefault: boolean
  createdAt: string
  updatedAt: string
}

export interface CreateModelConfigRequest {
  name: string
  kind: ModelKind
  provider: ModelProvider
  /** http:// 或 https:// 开头，≤ 255；provider=deepseek/opencode_go 时可省略（后端补默认地址） */
  baseUrl?: string
  model: string
  apiKey: string
  /** kind=embedding 必填（1～8192）；kind=chat 时必须为 null */
  dimensions?: number | null
  isDefault?: boolean
}

export interface UpdateModelConfigRequest {
  name?: string
  provider?: ModelProvider
  baseUrl?: string
  model?: string
  /** 省略或 null 表示不修改 */
  apiKey?: string | null
  dimensions?: number | null
  isDefault?: boolean
}

export interface ModelConfigTestResult {
  ok: boolean
  latencyMs: number
  model?: string
  /** ok=false 时的可读错误原因 */
  error?: string
}

// ---------------------------------------------------------------------------
// 工作流校验
// ---------------------------------------------------------------------------

/** 校验错误结构：code 取值见 docs/workflow-engine.md 第 8 节。 */
export interface ValidationError {
  code: string
  nodeId?: string | null
  edgeId?: string | null
  path?: string
  message: string
}

export interface ValidationResult {
  valid: boolean
  errors: ValidationError[]
}

/** 40002（WORKFLOW_INVALID）时信封 data 的结构。 */
export interface WorkflowInvalidData {
  errors: ValidationError[]
}

// ---------------------------------------------------------------------------
// 工作流
// ---------------------------------------------------------------------------

export const WORKFLOW_STATUSES = ['draft', 'published'] as const
export type WorkflowStatus = (typeof WORKFLOW_STATUSES)[number]

/** 工作流定义 JSON（结构见 docs/workflow-engine.md / features/workflow/definition）。 */
export type WorkflowDefinitionJson = Record<string, unknown>

export interface WorkflowSummary {
  id: number
  name: string
  description: string
  status: WorkflowStatus
  /** 当前线上版本号；未发布/已下线为 null */
  publishedVersion: number | null
  draftRevision: number
  createdAt: string
  updatedAt: string
}

export interface WorkflowDetail extends WorkflowSummary {
  /** 从草稿 start 节点提取的输入定义（草稿非法时可能为 []） */
  inputSchema: StartInput[]
}

export type WorkflowSummaryPage = Page<WorkflowSummary>

export interface CreateWorkflowRequest {
  /** 1～100 字符 */
  name: string
  /** ≤ 500 字符 */
  description?: string
  /** 省略或 null 时后端生成默认 start → end 定义 */
  definition?: WorkflowDefinitionJson | null
}

export interface UpdateWorkflowRequest {
  name?: string
  description?: string
}

export interface WorkflowDraft {
  definition: WorkflowDefinitionJson
  revision: number
  updatedAt: string
}

export interface SaveDraftRequest {
  definition: WorkflowDefinitionJson
  /** 客户端持有的草稿修订号；与服务端不一致返回 40902 */
  revision: number
}

export interface SaveDraftResult {
  revision: number
  updatedAt: string
  validation: ValidationResult
}

export interface ValidateRequest {
  definition: WorkflowDefinitionJson
}

export interface PublishRequest {
  /** ≤ 500 字符 */
  changelog?: string
}

export interface PublishResult {
  version: number
  versionId: number
  publishedAt: string
}

export interface WorkflowVersionSummary {
  id: number
  version: number
  changelog: string
  createdBy: number
  createdAt: string
}

export interface WorkflowVersionDetail extends WorkflowVersionSummary {
  definition: WorkflowDefinitionJson
}

export interface WorkflowListQuery extends PageQuery {
  /** 按名称模糊匹配，≤ 100 */
  keyword?: string
  status?: WorkflowStatus
}

// ---------------------------------------------------------------------------
// 运行
// ---------------------------------------------------------------------------

export const RUN_MODES = ['debug', 'published'] as const
export type RunMode = (typeof RUN_MODES)[number]

export const RUN_STATUSES = [
  'pending',
  'running',
  'succeeded',
  'failed',
  'canceled',
  'timed_out',
] as const
export type RunStatus = (typeof RUN_STATUSES)[number]

/** 非终态运行状态；终态：succeeded / failed / canceled / timed_out */
export const RUN_NON_TERMINAL_STATUSES: readonly RunStatus[] = ['pending', 'running']

export const NODE_RUN_STATUSES = [
  'pending',
  'running',
  'succeeded',
  'failed',
  'skipped',
  'canceled',
] as const
export type NodeRunStatus = (typeof NODE_RUN_STATUSES)[number]

export const TRIGGER_SOURCES = ['web_debug', 'web_published', 'miniprogram'] as const
export type TriggerSource = (typeof TRIGGER_SOURCES)[number]

export interface CreateRunRequest {
  mode: RunMode
  /** 运行输入，按所选用定义 start 节点 inputs 校验 */
  input: Record<string, unknown>
}

export interface RunCreated {
  id: number
  workflowId: number
  runMode: RunMode
  status: 'pending'
  createdAt: string
}

export interface RunSummary {
  id: number
  workflowId: number
  /** 工作流当前名称（工作流被软删除后仍可取到），用于运行列表展示 */
  workflowName: string
  runMode: RunMode
  triggerSource: TriggerSource
  triggeredBy: number
  status: RunStatus
  /** 运行级错误码（workflow-engine.md 7.5），成功时为 null */
  errorCode?: string | null
  errorMessage?: string | null
  cancelRequested: boolean
  startedAt?: string | null
  finishedAt?: string | null
  durationMs?: number | null
  createdAt: string
}

export type RunSummaryPage = Page<RunSummary>

export interface NodeRun {
  id: number
  nodeId: string
  nodeType: string
  nodeName: string
  status: NodeRunStatus
  attempt: number
  /** 最后一次尝试的实际输入（解析后的值）；超过 64KB 截断为 {truncated, preview} */
  input?: unknown
  /** 节点输出对象；超过 64KB 截断为 {truncated, preview} */
  output?: unknown
  outputTruncated: boolean
  errorCode?: string | null
  errorMessage?: string | null
  startedAt?: string | null
  finishedAt?: string | null
  durationMs?: number | null
}

export interface RunDetail extends RunSummary {
  workflowVersionId: number | null
  input: Record<string, unknown>
  /** 运行输出（第一个成功 end 节点的输出对象）；未成功/无输出时为 null（契约中为必填可空字段） */
  output: Record<string, unknown> | null
  /** 按 startedAt 升序、nodeId 字典序，未开始的排在最后 */
  nodeRuns: NodeRun[]
}

export const RUN_LOG_LEVELS = ['debug', 'info', 'warn', 'error'] as const
export type RunLogLevel = (typeof RUN_LOG_LEVELS)[number]

export interface RunLog {
  id: number
  runId: number
  nodeRunId: number | null
  nodeId: string
  level: RunLogLevel
  message: string
  fields?: Record<string, unknown> | null
  createdAt: string
}

export interface RunLogsResult {
  items: RunLog[]
  hasMore: boolean
  /** 本次返回的最后一条日志 ID（无日志时为请求的 afterId） */
  lastId: number
}

export interface CancelResult {
  id: number
  status: RunStatus
  cancelRequested: boolean
}

/** 运行结果任务清单勾选状态（docs/api/README.md 4.10）。 */
export interface RunChecklist {
  checkedTaskIds: string[]
}

export interface ChecklistToggleRequest {
  checked: boolean
}

export interface ChecklistToggleResult {
  taskId: string
  checked: boolean
  updatedAt: string
}

export interface RunListQuery extends PageQuery {
  workflowId?: number
  status?: RunStatus
  /** mine 仅返回 triggeredBy=当前用户；all（默认）按可见性返回 */
  scope?: 'all' | 'mine'
}

export interface RunLogsQuery {
  afterId?: number
  limit?: number
}

// ---------------------------------------------------------------------------
// 人工审批（human_approval 节点）
// ---------------------------------------------------------------------------

export const APPROVAL_STATUSES = ['pending', 'approved', 'rejected', 'canceled'] as const
export type ApprovalStatus = (typeof APPROVAL_STATUSES)[number]

export const APPROVAL_DECISIONS = ['approved', 'rejected'] as const
export type ApprovalDecision = (typeof APPROVAL_DECISIONS)[number]

export interface Approval {
  id: number
  runId: number
  workflowId: number
  workflowName: string
  nodeId: string
  title: string
  description: string
  status: ApprovalStatus
  decisionComment: string
  decidedAt: string | null
  createdAt: string
}

export type ApprovalPage = Page<Approval>

export interface ApprovalListQuery extends PageQuery {
  /** pending（默认）仅待审批；all 返回全部状态 */
  status?: 'pending' | 'all'
  /** 按运行 ID 过滤 */
  runId?: number
}

export interface ApprovalDecisionRequest {
  decision: ApprovalDecision
  /** 审批意见（可选，≤ 500 字符） */
  comment?: string
}

// ---------------------------------------------------------------------------
// 已发布工作流
// ---------------------------------------------------------------------------

export interface PublishedWorkflow {
  id: number
  name: string
  description: string
  ownerNickname: string
  publishedVersion: number
  publishedAt: string
  /** StartInput[]，用于运行端生成参数表单 */
  inputs: StartInput[]
}

export type PublishedWorkflowPage = Page<PublishedWorkflow>

export interface PublishedWorkflowListQuery extends PageQuery {
  /** 匹配名称/描述，≤ 100 */
  keyword?: string
}

// ---------------------------------------------------------------------------
// 知识库与文档
// ---------------------------------------------------------------------------

export const START_INPUT_TYPES = ['string', 'number', 'boolean', 'object', 'array'] as const
export type StartInputType = (typeof START_INPUT_TYPES)[number]

/** 开始节点输入定义（同时用于工作流 inputSchema 与已发布工作流 inputs）。 */
export interface StartInput {
  /** ^[a-zA-Z_][a-zA-Z0-9_]{0,31}$ */
  name: string
  type: StartInputType
  required: boolean
  /** 可选默认值；required=true 时不得提供非 null 默认值；类型须与 type 匹配 */
  default?: unknown
  /** ≤ 200 字符 */
  description: string
}

export interface KnowledgeBase {
  id: number
  name: string
  description: string
  embeddingModelId: number
  embeddingModelName: string
  dimensions: number
  chunkSize: number
  chunkOverlap: number
  documentCount: number
  chunkCount: number
  createdAt: string
  updatedAt: string
}

export interface CreateKnowledgeBaseRequest {
  name: string
  description?: string
  embeddingModelId: number
  /** 100～2000，默认 500 */
  chunkSize?: number
  /** 0～chunkSize/2，默认 80 */
  chunkOverlap?: number
}

export interface UpdateKnowledgeBaseRequest {
  name?: string
  description?: string
}

export interface Chunk {
  chunkId: number
  documentId: number
  documentName: string
  chunkIndex: number
  content: string
  /** 0～1 */
  score: number
}

export interface SearchRequest {
  /** 1～1000 字符 */
  query: string
  /** 1～10，默认 4 */
  topK?: number
  /** 0～1，默认 0 */
  scoreThreshold?: number
}

export interface SearchResult {
  chunks: Chunk[]
  latencyMs: number
}

export const DOCUMENT_STATUSES = ['pending', 'processing', 'ready', 'failed'] as const
export type DocumentStatus = (typeof DOCUMENT_STATUSES)[number]

export const DOCUMENT_SOURCE_TYPES = ['file', 'text'] as const
export type DocumentSourceType = (typeof DOCUMENT_SOURCE_TYPES)[number]

export interface Document {
  id: number
  kbId: number
  name: string
  sourceType: DocumentSourceType
  fileName: string
  fileSize: number
  mimeType: string
  status: DocumentStatus
  chunkCount: number
  errorMessage: string
  createdAt: string
  updatedAt: string
}

export type DocumentPage = Page<Document>

export interface DocumentListQuery extends PageQuery {
  status?: DocumentStatus
}

export interface TextDocumentRequest {
  /** 1～255 字符 */
  name: string
  /** 1～1,000,000 字符 */
  content: string
}

// ---------------------------------------------------------------------------
// SSE 事件（docs/api/README.md 第 5 节）
// ---------------------------------------------------------------------------

export const SSE_EVENT_NAMES = [
  'run.snapshot',
  'run.started',
  'node.started',
  'node.finished',
  'run.log',
  'run.finished',
] as const
export type SseEventName = (typeof SSE_EVENT_NAMES)[number]

/** run.snapshot：Run 详情（同 GET /runs/{id} 的 data，含 nodeRuns） */
export type RunSnapshotEvent = RunDetail

export interface RunStartedEvent {
  runId: number
  startedAt: string
  at: string
}

export interface NodeStartedEvent {
  runId: number
  nodeId: string
  nodeType: string
  nodeName: string
  /** 从 1 开始的尝试次数（含重试） */
  attempt: number
  at: string
}

export interface NodeFinishedEvent {
  runId: number
  nodeId: string
  nodeType: string
  nodeName: string
  status: NodeRunStatus
  attempt: number
  durationMs: number
  errorCode?: string | null
  errorMessage?: string | null
  at: string
}

/** run.log 的 data 即 RunLog 对象 */
export type RunLogEvent = RunLog

export interface RunFinishedEvent {
  runId: number
  status: RunStatus
  errorCode: string | null
  errorMessage: string | null
  durationMs: number
  finishedAt: string
  output?: Record<string, unknown> | null
}

/** SSE 事件名 → data 类型映射。 */
export interface SseEventDataMap {
  'run.snapshot': RunSnapshotEvent
  'run.started': RunStartedEvent
  'node.started': NodeStartedEvent
  'node.finished': NodeFinishedEvent
  'run.log': RunLogEvent
  'run.finished': RunFinishedEvent
}
