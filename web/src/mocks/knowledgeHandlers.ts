/**
 * MSW Mock 知识库 / 文档 / 检索处理器（docs/api/openapi.yaml tags: KnowledgeBases）。
 *
 * - 知识库 CRUD、检索测试、文档上传（multipart）/ 粘贴文本 / 详情 / 删除 / 重新处理；
 * - 文档处理流水线按时间模拟：pending → processing → ready / failed（约 1.8 秒到达终态）；
 * - 文档名称或文件名包含 "fail" 时模拟处理失败（errorMessage 非空）；
 * - 数据持久化到 localStorage（MockDb），按用户隔离。
 */
import { http } from 'msw'

import {
  DOCUMENT_STATUSES,
  ERROR_CODES,
  type Chunk,
  type Document,
  type DocumentStatus,
  type KnowledgeBase,
  type SearchResult,
} from '@/api/types'

import {
  readMockDb,
  writeMockDb,
  type MockDb,
  type MockDocumentRecord,
  type MockKnowledgeBaseRecord,
} from './db'
import { fail, ok, readJsonBody, requireAuth, simulateLatency } from './utils'

const MAX_UPLOAD_BYTES = 20 * 1024 * 1024
const PROCESSING_AT_MS = 900
const READY_AT_MS = 1800
const MAX_STORED_CONTENT = 2_000_000
const MAX_MOCK_CHUNKS = 200

function parsePagination(url: URL): { page: number; pageSize: number } | null {
  const pageRaw = url.searchParams.get('page')
  const pageSizeRaw = url.searchParams.get('pageSize')
  const page = pageRaw === null ? 1 : Number(pageRaw)
  const pageSize = pageSizeRaw === null ? 20 : Number(pageSizeRaw)
  if (!Number.isInteger(page) || page < 1) return null
  if (!Number.isInteger(pageSize) || pageSize < 1 || pageSize > 100) return null
  return { page, pageSize }
}

function findOwnedKb(
  db: MockDb,
  userId: number,
  rawId: string | readonly string[] | undefined,
): MockKnowledgeBaseRecord | null {
  const id = Number(rawId)
  if (!Number.isInteger(id) || id <= 0) return null
  return db.knowledgeBases.find((kb) => kb.id === id && kb.userId === userId) ?? null
}

function findOwnedDocument(
  db: MockDb,
  userId: number,
  rawId: string | readonly string[] | undefined,
): MockDocumentRecord | null {
  const id = Number(rawId)
  if (!Number.isInteger(id) || id <= 0) return null
  return db.documents.find((doc) => doc.id === id && doc.userId === userId) ?? null
}

function countChunks(content: string, chunkSize: number): number {
  if (content.length === 0) return 0
  return Math.min(MAX_MOCK_CHUNKS, Math.max(1, Math.ceil(content.length / Math.max(1, chunkSize))))
}

/** 按时间推进单个文档的处理状态（pending → processing → ready / failed）。 */
function advanceDocument(doc: MockDocumentRecord, kb: MockKnowledgeBaseRecord): void {
  if (doc.status === 'ready' || doc.status === 'failed') return
  const elapsed = Date.now() - doc.processingStartedAt
  if (elapsed >= READY_AT_MS) {
    const text = `${doc.name} ${doc.fileName}`.toLowerCase()
    if (text.includes('fail')) {
      doc.status = 'failed'
      doc.errorMessage = '文档解析失败：文件内容无法识别或为空（Mock 失败样例）'
      doc.chunkCount = 0
    } else {
      doc.status = 'ready'
      doc.errorMessage = ''
      doc.chunkCount = countChunks(doc.content, kb.chunkSize)
    }
    doc.updatedAt = new Date(doc.processingStartedAt + READY_AT_MS).toISOString()
  } else if (elapsed >= PROCESSING_AT_MS) {
    if (doc.status !== 'processing') {
      doc.status = 'processing'
      doc.updatedAt = new Date(doc.processingStartedAt + PROCESSING_AT_MS).toISOString()
    }
  }
}

function advanceKbDocuments(db: MockDb, kb: MockKnowledgeBaseRecord): void {
  for (const doc of db.documents) {
    if (doc.kbId === kb.id) advanceDocument(doc, kb)
  }
}

function toDocument(doc: MockDocumentRecord): Document {
  return {
    id: doc.id,
    kbId: doc.kbId,
    name: doc.name,
    sourceType: doc.sourceType,
    fileName: doc.fileName,
    fileSize: doc.fileSize,
    mimeType: doc.mimeType,
    status: doc.status,
    chunkCount: doc.chunkCount,
    errorMessage: doc.errorMessage,
    createdAt: doc.createdAt,
    updatedAt: doc.updatedAt,
  }
}

