import {
  ArrowLeft,
  CircleAlert,
  FileText,
  Loader2,
  Pencil,
  RefreshCw,
  RotateCw,
  Search,
  Trash2,
  Upload,
} from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { Link, useParams } from 'react-router-dom'
import { toast } from 'sonner'

import {
  DOCUMENT_STATUSES,
  documentsApi,
  getErrorMessage,
  isRequestCanceled,
  knowledgeBasesApi,
  type Document,
  type DocumentPage,
  type DocumentStatus,
  type KnowledgeBase,
  type SearchResult,
} from '@/api'
import { ConfirmDialog } from '@/components/common/ConfirmDialog'
import { EmptyState } from '@/components/common/EmptyState'
import { Pagination } from '@/components/common/Pagination'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { Field, NumberInput, getNumberHint } from '@/features/workflow/editor/forms/common'
import { formatDateTime } from '@/lib/format'
import { cn } from '@/lib/utils'

import { DocumentTextDialog } from './DocumentTextDialog'
import { DocumentUploadDialog } from './DocumentUploadDialog'
import { KnowledgeBaseFormDialog } from './KnowledgeBaseFormDialog'
import { DOCUMENT_SOURCE_LABEL, DOCUMENT_STATUS_LABEL, DocumentStatusBadge } from './status'
import { useDocumentPolling } from './useDocumentPolling'
import { humanFileSize, isDocumentTerminal } from './utils'

const PAGE_SIZE = 20

function DocumentsSkeleton() {
  return (
    <div className="space-y-2 p-4">
      {[0, 1, 2].map((row) => (
        <div key={row} className="flex items-center gap-4">
          <div className="h-4 w-40 animate-pulse rounded bg-muted" />
          <div className="h-4 w-20 animate-pulse rounded bg-muted" />
          <div className="ml-auto h-4 w-24 animate-pulse rounded bg-muted" />
        </div>
      ))}
    </div>
  )
}

