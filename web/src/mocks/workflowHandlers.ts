/**
 * MSW Mock 工作流处理器：/workflows、/workflows/{id}、draft、validate、publish、offline、versions、duplicate。
 * 字段与错误码按 docs/api/openapi.yaml 与 docs/api/README.md 4.4。
 */
import { http } from 'msw'

import {
  ERROR_CODES,
  type PublishResult,
  type SaveDraftResult,
  type StartInput,
  type ValidationError,
  type ValidationResult,
  type WorkflowDefinitionJson,
  type WorkflowDetail,
  type WorkflowDraft,
  type WorkflowSummary,
  type WorkflowVersionDetail,
  type WorkflowVersionSummary,
} from '@/api/types'
import { createDefaultDefinition } from '@/features/workflow/definition'

import {
  readMockDb,
  writeMockDb,
  type MockDb,
  type MockWorkflowRecord,
  type MockWorkflowVersionRecord,
} from './db'
import { fail, ok, readJsonBody, requireAuth, simulateLatency } from './utils'
import {
  validateDefinitionStructure,
  validateWorkflowDefinition,
  type MockValidationContext,
} from './workflow-validator'

const MAX_DEFINITION_BYTES = 512 * 1024

function cloneJson<T>(value: T): T {
  return structuredClone(value)
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function findOwnedWorkflow(db: MockDb, userId: number, rawId: string | readonly string[] | undefined) {
  const id = Number(rawId)
  if (!Number.isInteger(id) || id <= 0) return null
  return db.workflows.find((w) => w.id === id && w.userId === userId && !w.deleted) ?? null
}

function toWorkflowSummary(w: MockWorkflowRecord): WorkflowSummary {
  return {
    id: w.id,
    name: w.name,
    description: w.description,
    status: w.status,
    publishedVersion: w.publishedVersion,
    draftRevision: w.draftRevision,
    createdAt: w.createdAt,
    updatedAt: w.updatedAt,
  }
}

function extractInputSchema(definition: WorkflowDefinitionJson): StartInput[] {
  const nodes = Array.isArray(definition.nodes) ? definition.nodes : []
  const startNode = nodes.find((node) => isRecord(node) && node.type === 'start')
  if (!isRecord(startNode) || !isRecord(startNode.config)) return []
  const inputs = Array.isArray(startNode.config.inputs) ? startNode.config.inputs : []
  const result: StartInput[] = []
  for (const input of inputs) {
    if (!isRecord(input) || typeof input.name !== 'string' || typeof input.type !== 'string') continue
    const item: StartInput = {
      name: input.name,
      type: input.type as StartInput['type'],
      required: input.required === true,
      description: typeof input.description === 'string' ? input.description : '',
    }
    if (input.default !== undefined) item.default = input.default
    result.push(item)
  }
  return result
}

function toWorkflowDetail(w: MockWorkflowRecord): WorkflowDetail {
  return { ...toWorkflowSummary(w), inputSchema: extractInputSchema(w.draftDefinition) }
}

function toVersionSummary(v: MockWorkflowVersionRecord): WorkflowVersionSummary {
  return {
    id: v.id,
    version: v.version,
    changelog: v.changelog,
    createdBy: v.createdBy,
    createdAt: v.createdAt,
  }
}

function buildValidationContext(db: MockDb, userId: number): MockValidationContext {
  return {
    chatModelConfigIds: new Set(
      db.modelConfigs.filter((c) => c.userId === userId && c.kind === 'chat').map((c) => c.id),
    ),
    knowledgeBaseIds: new Set(
      db.knowledgeBases.filter((kb) => kb.userId === userId).map((kb) => kb.id),
    ),
  }
}

function parsePagination(url: URL): { page: number; pageSize: number } | null {
  const pageRaw = url.searchParams.get('page')
  const pageSizeRaw = url.searchParams.get('pageSize')
  const page = pageRaw === null ? 1 : Number(pageRaw)
  const pageSize = pageSizeRaw === null ? 20 : Number(pageSizeRaw)
  if (!Number.isInteger(page) || page < 1) return null
  if (!Number.isInteger(pageSize) || pageSize < 1 || pageSize > 100) return null
  return { page, pageSize }
}

function workflowInvalid(errors: ValidationError[]) {
  return fail(400, ERROR_CODES.WORKFLOW_INVALID, '工作流定义校验未通过', { errors })
}

function handleListWorkflows() {
  return http.get('*/api/v1/workflows', async ({ request }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const url = new URL(request.url)
    const paging = parsePagination(url)
    if (!paging) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '分页参数不合法：page 从 1 开始，pageSize 为 1～100')
    }

    const keyword = (url.searchParams.get('keyword') ?? '').trim()
    if (keyword.length > 100) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'keyword 不能超过 100 个字符')
    }
    const status = url.searchParams.get('status')
    if (status !== null && status !== 'draft' && status !== 'published') {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'status 只能为 draft 或 published')
    }

    const db = readMockDb()
    const keywordLower = keyword.toLowerCase()
    const filtered = db.workflows
      .filter((w) => w.userId === auth.userId && !w.deleted)
      .filter((w) => (keywordLower ? w.name.toLowerCase().includes(keywordLower) : true))
      .filter((w) => (status ? w.status === status : true))
      .sort((a, b) => b.updatedAt.localeCompare(a.updatedAt) || b.id - a.id)

    const start = (paging.page - 1) * paging.pageSize
    const items = filtered.slice(start, start + paging.pageSize).map(toWorkflowSummary)
    return ok({
      items,
      total: filtered.length,
      page: paging.page,
      pageSize: paging.pageSize,
    })
  })
}