function toKnowledgeBase(db: MockDb, kb: MockKnowledgeBaseRecord): KnowledgeBase {
  const docs = db.documents.filter((doc) => doc.kbId === kb.id)
  const model = db.modelConfigs.find((config) => config.id === kb.embeddingModelId)
  const chunkCount = docs.reduce((sum, doc) => sum + (doc.status === 'ready' ? doc.chunkCount : 0), 0)
  return {
    id: kb.id,
    name: kb.name,
    description: kb.description,
    embeddingModelId: kb.embeddingModelId,
    embeddingModelName: model?.name ?? '（模型配置已删除）',
    dimensions: model?.dimensions ?? 0,
    chunkSize: kb.chunkSize,
    chunkOverlap: kb.chunkOverlap,
    documentCount: docs.length,
    chunkCount,
    createdAt: kb.createdAt,
    updatedAt: kb.updatedAt,
  }
}

// ---------------------------------------------------------------------------
// 知识库 CRUD
// ---------------------------------------------------------------------------

function handleListKnowledgeBases() {
  return http.get('*/api/v1/knowledge-bases', async ({ request }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const mine = db.knowledgeBases
      .filter((kb) => kb.userId === auth.userId)
      .sort((a, b) => b.createdAt.localeCompare(a.createdAt) || b.id - a.id)
    for (const kb of mine) advanceKbDocuments(db, kb)
    writeMockDb(db)
    return ok<KnowledgeBase[]>(mine.map((kb) => toKnowledgeBase(db, kb)))
  })
}

function handleCreateKnowledgeBase() {
  return http.post('*/api/v1/knowledge-bases', async ({ request }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const body = await readJsonBody<{
      name?: unknown
      description?: unknown
      embeddingModelId?: unknown
      chunkSize?: unknown
      chunkOverlap?: unknown
    }>(request)
    if (!body) return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求体格式不正确')

    const name = typeof body.name === 'string' ? body.name.trim() : ''
    if (!name || name.length > 100) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '名称需为 1～100 个字符')
    }
    const description = body.description ?? ''
    if (typeof description !== 'string' || description.length > 500) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '描述不能超过 500 个字符')
    }
    if (
      typeof body.embeddingModelId !== 'number' ||
      !Number.isInteger(body.embeddingModelId) ||
      body.embeddingModelId <= 0
    ) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '请选择 embedding 类型的向量模型配置')
    }
    const chunkSize = body.chunkSize === undefined || body.chunkSize === null ? 500 : body.chunkSize
    if (typeof chunkSize !== 'number' || !Number.isInteger(chunkSize) || chunkSize < 100 || chunkSize > 2000) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'chunkSize 需为 100～2000 的整数')
    }
    const chunkOverlap =
      body.chunkOverlap === undefined || body.chunkOverlap === null ? 80 : body.chunkOverlap
    if (
      typeof chunkOverlap !== 'number' ||
      !Number.isInteger(chunkOverlap) ||
      chunkOverlap < 0 ||
      chunkOverlap > Math.floor(chunkSize / 2)
    ) {
      return fail(
        400,
        ERROR_CODES.VALIDATION_FAILED,
        `chunkOverlap 需为 0～${Math.floor(chunkSize / 2)} 的整数`,
      )
    }

    const db = readMockDb()
    const model = db.modelConfigs.find(
      (config) =>
        config.id === body.embeddingModelId &&
        config.userId === auth.userId &&
        config.kind === 'embedding',
    )
    if (!model) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'embeddingModelId 必须是当前用户的向量模型配置')
    }
    if (db.knowledgeBases.some((kb) => kb.userId === auth.userId && kb.name === name)) {
      return fail(409, ERROR_CODES.CONFLICT, '知识库名称已存在')
    }

    const now = new Date().toISOString()
    const record: MockKnowledgeBaseRecord = {
      id: db.nextId.knowledgeBase,
      userId: auth.userId,
      name,
      description,
      embeddingModelId: model.id,
      chunkSize,
      chunkOverlap,
      createdAt: now,
      updatedAt: now,
    }
    db.nextId.knowledgeBase += 1
    db.knowledgeBases.push(record)
    writeMockDb(db)
    return ok<KnowledgeBase>(toKnowledgeBase(db, record), 201)
  })
}