/** 知识库详情页（/knowledge/:id）：基本信息、文档管理（上传/粘贴/轮询/重处理/删除）、检索测试。 */
export function KnowledgeDetailPage() {
  const { id: idParam } = useParams()
  const kbId = Number(idParam)
  const validId = Number.isInteger(kbId) && kbId > 0

  // ---------- 知识库信息 ----------
  const [kb, setKb] = useState<KnowledgeBase | null>(null)
  const [kbLoading, setKbLoading] = useState(validId)
  const [kbError, setKbError] = useState<string | null>(null)
  const [kbTick, setKbTick] = useState(0)
  const [editOpen, setEditOpen] = useState(false)

  useEffect(() => {
    if (!validId) {
      setKbError('知识库不存在')
      setKbLoading(false)
      return
    }
    const controller = new AbortController()
    setKbLoading(true)
    setKbError(null)
    knowledgeBasesApi
      .get(kbId, controller.signal)
      .then((result) => {
        if (!controller.signal.aborted) setKb(result)
      })
      .catch((loadError) => {
        if (isRequestCanceled(loadError) || controller.signal.aborted) return
        setKb(null)
        setKbError(getErrorMessage(loadError, '加载知识库失败'))
      })
      .finally(() => {
        if (!controller.signal.aborted) setKbLoading(false)
      })
    return () => controller.abort()
  }, [kbId, kbTick, validId])

  const refreshKb = useCallback(() => setKbTick((tick) => tick + 1), [])

  // ---------- 文档列表 ----------
  const [statusFilter, setStatusFilter] = useState<'' | DocumentStatus>('')
  const [page, setPage] = useState(1)
  const [docs, setDocs] = useState<DocumentPage | null>(null)
  const [docsLoading, setDocsLoading] = useState(true)
  const [docsError, setDocsError] = useState<string | null>(null)
  const [docsTick, setDocsTick] = useState(0)

  const reloadDocs = useCallback(() => setDocsTick((tick) => tick + 1), [])

  useEffect(() => {
    if (!validId) return
    const controller = new AbortController()
    setDocsLoading(true)
    setDocsError(null)
    knowledgeBasesApi
      .listDocuments(
        kbId,
        { status: statusFilter || undefined, page, pageSize: PAGE_SIZE },
        controller.signal,
      )
      .then((result) => {
        if (controller.signal.aborted) return
        setDocs(result)
        const totalPages = Math.max(1, Math.ceil(result.total / result.pageSize))
        if (result.page > totalPages) setPage(totalPages)
      })
      .catch((loadError) => {
        if (isRequestCanceled(loadError) || controller.signal.aborted) return
        setDocs(null)
        setDocsError(getErrorMessage(loadError, '加载文档列表失败'))
      })
      .finally(() => {
        if (!controller.signal.aborted) setDocsLoading(false)
      })
    return () => controller.abort()
  }, [docsTick, kbId, page, statusFilter, validId])

  // ---------- 上传 / 粘贴文本 / 重处理 / 删除 对话框 ----------
  const [uploadOpen, setUploadOpen] = useState(false)
  const [textOpen, setTextOpen] = useState(false)
  const [reprocessingId, setReprocessingId] = useState<number | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<Document | null>(null)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState<string | null>(null)

  // 记录已经进入终态并刷新过统计的文档，避免重复刷新知识库
  const finalizedDocIdsRef = useRef<Set<number>>(new Set())

  const patchDocument = useCallback((doc: Document) => {
    setDocs((prev) =>
      prev
        ? {
            ...prev,
            items: prev.items.map((item) => (item.id === doc.id ? doc : item)),
          }
        : prev,
    )
  }, [])

  const handlePolledDocument = useCallback(
    (doc: Document) => {
      patchDocument(doc)
      if (isDocumentTerminal(doc.status) && !finalizedDocIdsRef.current.has(doc.id)) {
        finalizedDocIdsRef.current.add(doc.id)
        refreshKb()
        if (doc.status === 'failed' && doc.errorMessage) {
          toast.error(`文档「${doc.name}」处理失败：${doc.errorMessage}`)
        }
      }
    },
    [patchDocument, refreshKb],
  )

  const handlePollTimeout = useCallback(
    (documentId: number) => {
      toast.warning(`文档 #${documentId} 处理时间较长，已停止自动轮询，可稍后刷新列表查看状态`)
      reloadDocs()
    },
    [reloadDocs],
  )

  const pollIds = useMemo(
    () =>
      (docs?.items ?? [])
        .filter((doc) => !isDocumentTerminal(doc.status))
        .map((doc) => doc.id),
    [docs],
  )
  useDocumentPolling(pollIds, {
    onDocument: handlePolledDocument,
    onTimeout: handlePollTimeout,
  })

  const refreshAfterCreate = useCallback(() => {
    // 新建文档回到「全部状态」第 1 页并刷新
    setStatusFilter('')
    if (page !== 1) setPage(1)
    else reloadDocs()
    refreshKb()
  }, [page, refreshKb, reloadDocs])

  const handleUploaded = (doc: Document) => {
    setUploadOpen(false)
    toast.success(`已上传文档「${doc.name}」，正在后台处理`)
    refreshAfterCreate()
  }

  const handleTextCreated = (doc: Document) => {
    setTextOpen(false)
    toast.success(`已创建文档「${doc.name}」，正在后台处理`)
    refreshAfterCreate()
  }

  const handleReprocess = async (doc: Document) => {
    if (reprocessingId !== null) return
    setReprocessingId(doc.id)
    try {
      const updated = await documentsApi.reprocess(doc.id)
      finalizedDocIdsRef.current.delete(doc.id)
      patchDocument(updated)
      toast.success(`已重新提交处理「${doc.name}」`)
    } catch (reprocessError) {
      toast.error(getErrorMessage(reprocessError, '重新处理失败'))
    } finally {
      setReprocessingId(null)
    }
  }

  const handleConfirmDeleteDoc = async () => {
    if (!deleteTarget || deleting) return
    setDeleting(true)
    setDeleteError(null)
    try {
      await documentsApi.remove(deleteTarget.id)
      toast.success(`已删除文档「${deleteTarget.name}」`)
      finalizedDocIdsRef.current.delete(deleteTarget.id)
      setDeleteTarget(null)
      if (docs && docs.items.length === 1 && page > 1) {
        setPage(page - 1)
      } else {
        reloadDocs()
      }
      refreshKb()
    } catch (removeError) {
      setDeleteError(getErrorMessage(removeError, '删除文档失败，请稍后重试'))
    } finally {
      setDeleting(false)
    }
  }

  // ---------- 检索测试 ----------
  const [query, setQuery] = useState('')
  const [topK, setTopK] = useState<number | undefined>(4)
  const [scoreThreshold, setScoreThreshold] = useState<number | undefined>(0)
  const [searching, setSearching] = useState(false)
  const [searchError, setSearchError] = useState<string | null>(null)
  const [searchQueryError, setSearchQueryError] = useState<string | null>(null)
  const [searchResult, setSearchResult] = useState<SearchResult | null>(null)

  const handleSearch = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (searching) return
    setSearchError(null)
    const trimmedQuery = query.trim()
    if (!trimmedQuery) {
      setSearchQueryError('请输入检索内容')
      return
    }
    if (trimmedQuery.length > 1000) {
      setSearchQueryError('检索内容不能超过 1000 个字符')
      return
    }
    setSearchQueryError(null)
    setSearching(true)
    setSearchResult(null)
    try {
      const result = await knowledgeBasesApi.search(kbId, {
        query: trimmedQuery,
        topK: topK ?? 4,
        scoreThreshold: scoreThreshold ?? 0,
      })
      setSearchResult(result)
    } catch (error) {
      setSearchError(getErrorMessage(error, '检索失败，请稍后重试'))
    } finally {
      setSearching(false)
    }
  }

  // ---------- 渲染 ----------
  if (!validId) {
    return (
      <div className="flex flex-col items-center gap-3 py-20 text-center">
        <CircleAlert className="h-6 w-6 text-destructive" />
        <p className="text-sm text-muted-foreground">知识库不存在</p>
        <Button asChild variant="outline">
          <Link to="/knowledge">返回知识库列表</Link>
        </Button>
      </div>
    )
  }

  if (kbLoading && !kb) {
    return (
      <div className="flex flex-col items-center gap-3 py-20 text-muted-foreground">
        <Loader2 className="h-6 w-6 animate-spin text-primary" />
        <p className="text-sm">正在加载知识库…</p>
      </div>
    )
  }

  if (kbError || !kb) {
    return (
      <div className="flex flex-col items-center gap-3 py-20 text-center">
        <CircleAlert className="h-6 w-6 text-destructive" />
        <div>
          <p className="text-sm font-medium">无法打开知识库</p>
          <p className="mt-1 text-sm text-muted-foreground">{kbError ?? '知识库不存在'}</p>
        </div>
        <div className="flex items-center gap-2">
          <Button asChild variant="outline">
            <Link to="/knowledge">
              <ArrowLeft />
              返回知识库列表
            </Link>
          </Button>
          <Button type="button" onClick={refreshKb}>
            重试
          </Button>
        </div>
      </div>
    )
  }

  const showDocsEmpty = docs !== null && docs.items.length === 0 && !docsError

  return (
    <div>
      <div className="mb-3">
        <Button asChild variant="ghost" size="sm" className="-ml-2">
          <Link to="/knowledge" data-testid="kb-detail-back">
            <ArrowLeft />
            返回知识库列表
          </Link>
        </Button>
      </div>

      {/* 基本信息 */}
      <section className="mb-5 rounded-lg border bg-card p-4" aria-label="知识库信息">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-xl font-semibold tracking-tight">{kb.name}</h1>
              <Badge variant="outline">
                {kb.embeddingModelName} · {kb.dimensions} 维
              </Badge>
            </div>
            {kb.description ? (
              <p className="mt-1 text-sm text-muted-foreground">{kb.description}</p>
            ) : null}
            <div className="mt-3 flex flex-wrap items-center gap-x-5 gap-y-1 text-xs text-muted-foreground">
              <span>
                切分：chunkSize {kb.chunkSize} / chunkOverlap {kb.chunkOverlap}
              </span>
              <span data-testid="kb-document-count">文档 {kb.documentCount}</span>
              <span data-testid="kb-chunk-count">分片 {kb.chunkCount}</span>
              <span>更新时间 {formatDateTime(kb.updatedAt)}</span>
            </div>
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => setEditOpen(true)}
            data-testid="kb-detail-edit"
          >
            <Pencil />
            编辑知识库
          </Button>
        </div>
      </section>

      <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_minmax(0,420px)]">
        {/* 文档区 */}
        <section className="min-w-0 rounded-lg border bg-card" aria-label="文档">
          <header className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-3">
            <div className="flex items-center gap-2">
              <h2 className="text-sm font-medium">文档</h2>
              {docs ? <span className="text-xs text-muted-foreground">共 {docs.total} 个</span> : null}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <div className="w-36">
                <Select
                  aria-label="按处理状态筛选文档"
                  data-testid="document-status-filter"
                  value={statusFilter}
                  onChange={(event) => {
                    setStatusFilter(event.target.value as '' | DocumentStatus)
                    setPage(1)
                  }}
                  className="h-8 text-xs"
                >
                  <option value="">全部状态</option>
                  {DOCUMENT_STATUSES.map((status) => (
                    <option key={status} value={status}>
                      {DOCUMENT_STATUS_LABEL[status]}
                    </option>
                  ))}
                </Select>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={reloadDocs}
                disabled={docsLoading}
                title="刷新文档列表"
              >
                <RefreshCw className={cn('h-3.5 w-3.5', docsLoading && 'animate-spin')} />
                刷新
              </Button>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => setTextOpen(true)}
                data-testid="open-text-document"
              >
                <FileText />
                粘贴文本
              </Button>
              <Button
                type="button"
                size="sm"
                onClick={() => setUploadOpen(true)}
                data-testid="open-upload-document"
              >
                <Upload />
                上传文件
              </Button>
            </div>
          </header>

          {docsError ? (
            <div
              role="alert"
              className="m-4 flex flex-col items-center gap-2 rounded-md border border-destructive/30 bg-destructive/5 px-4 py-8 text-center"
            >
              <CircleAlert className="h-5 w-5 text-destructive" />
              <p className="text-sm text-muted-foreground">{docsError}</p>
              <Button type="button" variant="outline" size="sm" onClick={reloadDocs}>
                重试
              </Button>
            </div>
          ) : docsLoading && docs === null ? (
            <DocumentsSkeleton />
          ) : showDocsEmpty ? (
            statusFilter ? (
              <EmptyState
                className="m-4 border-0"
                icon={Search}
                title="没有符合条件的文档"
                description="切换状态筛选，或上传新文档。"
              />
            ) : (
              <EmptyState
                className="m-4 border-0"
                icon={FileText}
                title="还没有文档"
                description="上传 .txt / .md / .pdf 文件或粘贴文本；处理后即可用于检索测试和工作流中的知识库检索节点。"
                action={
                  <Button type="button" onClick={() => setUploadOpen(true)}>
                    <Upload />
                    上传文件
                  </Button>
                }
              />
            )
          ) : docs ? (
            <>
              <div className={cn('overflow-x-auto', docsLoading && 'opacity-60')}>
                <table className="w-full min-w-[680px] text-sm">
                  <thead>
                    <tr className="border-b bg-muted/40 text-left text-xs text-muted-foreground">
                      <th className="px-4 py-2.5 font-medium">名称</th>
                      <th className="px-4 py-2.5 font-medium">状态</th>
                      <th className="px-4 py-2.5 font-medium">分片数</th>
                      <th className="px-4 py-2.5 font-medium">大小</th>
                      <th className="px-4 py-2.5 font-medium">创建时间</th>
                      <th className="px-4 py-2.5 text-right font-medium">操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {docs.items.map((doc) => {
                      const polling = !isDocumentTerminal(doc.status)
                      return (
                        <tr
                          key={doc.id}
                          className="border-b last:border-b-0 hover:bg-muted/20"
                          data-testid={`document-row-${doc.id}`}
                          data-status={doc.status}
                        >
                          <td className="max-w-[260px] px-4 py-3 align-top">
                            <p className="truncate font-medium" title={doc.name}>
                              {doc.name}
                            </p>
                            <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                              <Badge variant="outline" className="!px-1.5 !py-0 !text-[10px]">
                                {DOCUMENT_SOURCE_LABEL[doc.sourceType]}
                              </Badge>
                              {doc.sourceType === 'file' && doc.fileName ? (
                                <span className="truncate" title={doc.fileName}>
                                  {doc.fileName}
                                </span>
                              ) : null}
                              <span className="font-mono">#{doc.id}</span>
                            </div>
                          </td>
                          <td className="max-w-[240px] px-4 py-3 align-top">
                            <div className="flex items-center gap-2">
                              <DocumentStatusBadge status={doc.status} />
                              {polling ? (
                                <span className="text-[11px] text-muted-foreground">自动刷新中</span>
                              ) : null}
                            </div>
                            {doc.status === 'failed' && doc.errorMessage ? (
                              <p
                                className="mt-1 break-words text-xs text-destructive"
                                title={doc.errorMessage}
                                data-testid={`document-error-${doc.id}`}
                              >
                                {doc.errorMessage}
                              </p>
                            ) : null}
                          </td>
                          <td className="px-4 py-3 align-top text-xs tabular-nums">
                            {doc.status === 'ready' ? doc.chunkCount : '—'}
                          </td>
                          <td className="px-4 py-3 align-top text-xs tabular-nums text-muted-foreground">
                            {humanFileSize(doc.fileSize)}
                          </td>
                          <td className="px-4 py-3 align-top text-xs tabular-nums text-muted-foreground">
                            {formatDateTime(doc.createdAt)}
                          </td>
                          <td className="px-4 py-3 align-top">
                            <div className="flex items-center justify-end gap-1">
                              {doc.status === 'failed' ? (
                                <Button
                                  type="button"
                                  variant="ghost"
                                  size="sm"
                                  onClick={() => void handleReprocess(doc)}
                                  disabled={reprocessingId !== null}
                                  title="重新处理失败文档"
                                  data-testid={`document-reprocess-${doc.id}`}
                                >
                                  {reprocessingId === doc.id ? (
                                    <Loader2 className="animate-spin" />
                                  ) : (
                                    <RotateCw />
                                  )}
                                  重新处理
                                </Button>
                              ) : null}
                              <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                                onClick={() => {
                                  setDeleteError(null)
                                  setDeleteTarget(doc)
                                }}
                                title="删除文档"
                                data-testid={`document-delete-${doc.id}`}
                              >
                                <Trash2 />
                                删除
                              </Button>
                            </div>
                          </td>
                        </tr>
                      )
                    })}
                  </tbody>
                </table>
              </div>
              {docs.total > docs.pageSize ? (
                <div className="border-t px-4 py-3">
                  <Pagination
                    page={docs.page}
                    pageSize={docs.pageSize}
                    total={docs.total}
                    disabled={docsLoading}
                    onPageChange={setPage}
                  />
                </div>
              ) : null}
            </>
          ) : null}
        </section>

        {/* 检索测试区 */}
        <section className="h-fit rounded-lg border bg-card p-4" aria-label="检索测试">
          <h2 className="text-sm font-medium">检索测试</h2>
          <p className="mt-1 text-xs text-muted-foreground">
            使用当前知识库的向量模型对查询文本做 Top-K 语义检索，验证召回效果。
          </p>

          <form className="mt-3 space-y-3" onSubmit={(event) => void handleSearch(event)} noValidate>
            <div className="space-y-1.5">
              <label htmlFor="search-query" className="text-xs font-medium">
                查询文本
              </label>
              <Textarea
                id="search-query"
                data-testid="search-query"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="例如：退款多久到账"
                rows={2}
                disabled={searching}
                aria-invalid={Boolean(searchQueryError)}
              />
              {searchQueryError ? (
                <p className="text-xs text-destructive">{searchQueryError}</p>
              ) : null}
            </div>

            <div className="grid grid-cols-2 gap-3">
              <Field
                label="topK"
                htmlFor="search-topk"
                error={getNumberHint(topK, { min: 1, max: 10, integer: true, label: 'topK' })}
                hint="1～10，默认 4"
              >
                <NumberInput
                  id="search-topk"
                  testId="search-topk"
                  value={topK}
                  onChange={setTopK}
                  min={1}
                  max={10}
                  step={1}
                  placeholder="4"
                  disabled={searching}
                />
              </Field>
              <Field
                label="scoreThreshold"
                htmlFor="search-threshold"
                error={getNumberHint(scoreThreshold, {
                  min: 0,
                  max: 1,
                  label: 'scoreThreshold',
                })}
                hint="0～1，默认 0（不过滤）"
              >
                <NumberInput
                  id="search-threshold"
                  testId="search-threshold"
                  value={scoreThreshold}
                  onChange={setScoreThreshold}
                  min={0}
                  max={1}
                  step={0.05}
                  placeholder="0"
                  disabled={searching}
                />
              </Field>
            </div>

            <Button type="submit" className="w-full" disabled={searching} data-testid="search-submit">
              {searching ? <Loader2 className="animate-spin" /> : <Search />}
              {searching ? '检索中…' : '检索测试'}
            </Button>
          </form>

          {searchError ? (
            <div
              role="alert"
              className="mt-3 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive"
              data-testid="search-error"
            >
              {searchError}
            </div>
          ) : null}

          {searchResult ? (
            <div className="mt-4 space-y-2" data-testid="search-result">
              <p className="text-xs text-muted-foreground" data-testid="search-summary">
                命中 {searchResult.chunks.length} 条 · 耗时 {searchResult.latencyMs}ms
              </p>
              {searchResult.chunks.length === 0 ? (
                <div className="rounded-md border border-dashed px-3 py-6 text-center text-xs text-muted-foreground">
                  未检索到相关片段，可尝试降低 scoreThreshold、换用其他关键词，或确认文档已处理完成。
                </div>
              ) : (
                <ul className="space-y-2">
                  {searchResult.chunks.map((chunk, index) => (
                    <li
                      key={`${chunk.documentId}-${chunk.chunkIndex}-${index}`}
                      className="rounded-md border p-3"
                      data-testid={`search-chunk-${index}`}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="min-w-0 truncate font-mono text-xs text-muted-foreground">
                          {chunk.documentName}#{chunk.chunkIndex}
                        </span>
                        <Badge variant="info" className="shrink-0 tabular-nums">
                          score {chunk.score.toFixed(4)}
                        </Badge>
                      </div>
                      <p className="mt-2 whitespace-pre-wrap break-words text-sm leading-6">
                        {chunk.content}
                      </p>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          ) : null}
        </section>
      </div>

      <KnowledgeBaseFormDialog
        open={editOpen}
        onOpenChange={setEditOpen}
        mode="edit"
        initial={kb}
        onSaved={(updated) => {
          setEditOpen(false)
          setKb(updated)
          toast.success(`已更新知识库「${updated.name}」`)
        }}
      />

      <DocumentUploadDialog
        open={uploadOpen}
        onOpenChange={setUploadOpen}
        knowledgeBaseId={kbId}
        onUploaded={handleUploaded}
      />

      <DocumentTextDialog
        open={textOpen}
        onOpenChange={setTextOpen}
        knowledgeBaseId={kbId}
        onCreated={handleTextCreated}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        onOpenChange={(next) => {
          if (!next) {
            setDeleteTarget(null)
            setDeleteError(null)
          }
        }}
        title="删除文档"
        description={
          deleteTarget
            ? `确定删除文档「${deleteTarget.name}」吗？将同时删除其全部分片、向量数据与原始文件，不可恢复。`
            : ''
        }
        confirmLabel="删除"
        destructive
        loading={deleting}
        error={deleteError}
        onConfirm={() => void handleConfirmDeleteDoc()}
        confirmTestId="delete-document-confirm"
      />
    </div>
  )
}