function handleCreateWorkflow() {
  return http.post('*/api/v1/workflows', async ({ request }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const body = await readJsonBody<{
      name?: unknown
      description?: unknown
      definition?: unknown
    }>(request)
    if (!body) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求体格式不正确')
    }

    const name = typeof body.name === 'string' ? body.name.trim() : ''
    if (!name || name.length > 100) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '名称需为 1～100 个字符')
    }
    const description = body.description ?? ''
    if (typeof description !== 'string' || description.length > 500) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '描述不能超过 500 个字符')
    }

    let definition: WorkflowDefinitionJson
    if (body.definition === undefined || body.definition === null) {
      definition = createDefaultDefinition() as unknown as WorkflowDefinitionJson
    } else {
      const errors = validateDefinitionStructure(body.definition)
      if (errors.length > 0) return workflowInvalid(errors)
      definition = cloneJson(body.definition as WorkflowDefinitionJson)
    }

    const db = readMockDb()
    const now = new Date().toISOString()
    const record: MockWorkflowRecord = {
      id: db.nextId.workflow,
      userId: auth.userId,
      name,
      description,
      status: 'draft',
      publishedVersion: null,
      publishedAt: null,
      draftRevision: 1,
      draftDefinition: definition,
      draftUpdatedAt: now,
      deleted: false,
      createdAt: now,
      updatedAt: now,
    }
    db.nextId.workflow += 1
    db.workflows.push(record)
    writeMockDb(db)
    return ok<WorkflowDetail>(toWorkflowDetail(record), 201)
  })
}

function handleGetWorkflow() {
  return http.get('*/api/v1/workflows/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const workflow = findOwnedWorkflow(db, auth.userId, params.id)
    if (!workflow) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')
    return ok<WorkflowDetail>(toWorkflowDetail(workflow))
  })
}

function handleUpdateWorkflow() {
  return http.patch('*/api/v1/workflows/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const body = await readJsonBody<{ name?: unknown; description?: unknown }>(request)
    if (!body) return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求体格式不正确')

    const db = readMockDb()
    const workflow = findOwnedWorkflow(db, auth.userId, params.id)
    if (!workflow) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')

    if (body.name !== undefined) {
      const name = typeof body.name === 'string' ? body.name.trim() : ''
      if (!name || name.length > 100) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, '名称需为 1～100 个字符')
      }
      workflow.name = name
    }
    if (body.description !== undefined) {
      if (typeof body.description !== 'string' || body.description.length > 500) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, '描述不能超过 500 个字符')
      }
      workflow.description = body.description
    }
    workflow.updatedAt = new Date().toISOString()
    writeMockDb(db)
    return ok<WorkflowDetail>(toWorkflowDetail(workflow))
  })
}