function handleGetKnowledgeBase() {
  return http.get('*/api/v1/knowledge-bases/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const kb = findOwnedKb(db, auth.userId, params.id)
    if (!kb) return fail(404, ERROR_CODES.NOT_FOUND, '知识库不存在')
    advanceKbDocuments(db, kb)
    writeMockDb(db)
    return ok<KnowledgeBase>(toKnowledgeBase(db, kb))
  })
}

function handleUpdateKnowledgeBase() {
  return http.patch('*/api/v1/knowledge-bases/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const body = await readJsonBody<{ name?: unknown; description?: unknown }>(request)
    if (!body) return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求体格式不正确')

    const db = readMockDb()
    const kb = findOwnedKb(db, auth.userId, params.id)
    if (!kb) return fail(404, ERROR_CODES.NOT_FOUND, '知识库不存在')

    if (body.name !== undefined) {
      const name = typeof body.name === 'string' ? body.name.trim() : ''
      if (!name || name.length > 100) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, '名称需为 1～100 个字符')
      }
      if (db.knowledgeBases.some((other) => other.userId === auth.userId && other.id !== kb.id && other.name === name)) {
        return fail(409, ERROR_CODES.CONFLICT, '知识库名称已存在')
      }
      kb.name = name
    }
    if (body.description !== undefined) {
      if (typeof body.description !== 'string' || body.description.length > 500) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, '描述不能超过 500 个字符')
      }
      kb.description = body.description
    }
    kb.updatedAt = new Date().toISOString()
    advanceKbDocuments(db, kb)
    writeMockDb(db)
    return ok<KnowledgeBase>(toKnowledgeBase(db, kb))
  })
}

function handleDeleteKnowledgeBase() {
  return http.delete('*/api/v1/knowledge-bases/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const kb = findOwnedKb(db, auth.userId, params.id)
    if (!kb) return fail(404, ERROR_CODES.NOT_FOUND, '知识库不存在')

    db.knowledgeBases = db.knowledgeBases.filter((item) => item.id !== kb.id)
    db.documents = db.documents.filter((doc) => doc.kbId !== kb.id)
    writeMockDb(db)
    return ok<null>(null)
  })
}

// ---------------------------------------------------------------------------
// 检索测试（Mock：基于文档文本的简单字符重合评分）
// ---------------------------------------------------------------------------

function splitChunks(content: string, chunkSize: number): string[] {
  if (content.length === 0) return []
  const size = Math.max(1, chunkSize)
  const chunks: string[] = []
  for (let offset = 0, index = 0; offset < content.length && index < MAX_MOCK_CHUNKS; offset += size, index += 1) {
    chunks.push(content.slice(offset, offset + size))
  }
  return chunks
}

function scoreChunk(query: string, content: string): number {
  const normalizedQuery = query.toLowerCase().trim()
  if (!normalizedQuery) return 0
  const characters = [...new Set(normalizedQuery.replace(/\s+/g, '').split(''))].filter(Boolean)
  if (characters.length === 0) return 0
  const haystack = content.toLowerCase()
  let matched = 0
  for (const character of characters) {
    if (haystack.includes(character)) matched += 1
  }
  if (matched === 0) return 0
  const ratio = matched / characters.length
  const exactBonus = haystack.includes(normalizedQuery) ? 0.15 : 0
  return Math.min(0.99, Number((0.35 + ratio * 0.5 + exactBonus).toFixed(4)))
}

