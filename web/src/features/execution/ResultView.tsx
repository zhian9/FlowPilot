import { Copy, Download, Link2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import { toast } from 'sonner'
import remarkGfm from 'remark-gfm'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import { JsonView } from './JsonView'
import { TaskChecklist } from './TaskChecklist'
import {
  buildJsonDownload,
  buildMarkdownDownload,
  hasMarkdownDownload,
  presentResult,
  type ResultDownload,
} from './resultPresentation'

const REMARK_PLUGINS = [remarkGfm]

const MARKDOWN_COMPONENTS: Components = {
  h1: ({ children }) => (
    <h1 className="mb-2 mt-4 text-xl font-semibold tracking-tight first:mt-0">{children}</h1>
  ),
  h2: ({ children }) => (
    <h2 className="mb-2 mt-4 text-lg font-semibold tracking-tight first:mt-0">{children}</h2>
  ),
  h3: ({ children }) => (
    <h3 className="mb-1.5 mt-3 text-base font-semibold first:mt-0">{children}</h3>
  ),
  h4: ({ children }) => <h4 className="mb-1 mt-3 text-sm font-semibold first:mt-0">{children}</h4>,
  p: ({ children }) => <p className="my-2 whitespace-pre-wrap break-words leading-6 first:mt-0 last:mb-0">{children}</p>,
  ul: ({ children }) => <ul className="my-2 list-disc space-y-1 pl-5">{children}</ul>,
  ol: ({ children }) => <ol className="my-2 list-decimal space-y-1 pl-5">{children}</ol>,
  li: ({ children }) => <li className="leading-6">{children}</li>,
  strong: ({ children }) => <strong className="font-semibold">{children}</strong>,
  em: ({ children }) => <em className="italic">{children}</em>,
  del: ({ children }) => <del className="text-muted-foreground line-through">{children}</del>,
  blockquote: ({ children }) => (
    <blockquote className="my-2 border-l-4 border-primary/40 bg-muted/30 py-1 pl-3 text-muted-foreground">
      {children}
    </blockquote>
  ),
  hr: () => <hr className="my-4 border-border" />,
  a: ({ href, children }) => (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      className="font-medium text-primary underline underline-offset-2 hover:text-primary/80"
    >
      {children}
    </a>
  ),
  table: ({ children }) => (
    <div className="my-3 overflow-x-auto rounded-md border">
      <table className="w-full border-collapse text-left text-xs">{children}</table>
    </div>
  ),
  thead: ({ children }) => <thead className="bg-muted/50">{children}</thead>,
  tbody: ({ children }) => <tbody>{children}</tbody>,
  tr: ({ children }) => <tr className="border-b last:border-b-0">{children}</tr>,
  th: ({ children }) => (
    <th className="border-r px-2.5 py-1.5 font-semibold last:border-r-0">{children}</th>
  ),
  td: ({ children }) => (
    <td className="border-r px-2.5 py-1.5 align-top last:border-r-0">{children}</td>
  ),
  pre: ({ children }) => (
    <pre className="my-3 overflow-x-auto rounded-md border bg-muted/50 p-3 font-mono text-xs leading-5 [&_code]:bg-transparent [&_code]:p-0 [&_code]:text-xs">
      {children}
    </pre>
  ),
  code: ({ children }) => (
    <code className="rounded bg-muted px-1 py-0.5 font-mono text-[0.85em]">{children}</code>
  ),
}

async function copyTextToClipboard(text: string): Promise<boolean> {
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // 回退到 execCommand
  }
  try {
    const textarea = document.createElement('textarea')
    textarea.value = text
    textarea.setAttribute('readonly', 'true')
    textarea.style.position = 'fixed'
    textarea.style.opacity = '0'
    document.body.appendChild(textarea)
    textarea.select()
    const ok = document.execCommand('copy')
    textarea.remove()
    return ok
  } catch {
    return false
  }
}

function triggerDownload(download: ResultDownload): void {
  const blob = new Blob([download.content], { type: download.mimeType })
  const url = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = download.filename
  anchor.style.display = 'none'
  document.body.appendChild(anchor)
  anchor.click()
  anchor.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 0)
}