function handleDeleteWorkflow() {
  return http.delete('*/api/v1/workflows/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const workflow = findOwnedWorkflow(db, auth.userId, params.id)
    if (!workflow) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')

    workflow.deleted = true
    workflow.status = 'draft'
    workflow.publishedVersion = null
    workflow.publishedAt = null
    workflow.updatedAt = new Date().toISOString()
    writeMockDb(db)
    return ok<null>(null)
  })
}

function handleGetDraft() {
  return http.get('*/api/v1/workflows/:id/draft', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const workflow = findOwnedWorkflow(db, auth.userId, params.id)
    if (!workflow) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')

    const draft: WorkflowDraft = {
      definition: cloneJson(workflow.draftDefinition),
      revision: workflow.draftRevision,
      updatedAt: workflow.draftUpdatedAt,
    }
    return ok<WorkflowDraft>(draft)
  })
}

function handleSaveDraft() {
  return http.put('*/api/v1/workflows/:id/draft', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const body = await readJsonBody<{ definition?: unknown; revision?: unknown }>(request)
    if (!body) return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求体格式不正确')
    if (typeof body.revision !== 'number' || !Number.isInteger(body.revision) || body.revision < 0) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'revision 必须为非负整数')
    }
    if (!isRecord(body.definition)) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'definition 必须为对象')
    }

    const db = readMockDb()
    const workflow = findOwnedWorkflow(db, auth.userId, params.id)
    if (!workflow) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')

    if (body.revision !== workflow.draftRevision) {
      return fail(
        409,
        ERROR_CODES.REVISION_CONFLICT,
        '草稿修订冲突：草稿已在别处被修改，请刷新后重试',
      )
    }

    const structuralErrors = validateDefinitionStructure(body.definition)
    if (structuralErrors.length > 0) return workflowInvalid(structuralErrors)

    const bytes = new TextEncoder().encode(JSON.stringify(body.definition)).length
    if (bytes > MAX_DEFINITION_BYTES) {
      return workflowInvalid([
        {
          code: 'SIZE_EXCEEDED',
          nodeId: null,
          edgeId: null,
          path: '',
          message: `定义大小超过 ${MAX_DEFINITION_BYTES} 字节`,
        },
      ])
    }

    const now = new Date().toISOString()
    const definition = cloneJson(body.definition) as WorkflowDefinitionJson
    workflow.draftDefinition = definition
    workflow.draftRevision += 1
    workflow.draftUpdatedAt = now
    workflow.updatedAt = now

    const errors = validateWorkflowDefinition(definition, buildValidationContext(db, auth.userId))
    writeMockDb(db)

    const result: SaveDraftResult = {
      revision: workflow.draftRevision,
      updatedAt: now,
      validation: { valid: errors.length === 0, errors },
    }
    return ok<SaveDraftResult>(result)
  })
}

function handleValidateWorkflow() {
  return http.post('*/api/v1/workflows/:id/validate', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const body = await readJsonBody<{ definition?: unknown }>(request)
    if (!body || !isRecord(body.definition)) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'definition 必须为对象')
    }

    const db = readMockDb()
    const workflow = findOwnedWorkflow(db, auth.userId, params.id)
    if (!workflow) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')

    const errors = validateWorkflowDefinition(body.definition, buildValidationContext(db, auth.userId))
    const result: ValidationResult = { valid: errors.length === 0, errors }
    return ok<ValidationResult>(result)
  })
}

function handlePublishWorkflow() {
  return http.post('*/api/v1/workflows/:id/publish', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    // 请求体可省略；省略时按空对象处理
    let changelog = ''
    const text = await request.text()
    if (text.trim().length > 0) {
      try {
        const parsed: unknown = JSON.parse(text)
        if (isRecord(parsed) && parsed.changelog !== undefined) {
          if (typeof parsed.changelog !== 'string' || parsed.changelog.length > 500) {
            return fail(400, ERROR_CODES.VALIDATION_FAILED, 'changelog 不能超过 500 个字符')
          }
          changelog = parsed.changelog
        } else if (!isRecord(parsed)) {
          return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求体格式不正确')
        }
      } catch {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求体格式不正确')
      }
    }

    const db = readMockDb()
    const workflow = findOwnedWorkflow(db, auth.userId, params.id)
    if (!workflow) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')

    const errors = validateWorkflowDefinition(
      workflow.draftDefinition,
      buildValidationContext(db, auth.userId),
    )
    if (errors.length > 0) return workflowInvalid(errors)

    const versions = db.workflowVersions.filter((v) => v.workflowId === workflow.id)
    const nextVersion = versions.reduce((max, v) => Math.max(max, v.version), 0) + 1
    const now = new Date().toISOString()
    const versionRecord: MockWorkflowVersionRecord = {
      id: db.nextId.workflowVersion,
      workflowId: workflow.id,
      userId: auth.userId,
      version: nextVersion,
      changelog,
      definition: cloneJson(workflow.draftDefinition),
      createdBy: auth.userId,
      createdAt: now,
    }
    db.nextId.workflowVersion += 1
    db.workflowVersions.push(versionRecord)
    workflow.status = 'published'
    workflow.publishedVersion = nextVersion
    workflow.publishedAt = now
    workflow.updatedAt = now
    writeMockDb(db)

    const result: PublishResult = {
      version: nextVersion,
      versionId: versionRecord.id,
      publishedAt: now,
    }
    return ok<PublishResult>(result, 201)
  })
}