function handleSearchKnowledgeBase() {
  return http.post('*/api/v1/knowledge-bases/:id/search', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const body = await readJsonBody<{ query?: unknown; topK?: unknown; scoreThreshold?: unknown }>(request)
    if (!body) return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求体格式不正确')
    const query = typeof body.query === 'string' ? body.query.trim() : ''
    if (!query || query.length > 1000) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'query 需为 1～1000 个字符')
    }
    const topK = body.topK === undefined || body.topK === null ? 4 : body.topK
    if (typeof topK !== 'number' || !Number.isInteger(topK) || topK < 1 || topK > 10) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'topK 需为 1～10 的整数')
    }
    const scoreThreshold =
      body.scoreThreshold === undefined || body.scoreThreshold === null ? 0 : body.scoreThreshold
    if (typeof scoreThreshold !== 'number' || scoreThreshold < 0 || scoreThreshold > 1) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'scoreThreshold 需为 0～1')
    }

    const db = readMockDb()
    const kb = findOwnedKb(db, auth.userId, params.id)
    if (!kb) return fail(404, ERROR_CODES.NOT_FOUND, '知识库不存在')

    advanceKbDocuments(db, kb)
    writeMockDb(db)

    const readyDocs = db.documents.filter((doc) => doc.kbId === kb.id && doc.status === 'ready')
    const chunks: Chunk[] = []
    for (const doc of readyDocs) {
      const parts = splitChunks(doc.content, kb.chunkSize)
      parts.forEach((content, chunkIndex) => {
        const score = scoreChunk(query, content)
        if (score <= 0 || score < scoreThreshold) return
        chunks.push({
          chunkId: doc.id * 1000 + chunkIndex,
          documentId: doc.id,
          documentName: doc.name,
          chunkIndex,
          content,
          score,
        })
      })
    }
    chunks.sort((a, b) => b.score - a.score || a.documentId - b.documentId || a.chunkIndex - b.chunkIndex)
    const top = chunks.slice(0, topK)
    const result: SearchResult = {
      chunks: top,
      latencyMs: 60 + top.length * 7,
    }
    return ok<SearchResult>(result)
  })
}

// ---------------------------------------------------------------------------
// 文档
// ---------------------------------------------------------------------------

function handleListDocuments() {
  return http.get('*/api/v1/knowledge-bases/:id/documents', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const url = new URL(request.url)
    const paging = parsePagination(url)
    if (!paging) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '分页参数不合法：page 从 1 开始，pageSize 为 1～100')
    }
    const statusParam = url.searchParams.get('status')
    if (statusParam !== null && !(DOCUMENT_STATUSES as readonly string[]).includes(statusParam)) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'status 取值不合法')
    }

    const db = readMockDb()
    const kb = findOwnedKb(db, auth.userId, params.id)
    if (!kb) return fail(404, ERROR_CODES.NOT_FOUND, '知识库不存在')

    advanceKbDocuments(db, kb)
    writeMockDb(db)

    const filtered = db.documents
      .filter((doc) => doc.kbId === kb.id && doc.userId === auth.userId)
      .filter((doc) => (statusParam ? doc.status === (statusParam as DocumentStatus) : true))
      .sort((a, b) => b.createdAt.localeCompare(a.createdAt) || b.id - a.id)

    const start = (paging.page - 1) * paging.pageSize
    const items = filtered.slice(start, start + paging.pageSize).map(toDocument)
    return ok({ items, total: filtered.length, page: paging.page, pageSize: paging.pageSize })
  })
}

function mimeTypeFor(fileName: string, fallback: string): string {
  if (fallback) return fallback
  const lower = fileName.toLowerCase()
  if (lower.endsWith('.md')) return 'text/markdown'
  if (lower.endsWith('.pdf')) return 'application/pdf'
  return 'text/plain'
}

function handleUploadDocument() {
  return http.post('*/api/v1/knowledge-bases/:id/documents', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const kb = findOwnedKb(db, auth.userId, params.id)
    if (!kb) return fail(404, ERROR_CODES.NOT_FOUND, '知识库不存在')

    let form: FormData
    try {
      form = await request.formData()
    } catch {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求体必须为 multipart/form-data')
    }

    const fileValue = form.get('file')
    if (!(fileValue instanceof File)) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '缺少上传文件 file')
    }
    const fileName = fileValue.name || 'document'
    if (!/\.(txt|md|pdf)$/i.test(fileName)) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '仅支持 .txt / .md / .pdf 文件')
    }
    if (fileValue.size > MAX_UPLOAD_BYTES) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '文件大小不能超过 20MB')
    }
    if (fileValue.size <= 0) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '文件内容为空')
    }

    const nameValue = form.get('name')
    let name: string
    if (typeof nameValue === 'string' && nameValue.trim() !== '') {
      name = nameValue.trim()
      if (name.length > 255) {
        return fail(400, ERROR_CODES.VALIDATION_FAILED, '文档名称不能超过 255 个字符')
      }
    } else {
      const dot = fileName.lastIndexOf('.')
      name = (dot > 0 ? fileName.slice(0, dot) : fileName).slice(0, 255) || fileName
    }

    let content = ''
    try {
      content = (await fileValue.text()).slice(0, MAX_STORED_CONTENT)
    } catch {
      content = ''
    }

    const now = new Date()
    const nowIso = now.toISOString()
    const record: MockDocumentRecord = {
      id: db.nextId.document,
      kbId: kb.id,
      userId: auth.userId,
      name,
      sourceType: 'file',
      fileName,
      fileSize: fileValue.size,
      mimeType: mimeTypeFor(fileName, fileValue.type),
      status: 'pending',
      chunkCount: 0,
      errorMessage: '',
      createdAt: nowIso,
      updatedAt: nowIso,
      content,
      processingStartedAt: now.getTime(),
    }
    db.nextId.document += 1
    db.documents.push(record)
    kb.updatedAt = nowIso
    writeMockDb(db)
    return ok<Document>(toDocument(record), 201)
  })
}

