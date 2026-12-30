/**
 * MSW Mock 的内存数据库（持久化到 localStorage，刷新页面不丢数据）。
 *
 * 仅用于后端接口尚未就绪时的前端开发与演示：
 * - 数据结构参照 docs/api/openapi.yaml，仅包含 Mock 所需的最小子集；
 * - 该存储与后端数据库无关，不代表真实表结构；
 * - 存储中的 apiKey / password 为明文，仅存在于浏览器本地 Mock，不得用于任何真实凭据。
 */
import type {
  ModelKind,
  ModelProvider,
  UserRole,
  WorkflowDefinitionJson,
  WorkflowStatus,
} from '@/api/types'
import { MOCK_DEMO_ACCOUNT } from '@/lib/env'

export interface MockUserRecord {
  id: number
  username: string
  password: string
  nickname: string
  avatarUrl: string
  email: string | null
  role: UserRole
  createdAt: string
}

export interface MockRefreshTokenRecord {
  token: string
  userId: number
  /** 毫秒时间戳 */
  expiresAt: number
}

export interface MockModelConfigRecord {
  id: number
  userId: number
  name: string
  kind: ModelKind
  provider: ModelProvider
  baseUrl: string
  model: string
  /** 明文 API Key（仅 Mock 使用） */
  apiKey: string
  dimensions: number | null
  isDefault: boolean
  createdAt: string
  updatedAt: string
}

export interface MockWorkflowRecord {
  id: number
  userId: number
  name: string
  description: string
  status: WorkflowStatus
  publishedVersion: number | null
  /** 最近一次发布时间；未发布/已下线为 null */
  publishedAt: string | null
  draftRevision: number
  draftDefinition: WorkflowDefinitionJson
  draftUpdatedAt: string
  deleted: boolean
  createdAt: string
  updatedAt: string
}

export interface MockWorkflowVersionRecord {
  id: number
  workflowId: number
  userId: number
  /** 版本号：按工作流从 1 递增，不复用 */
  version: number
  changelog: string
  definition: WorkflowDefinitionJson
  createdBy: number
  createdAt: string
}

export interface MockNodeRunRecord {
  id: number
  nodeId: string
  nodeType: string
  nodeName: string
  status: 'pending' | 'running' | 'succeeded' | 'failed' | 'skipped' | 'canceled'
  attempt: number
  input: unknown
  output: unknown
  outputTruncated: boolean
  errorCode: string | null
  errorMessage: string | null
  startedAt: string | null
  finishedAt: string | null
  durationMs: number | null
}

export type MockRunStepKind =
  | 'run.started'
  | 'node.started'
  | 'node.finished'
  | 'node.skipped'
  | 'approval.wait'
  | 'run.finished'

export interface MockRunStepLog {
  level: 'debug' | 'info' | 'warn' | 'error'
  message: string
  fields: Record<string, unknown> | null
}

export interface MockRunStep {
  /** 相对 planStartedAt 的毫秒偏移 */
  at: number
  kind: MockRunStepKind
  nodeId?: string
  status?: 'succeeded' | 'failed' | 'skipped' | 'canceled'
  input?: unknown
  output?: unknown
  errorCode?: string | null
  errorMessage?: string | null
  durationMs?: number
  /** 节点完成前需要写入运行日志的条目（如 agent 每轮模型调用与工具调用） */
  logs?: MockRunStepLog[]
  /** approval.wait 步骤：审批节点超时（毫秒） */
  timeoutMs?: number
}

export interface MockExecutionState {
  statuses: Record<string, 'pending' | 'running' | 'succeeded' | 'failed' | 'skipped' | 'canceled'>
  outputs: Record<string, unknown>
}

