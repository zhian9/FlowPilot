import { describe, expect, it } from 'vitest'

import {
  CHUNK_SIZE_DEFAULT,
  CHUNK_OVERLAP_DEFAULT,
  DOCUMENT_POLL_MAX_DELAY_MS,
  DOCUMENT_POLL_SLOW_DELAY_MS,
  DOCUMENT_POLL_TIMEOUT_MS,
  computePollDelay,
  documentSignature,
  getFileExtension,
  humanFileSize,
  isDocumentTerminal,
  isPollTimedOut,
  validateChunkParams,
  validateUploadFile,
} from './utils'

describe('validateUploadFile', () => {
  it('接受 .txt / .md / .pdf（大小写不敏感）且 ≤ 20MB 的文件', () => {
    expect(validateUploadFile({ name: 'notes.txt', size: 10 })).toBeNull()
    expect(validateUploadFile({ name: 'README.MD', size: 2048 })).toBeNull()
    expect(validateUploadFile({ name: 'manual.pdf', size: 20 * 1024 * 1024 })).toBeNull()
  })

  it('拒绝不支持的扩展名', () => {
    expect(validateUploadFile({ name: 'photo.png', size: 10 })).toContain('.txt / .md / .pdf')
    expect(validateUploadFile({ name: 'archive.zip', size: 10 })).toContain('.txt / .md / .pdf')
    expect(validateUploadFile({ name: 'noext', size: 10 })).toContain('.txt / .md / .pdf')
    expect(validateUploadFile({ name: '.txt', size: 10 })).toContain('.txt / .md / .pdf')
  })

  it('拒绝超过 20MB 的文件并提示可读大小', () => {
    const result = validateUploadFile({ name: 'big.pdf', size: 20 * 1024 * 1024 + 1 })
    expect(result).toContain('20MB')
    expect(result).toContain('20.0 MB')
  })

  it('拒绝空文件', () => {
    expect(validateUploadFile({ name: 'empty.txt', size: 0 })).toBe('文件内容为空')
  })
})

describe('humanFileSize', () => {
  it('按 B / KB / MB 格式化', () => {
    expect(humanFileSize(0)).toBe('0 B')
    expect(humanFileSize(512)).toBe('512 B')
    expect(humanFileSize(1024)).toBe('1.0 KB')
    expect(humanFileSize(1536)).toBe('1.5 KB')
    expect(humanFileSize(12480)).toBe('12.2 KB')
    expect(humanFileSize(20 * 1024 * 1024)).toBe('20.0 MB')
    expect(humanFileSize(150 * 1024 * 1024)).toBe('150 MB')
    expect(humanFileSize(-1)).toBe('—')
  })
})

describe('getFileExtension', () => {
  it('提取小写扩展名', () => {
    expect(getFileExtension('a/b/notes.MD')).toBe('md')
    expect(getFileExtension('noext')).toBe('')
    expect(getFileExtension('trailing.')).toBe('')
    expect(getFileExtension('.env')).toBe('')
  })
})

describe('validateChunkParams', () => {
  it('默认值合法', () => {
    expect(validateChunkParams(CHUNK_SIZE_DEFAULT, CHUNK_OVERLAP_DEFAULT)).toEqual({})
  })

  it('chunkSize 范围 100～2000 的整数', () => {
    expect(validateChunkParams(99, 0).chunkSize).toBeTruthy()
    expect(validateChunkParams(2001, 0).chunkSize).toBeTruthy()
    expect(validateChunkParams(500.5, 0).chunkSize).toBeTruthy()
    expect(validateChunkParams(undefined, 0).chunkSize).toBeTruthy()
    expect(validateChunkParams(100, 0).chunkSize).toBeUndefined()
    expect(validateChunkParams(2000, 0).chunkSize).toBeUndefined()
  })

  it('chunkOverlap 范围 0～chunkSize/2', () => {
    expect(validateChunkParams(500, 250)).toEqual({})
    expect(validateChunkParams(500, 251).chunkOverlap).toContain('250')
    expect(validateChunkParams(500, -1).chunkOverlap).toBeTruthy()
    expect(validateChunkParams(500, 1.5).chunkOverlap).toBeTruthy()
    expect(validateChunkParams(101, 50)).toEqual({})
    expect(validateChunkParams(101, 51).chunkOverlap).toContain('50')
  })
})

describe('文档轮询调度', () => {
  it('仅 ready / failed 为终态', () => {
    expect(isDocumentTerminal('pending')).toBe(false)
    expect(isDocumentTerminal('processing')).toBe(false)
    expect(isDocumentTerminal('ready')).toBe(true)
    expect(isDocumentTerminal('failed')).toBe(true)
  })

  it('间隔：1s → 连续 5 次无变化后 2s → 再 5 次后上限 3s', () => {
    expect(computePollDelay(0)).toBe(1000)
    expect(computePollDelay(4)).toBe(1000)
    expect(computePollDelay(5)).toBe(DOCUMENT_POLL_SLOW_DELAY_MS)
    expect(computePollDelay(9)).toBe(2000)
    expect(computePollDelay(10)).toBe(DOCUMENT_POLL_MAX_DELAY_MS)
    expect(computePollDelay(99)).toBe(3000)
  })

  it('超过 5 分钟判定超时', () => {
    const start = 1_000_000
    expect(isPollTimedOut(start, start + DOCUMENT_POLL_TIMEOUT_MS - 1)).toBe(false)
    expect(isPollTimedOut(start, start + DOCUMENT_POLL_TIMEOUT_MS)).toBe(true)
  })

  it('状态签名反映 status / chunkCount / errorMessage 变化', () => {
    const base = { status: 'processing' as const, chunkCount: 0, errorMessage: '' }
    expect(documentSignature(base)).toBe('processing|0|')
    expect(documentSignature({ ...base, status: 'ready', chunkCount: 5 })).toBe('ready|5|')
    expect(documentSignature({ ...base, status: 'failed', errorMessage: '解析失败' })).toBe(
      'failed|0|解析失败',
    )
  })
})
