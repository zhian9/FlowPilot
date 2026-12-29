/**
 * 知识库相关纯函数：上传校验、文件大小格式化、切分参数校验、文档状态轮询调度。
 */
import type { Document, DocumentStatus } from '@/api'

export const ALLOWED_UPLOAD_EXTENSIONS = ['txt', 'md', 'pdf'] as const
export const UPLOAD_ACCEPT = '.txt,.md,.pdf'
export const MAX_UPLOAD_SIZE_BYTES = 20 * 1024 * 1024

export const CHUNK_SIZE_MIN = 100
export const CHUNK_SIZE_MAX = 2000
export const CHUNK_SIZE_DEFAULT = 500
export const CHUNK_OVERLAP_DEFAULT = 80

/** 文档处理状态轮询参数（docs/api/README.md 4.7 / 8.2）。 */
export const DOCUMENT_POLL_INITIAL_DELAY_MS = 1000
export const DOCUMENT_POLL_SLOW_DELAY_MS = 2000
export const DOCUMENT_POLL_MAX_DELAY_MS = 3000
export const DOCUMENT_POLL_UNCHANGED_STEPS = 5
export const DOCUMENT_POLL_TIMEOUT_MS = 5 * 60 * 1000

export function getFileExtension(fileName: string): string {
  const index = fileName.lastIndexOf('.')
  if (index <= 0 || index === fileName.length - 1) return ''
  return fileName.slice(index + 1).toLowerCase()
}

/** 可读的文件大小：B / KB / MB / GB。 */
export function humanFileSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '—'
  if (bytes < 1024) return `${Math.round(bytes)} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let value = bytes / 1024
  let unitIndex = 0
  while (value >= 1024 && unitIndex < units.length - 1) {
    value /= 1024
    unitIndex += 1
  }
  return `${value.toFixed(value >= 100 ? 0 : 1)} ${units[unitIndex]}`
}

/**
 * 上传前校验：仅 .txt / .md / .pdf，≤ 20MB，且非空。
 * 返回可读错误信息；通过时返回 null。
 */
export function validateUploadFile(file: { name: string; size: number }): string | null {
  const extension = getFileExtension(file.name)
  if (!extension || !(ALLOWED_UPLOAD_EXTENSIONS as readonly string[]).includes(extension)) {
    return '仅支持 .txt / .md / .pdf 文件'
  }
  if (file.size > MAX_UPLOAD_SIZE_BYTES) {
    return `文件大小不能超过 20MB（当前 ${humanFileSize(file.size)}）`
  }
  if (file.size <= 0) {
    return '文件内容为空'
  }
  return null
}

export interface ChunkParamErrors {
  chunkSize?: string
  chunkOverlap?: string
}

/** 校验知识库切分参数：chunkSize 100～2000；chunkOverlap 0～chunkSize/2。 */
export function validateChunkParams(
  chunkSize: number | undefined,
  chunkOverlap: number | undefined,
): ChunkParamErrors {
  const errors: ChunkParamErrors = {}

  const sizeValid =
    chunkSize !== undefined &&
    Number.isInteger(chunkSize) &&
    chunkSize >= CHUNK_SIZE_MIN &&
    chunkSize <= CHUNK_SIZE_MAX
  if (!sizeValid) {
    errors.chunkSize = `chunkSize 需为 ${CHUNK_SIZE_MIN}～${CHUNK_SIZE_MAX} 的整数`
  }

  if (chunkOverlap === undefined || !Number.isInteger(chunkOverlap) || chunkOverlap < 0) {
    errors.chunkOverlap = 'chunkOverlap 需为非负整数'
  } else {
    const maxOverlap = sizeValid ? Math.floor((chunkSize as number) / 2) : CHUNK_SIZE_MAX / 2
    if (chunkOverlap > maxOverlap) {
      errors.chunkOverlap = `chunkOverlap 不能超过 chunkSize 的一半（当前最大 ${maxOverlap}）`
    }
  }

  return errors
}

export function isDocumentTerminal(status: DocumentStatus): boolean {
  return status === 'ready' || status === 'failed'
}

/** 文档状态签名：用于判断两次轮询之间状态是否发生变化。 */
export function documentSignature(doc: Pick<Document, 'status' | 'chunkCount' | 'errorMessage'>): string {
  return `${doc.status}|${doc.chunkCount}|${doc.errorMessage}`
}

/**
 * 轮询间隔：初始 1s；连续 5 次无状态变化放宽到 2s；再连续 5 次上限 3s。
 */
export function computePollDelay(unchangedCount: number): number {
  if (unchangedCount < DOCUMENT_POLL_UNCHANGED_STEPS) return DOCUMENT_POLL_INITIAL_DELAY_MS
  if (unchangedCount < DOCUMENT_POLL_UNCHANGED_STEPS * 2) return DOCUMENT_POLL_SLOW_DELAY_MS
  return DOCUMENT_POLL_MAX_DELAY_MS
}

/** 是否已超过单文档轮询上限（5 分钟）。 */
export function isPollTimedOut(startedAtMs: number, nowMs: number = Date.now()): boolean {
  return nowMs - startedAtMs >= DOCUMENT_POLL_TIMEOUT_MS
}