export interface MockRunRecord {
  id: number
  workflowId: number
  workflowName: string
  workflowOwnerId: number
  triggeredBy: number
  runMode: 'debug' | 'published'
  triggerSource: 'web_debug' | 'web_published' | 'miniprogram'
  workflowVersionId: number | null
  status: 'pending' | 'running' | 'succeeded' | 'failed' | 'canceled' | 'timed_out'
  errorCode: string | null
  errorMessage: string | null
  cancelRequested: boolean
  createdAt: string
  startedAt: string | null
  finishedAt: string | null
  durationMs: number | null
  input: Record<string, unknown>
  output: Record<string, unknown> | null
  nodeRuns: MockNodeRunRecord[]
  plan: MockRunStep[]
  planStartedAt: number
  nextStepIndex: number
  eventSeq: number
  /** 运行使用的定义（human_approval 恢复执行时重新求值下游节点） */
  definition?: WorkflowDefinitionJson
  /** human_approval 暂停时的节点状态/输出快照 */
  executionState?: MockExecutionState
  /** 当前正在等待决定的审批（用于超时检查） */
  waitingApproval?: { nodeId: string; approvalId: number; deadlineAt: number } | null
}

export interface MockRunLogRecord {
  id: number
  runId: number
  nodeRunId: number | null
  nodeId: string
  level: 'debug' | 'info' | 'warn' | 'error'
  message: string
  fields: Record<string, unknown> | null
  createdAt: string
}

export interface MockApprovalRecord {
  id: number
  runId: number
  workflowId: number
  workflowName: string
  nodeId: string
  /** 审批人固定为运行触发者 */
  approverUserId: number
  title: string
  description: string
  status: 'pending' | 'approved' | 'rejected' | 'canceled'
  decisionComment: string
  decidedAt: string | null
  createdAt: string
}

export interface MockRunChecklistItemRecord {
  runId: number
  taskId: string
  /** UTC ISO 8601 毫秒 */
  checkedAt: string
}

export interface MockKnowledgeBaseRecord {
  id: number
  userId: number
  name: string
  description: string
  embeddingModelId: number
  chunkSize: number
  chunkOverlap: number
  createdAt: string
  updatedAt: string
}

export interface MockDocumentRecord {
  id: number
  kbId: number
  userId: number
  name: string
  sourceType: 'file' | 'text'
  fileName: string
  fileSize: number
  mimeType: string
  status: 'pending' | 'processing' | 'ready' | 'failed'
  chunkCount: number
  errorMessage: string
  createdAt: string
  updatedAt: string
  /** 文档文本（Mock 切分/检索用） */
  content: string
  /** 处理开始时间（毫秒时间戳）；Mock 按经过时间推进 pending → processing → ready/failed */
  processingStartedAt: number
}

export interface MockDb {
  nextId: {
    user: number
    modelConfig: number
    workflow: number
    workflowVersion: number
    run: number
    nodeRun: number
    runLog: number
    knowledgeBase: number
    document: number
    approval: number
  }
  users: MockUserRecord[]
  refreshTokens: MockRefreshTokenRecord[]
  modelConfigs: MockModelConfigRecord[]
  workflows: MockWorkflowRecord[]
  workflowVersions: MockWorkflowVersionRecord[]
  runs: MockRunRecord[]
  runLogs: MockRunLogRecord[]
  knowledgeBases: MockKnowledgeBaseRecord[]
  documents: MockDocumentRecord[]
  approvals: MockApprovalRecord[]
  runChecklistItems: MockRunChecklistItemRecord[]
}

const STORAGE_KEY = 'flowpilot.mock.db.v1'

let memoryFallback: MockDb | null = null

function createSeedDb(): MockDb {
  const now = new Date().toISOString()
  return {
    nextId: { user: 2, modelConfig: 1, workflow: 1, workflowVersion: 1, run: 1, nodeRun: 1, runLog: 1, knowledgeBase: 1, document: 1, approval: 1 },
    users: [
      {
        id: 1,
        username: MOCK_DEMO_ACCOUNT.username,
        password: MOCK_DEMO_ACCOUNT.password,
        nickname: MOCK_DEMO_ACCOUNT.nickname,
        avatarUrl: '',
        email: null,
        role: 'user',
        createdAt: now,
      },
    ],
    refreshTokens: [],
    modelConfigs: [],
    workflows: [],
    workflowVersions: [],
    runs: [],
    runLogs: [],
    knowledgeBases: [],
    documents: [],
    approvals: [],
    runChecklistItems: [],
  }
}

