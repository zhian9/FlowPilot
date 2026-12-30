/**
 * 运行结果展示的纯函数：从 run.output（string / object / null）中识别主结果 Markdown、
 * 元信息字段、复杂字段、原始 JSON、复制与下载内容。
 *
 * 约定（见 docs/api/README.md 运行输出）：run.output 为第一个成功 end 节点的输出对象，
 * 通常是 `{ answer: "..." }`、`{ markdown: "..." }` 或若干简单字段的对象。
 */
import { parseRunTasks, type ChecklistTask } from './checklistTasks'

/** 优先作为 Markdown 主结果展示的字符串字段（按优先级）。 */
export const MARKDOWN_FIELD_CANDIDATES = [
  'markdown',
  'answer',
  'content',
  'text',
  'result',
  'summary',
] as const

export interface ResultMetaEntry {
  key: string
  value: string
}

export interface ResultPresentation {
  /** 空结果（null / undefined / 空字符串 / 空对象 / 空数组） */
  isEmpty: boolean
  /** 是否为 64KB 截断预览结构 {truncated: true, preview} */
  truncated: boolean
  preview: string | null
  /** 主结果 Markdown 文本；无则 null */
  markdown: string | null
  /** 其余简单字段（string / number / boolean / null） */
  meta: ResultMetaEntry[]
  /** 其余复杂字段（object / array） */
  complex: Record<string, unknown>
  /** 合法的 run.output.tasks 任务清单（缺失或非法为 null） */
  tasks: ChecklistTask[] | null
  /** 原始 JSON 文本（格式化） */
  rawJson: string
  /** “复制结果”内容：有 Markdown 时复制 Markdown，否则复制原始 JSON */
  copyText: string
}

export interface ResultDownload {
  filename: string
  content: string
  mimeType: string
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

export function isTruncatedPreview(value: unknown): value is { truncated: true; preview: string } {
  return (
    isRecord(value) &&
    value.truncated === true &&
    typeof value.preview === 'string'
  )
}

function stringifyJson(value: unknown): string {
  try {
    const text = JSON.stringify(value, null, 2)
    return text === undefined ? String(value) : text
  } catch {
    return String(value)
  }
}

function formatMetaValue(value: unknown): string {
  if (value === null) return 'null'
  return String(value)
}

export function presentResult(value: unknown): ResultPresentation {
  const rawJson = stringifyJson(value)
  const base = {
    truncated: false,
    preview: null,
    markdown: null,
    meta: [] as ResultMetaEntry[],
    complex: {} as Record<string, unknown>,
    tasks: null as ChecklistTask[] | null,
    rawJson,
    copyText: rawJson,
  }

  if (value === null || value === undefined) {
    return { ...base, isEmpty: true }
  }

  if (isTruncatedPreview(value)) {
    return {
      ...base,
      isEmpty: false,
      truncated: true,
      preview: value.preview,
      copyText: value.preview,
    }
  }

  if (typeof value === 'string') {
    if (value.trim() === '') {
      return { ...base, isEmpty: true }
    }
    return {
      ...base,
      isEmpty: false,
      markdown: value,
      copyText: value,
    }
  }

  if (Array.isArray(value)) {
    if (value.length === 0) {
      return { ...base, isEmpty: true }
    }
    return {
      ...base,
      isEmpty: false,
      complex: { items: value },
    }
  }

  if (!isRecord(value)) {
    // 顶层原始值（number / boolean 等）：作为元信息展示
    return {
      ...base,
      isEmpty: false,
      meta: [{ key: 'value', value: formatMetaValue(value) }],
    }
  }

  const keys = Object.keys(value)
  if (keys.length === 0) {
    return { ...base, isEmpty: true }
  }

  let markdown: string | null = null
  const consumedKeys = new Set<string>()
  const tasks = parseRunTasks(value)
  if (tasks !== null) {
    // 合法 tasks 由清单组件消费，不放入原始数据折叠区（rawJson 仍保留完整输出）
    consumedKeys.add('tasks')
  }
  for (const candidate of MARKDOWN_FIELD_CANDIDATES) {
    if (Object.prototype.hasOwnProperty.call(value, candidate)) {
      const fieldValue = value[candidate]
      if (typeof fieldValue === 'string') {
        markdown = fieldValue
        consumedKeys.add(candidate)
        break
      }
    }
  }

  const meta: ResultMetaEntry[] = []
  const complex: Record<string, unknown> = {}
  for (const key of keys) {
    if (consumedKeys.has(key)) continue
    const fieldValue = value[key]
    if (
      fieldValue === null ||
      typeof fieldValue === 'string' ||
      typeof fieldValue === 'number' ||
      typeof fieldValue === 'boolean'
    ) {
      meta.push({ key, value: formatMetaValue(fieldValue) })
    } else {
      complex[key] = fieldValue
    }
  }

  const hasTasks = tasks !== null && tasks.length > 0
  const isEmpty = markdown === null && meta.length === 0 && Object.keys(complex).length === 0 && !hasTasks
  if (isEmpty) {
    return { ...base, isEmpty: true }
  }

  return {
    ...base,
    isEmpty: false,
    markdown,
    meta,
    complex,
    tasks,
    copyText: markdown !== null && markdown.trim() !== '' ? markdown : rawJson,
  }
}

export function hasMarkdownDownload(presentation: ResultPresentation): boolean {
  return (
    !presentation.truncated &&
    presentation.markdown !== null &&
    presentation.markdown.length > 0
  )
}

export function buildMarkdownDownload(
  presentation: ResultPresentation,
  prefix = 'result',
): ResultDownload | null {
  if (!hasMarkdownDownload(presentation) || presentation.markdown === null) return null
  return {
    filename: `${prefix}.md`,
    content: presentation.markdown,
    mimeType: 'text/markdown;charset=utf-8',
  }
}

export function buildJsonDownload(
  presentation: ResultPresentation,
  prefix = 'result',
): ResultDownload {
  return {
    filename: `${prefix}.json`,
    content: presentation.rawJson,
    mimeType: 'application/json;charset=utf-8',
  }
}