function handleOfflineWorkflow() {
  return http.post('*/api/v1/workflows/:id/offline', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const workflow = findOwnedWorkflow(db, auth.userId, params.id)
    if (!workflow) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')
    if (workflow.status !== 'published') {
      return fail(409, ERROR_CODES.CONFLICT, '工作流未发布，无法下线')
    }

    workflow.status = 'draft'
    workflow.publishedVersion = null
    workflow.publishedAt = null
    workflow.updatedAt = new Date().toISOString()
    writeMockDb(db)
    return ok<WorkflowDetail>(toWorkflowDetail(workflow))
  })
}

function handleListVersions() {
  return http.get('*/api/v1/workflows/:id/versions', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const workflow = findOwnedWorkflow(db, auth.userId, params.id)
    if (!workflow) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')

    const items = db.workflowVersions
      .filter((v) => v.workflowId === workflow.id)
      .sort((a, b) => b.version - a.version)
      .map(toVersionSummary)
    return ok<WorkflowVersionSummary[]>(items)
  })
}

function handleGetVersion() {
  return http.get('*/api/v1/workflows/:id/versions/:version', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const workflow = findOwnedWorkflow(db, auth.userId, params.id)
    if (!workflow) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')

    const versionNumber = Number(params.version)
    if (!Number.isInteger(versionNumber) || versionNumber < 1) {
      return fail(404, ERROR_CODES.NOT_FOUND, '版本不存在')
    }
    const versionRecord = db.workflowVersions.find(
      (v) => v.workflowId === workflow.id && v.version === versionNumber,
    )
    if (!versionRecord) return fail(404, ERROR_CODES.NOT_FOUND, '版本不存在')

    const detail: WorkflowVersionDetail = {
      ...toVersionSummary(versionRecord),
      definition: cloneJson(versionRecord.definition),
    }
    return ok<WorkflowVersionDetail>(detail)
  })
}

function handleDuplicateWorkflow() {
  return http.post('*/api/v1/workflows/:id/duplicate', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const source = findOwnedWorkflow(db, auth.userId, params.id)
    if (!source) return fail(404, ERROR_CODES.NOT_FOUND, '工作流不存在')

    const now = new Date().toISOString()
    const copyName = `${source.name} 副本`.slice(0, 100)
    const record: MockWorkflowRecord = {
      id: db.nextId.workflow,
      userId: auth.userId,
      name: copyName,
      description: source.description,
      status: 'draft',
      publishedVersion: null,
      publishedAt: null,
      draftRevision: 1,
      draftDefinition: cloneJson(source.draftDefinition),
      draftUpdatedAt: now,
      deleted: false,
      createdAt: now,
      updatedAt: now,
    }
    db.nextId.workflow += 1
    db.workflows.push(record)
    writeMockDb(db)
    return ok<WorkflowDetail>(toWorkflowDetail(record), 201)
  })
}

export const workflowHandlers = [
  handleListWorkflows(),
  handleCreateWorkflow(),
  handleGetWorkflow(),
  handleUpdateWorkflow(),
  handleDeleteWorkflow(),
  handleGetDraft(),
  handleSaveDraft(),
  handleValidateWorkflow(),
  handlePublishWorkflow(),
  handleOfflineWorkflow(),
  handleListVersions(),
  handleGetVersion(),
  handleDuplicateWorkflow(),
]