function isMockDb(value: unknown): value is MockDb {
  if (typeof value !== 'object' || value === null) return false
  const db = value as Partial<MockDb>
  return (
    typeof db.nextId === 'object' &&
    db.nextId !== null &&
    Array.isArray(db.users) &&
    Array.isArray(db.refreshTokens) &&
    Array.isArray(db.modelConfigs)
  )
}

/** 兼容旧版本 Mock 数据：补齐新增的集合与自增 ID 字段。 */
function hydrateDb(db: MockDb): MockDb {
  db.workflows = Array.isArray(db.workflows) ? db.workflows : []
  db.workflowVersions = Array.isArray(db.workflowVersions) ? db.workflowVersions : []
  db.runs = Array.isArray(db.runs) ? db.runs : []
  db.runLogs = Array.isArray(db.runLogs) ? db.runLogs : []
  db.knowledgeBases = Array.isArray(db.knowledgeBases) ? db.knowledgeBases : []
  db.documents = Array.isArray(db.documents) ? db.documents : []
  db.approvals = Array.isArray(db.approvals) ? db.approvals : []
  db.runChecklistItems = Array.isArray(db.runChecklistItems) ? db.runChecklistItems : []
  db.nextId.approval = typeof db.nextId.approval === 'number' ? db.nextId.approval : 1
  db.nextId.workflow = typeof db.nextId.workflow === 'number' ? db.nextId.workflow : 1
  db.nextId.workflowVersion =
    typeof db.nextId.workflowVersion === 'number' ? db.nextId.workflowVersion : 1
  db.nextId.run = typeof db.nextId.run === 'number' ? db.nextId.run : 1
  db.nextId.nodeRun = typeof db.nextId.nodeRun === 'number' ? db.nextId.nodeRun : 1
  db.nextId.runLog = typeof db.nextId.runLog === 'number' ? db.nextId.runLog : 1
  db.nextId.knowledgeBase = typeof db.nextId.knowledgeBase === 'number' ? db.nextId.knowledgeBase : 1
  db.nextId.document = typeof db.nextId.document === 'number' ? db.nextId.document : 1
  for (const workflow of db.workflows) {
    if (workflow.publishedAt === undefined) {
      workflow.publishedAt = workflow.status === 'published' ? workflow.updatedAt : null
    }
  }
  for (const run of db.runs) {
    if (!Array.isArray(run.plan)) run.plan = []
    if (!Array.isArray(run.nodeRuns)) run.nodeRuns = []
    if (typeof run.nextStepIndex !== 'number') run.nextStepIndex = 0
    if (typeof run.eventSeq !== 'number') run.eventSeq = 0
  }
  return db
}

export function readMockDb(): MockDb {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY)
    if (raw) {
      const parsed: unknown = JSON.parse(raw)
      if (isMockDb(parsed)) {
        return hydrateDb(parsed)
      }
    }
  } catch {
    // 解析失败则重建
  }
  if (memoryFallback) {
    return memoryFallback
  }
  const seeded = createSeedDb()
  writeMockDb(seeded)
  return seeded
}

export function writeMockDb(db: MockDb): void {
  memoryFallback = db
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(db))
  } catch {
    // localStorage 不可用时仅保留内存态
  }
}

/** 清空 Mock 数据并恢复预置账号（可用于开发调试）。 */
export function resetMockDb(): void {
  memoryFallback = null
  try {
    window.localStorage.removeItem(STORAGE_KEY)
  } catch {
    // ignore
  }
}
