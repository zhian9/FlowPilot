import { ArrowLeft, CircleAlert, Loader2, Play } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'
import { Link, useParams } from 'react-router-dom'
import { toast } from 'sonner'

import {
  ERROR_CODES,
  getErrorMessage,
  isApiError,
  isRequestCanceled,
  publishedWorkflowsApi,
  runsApi,
  type PublishedWorkflow,
  type StartInput,
} from '@/api'
import { FullPageLoading } from '@/components/common/FullPageLoading'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { RunInputForm } from '@/features/execution/RunInputForm'
import { RunLivePanel } from '@/features/execution/RunLivePanel'
import { useRunInputForm } from '@/features/execution/useRunInputForm'
import { formatDateTime } from '@/lib/format'

const EMPTY_INPUTS: StartInput[] = []

/** 已发布工作流详情与运行（/published/:id）：按 inputs 生成参数表单 → 创建 published 运行 → 实时进度与结果。 */
export function PublishedWorkflowDetailPage() {
  const { id: idParam } = useParams()
  const workflowId = Number(idParam)
  const validId = Number.isInteger(workflowId) && workflowId > 0

  const [workflow, setWorkflow] = useState<PublishedWorkflow | null>(null)
  const [loading, setLoading] = useState(validId)
  const [error, setError] = useState<string | null>(null)
  const [reloadTick, setReloadTick] = useState(0)

  const inputs = workflow?.inputs ?? EMPTY_INPUTS
  const form = useRunInputForm(inputs)

  const [submitting, setSubmitting] = useState(false)
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [currentRunId, setCurrentRunId] = useState<number | null>(null)

  useEffect(() => {
    if (!validId) {
      setError('工作流不存在')
      setLoading(false)
      return
    }
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    publishedWorkflowsApi
      .get(workflowId, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return
        setWorkflow(result)
      })
      .catch((loadError) => {
        if (isRequestCanceled(loadError) || controller.signal.aborted) return
        setWorkflow(null)
        setError(getErrorMessage(loadError, '加载工作流失败'))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [reloadTick, validId, workflowId])

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (submitting) return
    setSubmitError(null)
    const input = form.validate()
    if (input === null) return

    setSubmitting(true)
    try {
      const created = await runsApi.create(workflowId, { mode: 'published', input })
      setCurrentRunId(created.id)
      toast.success(`已创建运行 #${created.id}`)
    } catch (submitFailure) {
      const message = getErrorMessage(submitFailure, '运行工作流失败，请稍后重试')
      setSubmitError(message)
      if (
        isApiError(submitFailure) &&
        (submitFailure.code === ERROR_CODES.RATE_LIMITED ||
          submitFailure.code === ERROR_CODES.WORKFLOW_INVALID)
      ) {
        toast.error(message)
      }
    } finally {
      setSubmitting(false)
    }
  }

  if (loading) {
    return <FullPageLoading label="正在加载工作流…" />
  }

  if (error || !workflow) {
    return (
      <div className="flex flex-col items-center gap-3 py-20 text-center">
        <CircleAlert className="h-6 w-6 text-destructive" />
        <div>
          <p className="text-sm font-medium">无法打开工作流</p>
          <p className="mt-1 text-sm text-muted-foreground">{error ?? '工作流不存在或已下线'}</p>
        </div>
        <div className="flex items-center gap-2">
          <Button asChild variant="outline">
            <Link to="/published">
              <ArrowLeft />
              返回已发布列表
            </Link>
          </Button>
          {validId ? (
            <Button type="button" onClick={() => setReloadTick((tick) => tick + 1)}>
              重试
            </Button>
          ) : null}
        </div>
      </div>
    )
  }

  return (
    <div>
      <div className="mb-3">
        <Button asChild variant="ghost" size="sm" className="-ml-2">
          <Link to="/published">
            <ArrowLeft />
            返回已发布列表
          </Link>
        </Button>
      </div>

      <div className="mb-5">
        <div className="flex flex-wrap items-center gap-2">
          <h1 className="text-xl font-semibold tracking-tight">{workflow.name}</h1>
          <Badge variant="success">v{workflow.publishedVersion}</Badge>
        </div>
        {workflow.description ? (
          <p className="mt-1 text-sm text-muted-foreground">{workflow.description}</p>
        ) : null}
        <p className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
          <span>作者：{workflow.ownerNickname}</span>
          <span>发布时间：{formatDateTime(workflow.publishedAt)}</span>
          <span>工作流 ID #{workflow.id}</span>
        </p>
      </div>

      <div className="grid gap-4 lg:grid-cols-[minmax(0,420px)_minmax(0,1fr)]">
        <section className="h-fit rounded-lg border bg-card p-4">
          <h2 className="text-sm font-medium">运行参数</h2>
          <p className="mt-1 text-xs text-muted-foreground">
            填写后提交运行；带 * 的参数为必填项。
          </p>
          <form className="mt-4 space-y-3" onSubmit={(event) => void handleSubmit(event)} noValidate>
            <RunInputForm
              inputs={inputs}
              values={form.values}
              errors={form.errors}
              onChange={form.setValue}
              disabled={submitting}
              idPrefix="published-run-input"
            />

            {submitError ? (
              <div
                role="alert"
                className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive"
                data-testid="published-run-error"
              >
                {submitError}
              </div>
            ) : null}

            <Button type="submit" className="w-full" disabled={submitting} data-testid="published-run-submit">
              {submitting ? <Loader2 className="animate-spin" /> : <Play />}
              {submitting ? '提交中…' : '运行工作流'}
            </Button>
          </form>
        </section>

        <div>
          {currentRunId !== null ? (
            <RunLivePanel runId={currentRunId} />
          ) : (
            <div className="flex h-full min-h-[160px] items-center justify-center rounded-lg border border-dashed px-6 py-10 text-center text-sm text-muted-foreground">
              提交后将在此实时展示运行状态、节点进度与最终结果
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