function handleCreateTextDocument() {
  return http.post('*/api/v1/knowledge-bases/:id/documents/text', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const body = await readJsonBody<{ name?: unknown; content?: unknown }>(request)
    if (!body) return fail(400, ERROR_CODES.VALIDATION_FAILED, '请求体格式不正确')
    const name = typeof body.name === 'string' ? body.name.trim() : ''
    if (!name || name.length > 255) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, '名称需为 1～255 个字符')
    }
    const content = typeof body.content === 'string' ? body.content : ''
    if (content.length < 1 || content.length > 1_000_000) {
      return fail(400, ERROR_CODES.VALIDATION_FAILED, 'content 需为 1～1,000,000 个字符')
    }

    const db = readMockDb()
    const kb = findOwnedKb(db, auth.userId, params.id)
    if (!kb) return fail(404, ERROR_CODES.NOT_FOUND, '知识库不存在')

    const now = new Date()
    const nowIso = now.toISOString()
    const record: MockDocumentRecord = {
      id: db.nextId.document,
      kbId: kb.id,
      userId: auth.userId,
      name,
      sourceType: 'text',
      fileName: '',
      fileSize: new TextEncoder().encode(content).length,
      mimeType: 'text/plain',
      status: 'pending',
      chunkCount: 0,
      errorMessage: '',
      createdAt: nowIso,
      updatedAt: nowIso,
      content: content.slice(0, MAX_STORED_CONTENT),
      processingStartedAt: now.getTime(),
    }
    db.nextId.document += 1
    db.documents.push(record)
    kb.updatedAt = nowIso
    writeMockDb(db)
    return ok<Document>(toDocument(record), 201)
  })
}

function handleGetDocument() {
  return http.get('*/api/v1/documents/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const doc = findOwnedDocument(db, auth.userId, params.id)
    if (!doc) return fail(404, ERROR_CODES.NOT_FOUND, '文档不存在')
    const kb = db.knowledgeBases.find((item) => item.id === doc.kbId)
    if (kb) advanceDocument(doc, kb)
    writeMockDb(db)
    return ok<Document>(toDocument(doc))
  })
}

function handleDeleteDocument() {
  return http.delete('*/api/v1/documents/:id', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const doc = findOwnedDocument(db, auth.userId, params.id)
    if (!doc) return fail(404, ERROR_CODES.NOT_FOUND, '文档不存在')
    db.documents = db.documents.filter((item) => item.id !== doc.id)
    writeMockDb(db)
    return ok<null>(null)
  })
}

function handleReprocessDocument() {
  return http.post('*/api/v1/documents/:id/reprocess', async ({ request, params }) => {
    await simulateLatency()
    const auth = requireAuth(request)
    if (!auth.ok) return auth.response

    const db = readMockDb()
    const doc = findOwnedDocument(db, auth.userId, params.id)
    if (!doc) return fail(404, ERROR_CODES.NOT_FOUND, '文档不存在')
    const kb = db.knowledgeBases.find((item) => item.id === doc.kbId)
    if (kb) advanceDocument(doc, kb)
    if (doc.status !== 'failed') {
      writeMockDb(db)
      return fail(409, ERROR_CODES.CONFLICT, '仅处理失败的文档可以重新处理')
    }
    const now = new Date()
    doc.status = 'pending'
    doc.errorMessage = ''
    doc.chunkCount = 0
    doc.processingStartedAt = now.getTime()
    doc.updatedAt = now.toISOString()
    writeMockDb(db)
    return ok<Document>(toDocument(doc), 202)
  })
}

export const knowledgeHandlers = [
  handleListKnowledgeBases(),
  handleCreateKnowledgeBase(),
  handleGetKnowledgeBase(),
  handleUpdateKnowledgeBase(),
  handleDeleteKnowledgeBase(),
  handleSearchKnowledgeBase(),
  handleListDocuments(),
  handleUploadDocument(),
  handleCreateTextDocument(),
  handleGetDocument(),
  handleDeleteDocument(),
  handleReprocessDocument(),
]