interface ResultViewProps {
  value: unknown
  /** 沿用既有 data-testid（run-output / live-run-output / debug-run-output）作为根节点 */
  testId?: string
  /** 用于“复制结果链接”指向 /runs/{runId} 以及任务清单；省略时复制当前页面 URL */
  runId?: number | null
  /** 当前登录用户 ID（用于判断运行结果任务清单是否可勾选） */
  currentUserId?: number | null
  /** 运行触发者 ID（workflow_runs.triggered_by） */
  triggeredBy?: number | null
  emptyText?: string
  className?: string
}

/**
 * 运行结果展示：
 * - 默认展示“渲染结果”：主字符串字段（markdown/answer/content/text/result/summary）按 GFM Markdown 渲染，
 *   其余简单字段作为元信息展示，复杂字段收进可折叠原始数据；
 * - 可切换“原始 JSON”；
 * - 提供复制结果、下载 .md（有 Markdown 时）/下载 .json、复制结果链接；
 * - 不渲染原始 HTML（react-markdown + skipHtml，不使用 rehype-raw / dangerouslySetInnerHTML）。
 */
export function ResultView({
  value,
  testId = 'result-view',
  runId = null,
  currentUserId = null,
  triggeredBy = null,
  emptyText = '暂无结果',
  className,
}: ResultViewProps) {
  const presentation = useMemo(() => presentResult(value), [value])
  const [mode, setMode] = useState<'rendered' | 'raw'>('rendered')

  // 切换运行或结果更新时回到默认“渲染结果”视图
  useEffect(() => {
    setMode('rendered')
  }, [value, runId])

  if (presentation.isEmpty) {
    return (
      <div
        data-testid={testId}
        data-view-mode="empty"
        className={cn('rounded-md border border-dashed bg-muted/20 px-3 py-4 text-xs text-muted-foreground', className)}
      >
        {emptyText}
      </div>
    )
  }

  const markdownText = presentation.markdown
  const hasMarkdownCard = markdownText !== null && markdownText.trim() !== ''
  const canDownloadMd = hasMarkdownDownload(presentation)
  const downloadPrefix = runId !== null && runId !== undefined ? `run-${runId}-result` : 'result'

  const handleCopy = async () => {
    const ok = await copyTextToClipboard(presentation.copyText)
    if (ok) toast.success('已复制结果')
    else toast.error('复制失败，请手动选择文本复制')
  }

  const handleCopyLink = async () => {
    const url =
      runId !== null && runId !== undefined
        ? `${window.location.origin}/runs/${runId}`
        : window.location.href
    const ok = await copyTextToClipboard(url)
    if (ok) toast.success('已复制结果链接')
    else toast.error('复制链接失败，请手动复制地址栏链接')
  }

  const handleDownloadMarkdown = () => {
    const download = buildMarkdownDownload(presentation, downloadPrefix)
    if (!download) return
    triggerDownload(download)
    toast.success('已下载 Markdown 文件')
  }

  const handleDownloadJson = () => {
    triggerDownload(buildJsonDownload(presentation, downloadPrefix))
    toast.success('已下载 JSON 文件')
  }

  return (
    <div
      data-testid={testId}
      data-view-mode={mode}
      className={cn('space-y-3 rounded-lg border bg-card p-3', className)}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div
          className="inline-flex rounded-md border bg-muted/30 p-0.5"
          role="group"
          aria-label="结果视图切换"
        >
          <button
            type="button"
            aria-pressed={mode === 'rendered'}
            data-testid={`${testId}-toggle-rendered`}
            onClick={() => setMode('rendered')}
            className={cn(
              'rounded px-2.5 py-1 text-xs transition-colors',
              mode === 'rendered'
                ? 'bg-background font-medium text-foreground shadow-sm'
                : 'text-muted-foreground hover:text-foreground',
            )}
          >
            渲染结果
          </button>
          <button
            type="button"
            aria-pressed={mode === 'raw'}
            data-testid={`${testId}-toggle-raw`}
            onClick={() => setMode('raw')}
            className={cn(
              'rounded px-2.5 py-1 text-xs transition-colors',
              mode === 'raw'
                ? 'bg-background font-medium text-foreground shadow-sm'
                : 'text-muted-foreground hover:text-foreground',
            )}
          >
            原始 JSON
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void handleCopy()}
            data-testid={`${testId}-copy`}
          >
            <Copy />
            复制结果
          </Button>
          {canDownloadMd ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={handleDownloadMarkdown}
              data-testid={`${testId}-download-md`}
            >
              <Download />
              下载 .md
            </Button>
          ) : null}
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={handleDownloadJson}
            data-testid={`${testId}-download-json`}
          >
            <Download />
            下载 .json
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => void handleCopyLink()}
            data-testid={`${testId}-copy-link`}
          >
            <Link2 />
            复制结果链接
          </Button>
        </div>
      </div>

      {mode === 'raw' ? (
        <pre
          data-testid={`${testId}-raw`}
          className="max-h-96 overflow-auto whitespace-pre-wrap break-all rounded-md border bg-muted/40 p-3 font-mono text-xs leading-5"
        >
          {presentation.rawJson}
        </pre>
      ) : (
        <div className="space-y-3" data-testid={`${testId}-rendered`}>
          {presentation.truncated ? (
            <div className="space-y-1.5">
              <p className="text-xs text-amber-600 dark:text-amber-400">
                结果超过 64KB，已截断（以下为前 4KB 预览）
              </p>
              <pre
                data-testid={`${testId}-preview`}
                className="max-h-72 overflow-auto whitespace-pre-wrap break-all rounded-md border bg-muted/40 p-2 font-mono text-xs leading-5"
              >
                {presentation.preview ?? ''}
              </pre>
            </div>
          ) : null}

          {hasMarkdownCard && markdownText !== null ? (
            <div
              className="rounded-md border bg-background p-3 text-sm text-foreground"
              data-testid={`${testId}-markdown`}
            >
              <div className="fp-markdown break-words">
                <ReactMarkdown
                  remarkPlugins={REMARK_PLUGINS}
                  components={MARKDOWN_COMPONENTS}
                  skipHtml
                >
                  {markdownText}
                </ReactMarkdown>
              </div>
            </div>
          ) : null}

          {presentation.tasks !== null && presentation.tasks.length > 0 ? (
            <TaskChecklist
              tasks={presentation.tasks}
              runId={runId}
              currentUserId={currentUserId}
              triggeredBy={triggeredBy}
            />
          ) : null}

          {presentation.meta.length > 0 ? (
            <dl
              className="flex flex-wrap gap-1.5 text-xs"
              data-testid={`${testId}-meta`}
            >
              {presentation.meta.map((entry) => (
                <div
                  key={entry.key}
                  className="flex max-w-full items-baseline gap-1 rounded-md border bg-muted/30 px-2 py-1"
                >
                  <dt className="shrink-0 text-muted-foreground">{entry.key}</dt>
                  <dd className="min-w-0 whitespace-pre-wrap break-words font-mono">
                    {entry.value}
                  </dd>
                </div>
              ))}
            </dl>
          ) : null}

          {Object.keys(presentation.complex).length > 0 ? (
            <details
              className="rounded-md border bg-muted/20 px-3 py-2 text-xs"
              data-testid={`${testId}-complex`}
            >
              <summary className="cursor-pointer select-none text-muted-foreground">
                原始数据字段（{Object.keys(presentation.complex).join('、')}）
              </summary>
              <div className="mt-2">
                <JsonView value={presentation.complex} />
              </div>
            </details>
          ) : null}

          {!hasMarkdownCard &&
          presentation.meta.length === 0 &&
          Object.keys(presentation.complex).length === 0 &&
          !(presentation.tasks !== null && presentation.tasks.length > 0) ? (
            <p className="text-xs text-muted-foreground">该结果没有可渲染的文本字段，请查看原始 JSON。</p>
          ) : null}
        </div>
      )}
    </div>
  )
}
