import { useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'

import {
  getErrorMessage,
  getRunChecklist,
  isRequestCanceled,
  setRunChecklistItem,
} from '@/api'
import { cn } from '@/lib/utils'

import {
  countChecklistProgress,
  groupChecklistTasks,
  type ChecklistTask,
} from './checklistTasks'

interface TaskChecklistProps {
  tasks: ChecklistTask[]
  /** 运行 ID；省略时（如静态渲染）按只读展示且不请求勾选状态 */
  runId?: number | null
  /** 当前登录用户 ID（与运行触发者比较决定是否可勾选） */
  currentUserId?: number | null
  /** 运行触发者 ID（workflow_runs.triggered_by） */
  triggeredBy?: number | null
}

/**
 * 运行结果任务清单（docs/workflow-engine.md 7.6 / docs/api/README.md 4.10）：
 * - 按 date 首次出现顺序分组（缺省归入「未分组」）；
 * - 有 runId 时调用 GET /runs/{id}/checklist 恢复勾选状态；
 * - 仅运行触发者可勾选，点击 PUT 乐观更新，失败回滚并 toast 提示；
 * - 非触发者/未提供 runId 时只读并提示。
 */
export function TaskChecklist({
  tasks,
  runId = null,
  currentUserId = null,
  triggeredBy = null,
}: TaskChecklistProps) {
  const [checkedIds, setCheckedIds] = useState<Set<string>>(new Set())
  const [pendingIds, setPendingIds] = useState<Set<string>>(new Set())
  const [loading, setLoading] = useState(false)
  const [loadError, setLoadError] = useState<string | null>(null)

  const canEdit =
    runId !== null &&
    currentUserId !== null &&
    triggeredBy !== null &&
    currentUserId === triggeredBy

  useEffect(() => {
    setPendingIds(new Set())
    if (runId === null) {
      setCheckedIds(new Set())
      setLoading(false)
      setLoadError(null)
      return
    }
    let disposed = false
    const controller = new AbortController()
    setLoading(true)
    setLoadError(null)
    getRunChecklist(runId, controller.signal)
      .then((result) => {
        if (disposed) return
        setCheckedIds(new Set(result.checkedTaskIds))
      })
      .catch((error) => {
        if (disposed || isRequestCanceled(error) || controller.signal.aborted) return
        setLoadError(getErrorMessage(error, '加载任务勾选状态失败'))
      })
      .finally(() => {
        if (!disposed) setLoading(false)
      })
    return () => {
      disposed = true
      controller.abort()
    }
  }, [runId])

  const groups = useMemo(() => groupChecklistTasks(tasks), [tasks])
  const progress = useMemo(
    () => countChecklistProgress(tasks, checkedIds),
    [checkedIds, tasks],
  )
  const percent = progress.total > 0 ? Math.round((progress.completed / progress.total) * 100) : 0

  if (tasks.length === 0) return null

  const handleToggle = async (taskId: string) => {
    if (!canEdit || runId === null || loading || pendingIds.has(taskId)) return
    const wasChecked = checkedIds.has(taskId)
    const nextChecked = !wasChecked

    setCheckedIds((prev) => {
      const next = new Set(prev)
      if (nextChecked) next.add(taskId)
      else next.delete(taskId)
      return next
    })
    setPendingIds((prev) => new Set(prev).add(taskId))

    try {
      const result = await setRunChecklistItem(runId, taskId, nextChecked)
      if (result.checked !== nextChecked) {
        setCheckedIds((prev) => {
          const next = new Set(prev)
          if (result.checked) next.add(taskId)
          else next.delete(taskId)
          return next
        })
      }
    } catch (error) {
      setCheckedIds((prev) => {
        const next = new Set(prev)
        if (wasChecked) next.add(taskId)
        else next.delete(taskId)
        return next
      })
      toast.error(getErrorMessage(error, '更新任务勾选状态失败'))
    } finally {
      setPendingIds((prev) => {
        const next = new Set(prev)
        next.delete(taskId)
        return next
      })
    }
  }

  return (
    <section
      className="space-y-3 rounded-md border bg-background p-3"
      data-testid="task-checklist"
      aria-label="每日任务清单"
    >
      <header className="space-y-1.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold">每日任务清单</h3>
          <span
            className="text-xs tabular-nums text-muted-foreground"
            data-testid="task-checklist-progress"
          >
            已完成 {progress.completed} / {progress.total}
          </span>
        </div>
        <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
          <div
            className="h-full rounded-full bg-primary transition-all"
            style={{ width: `${percent}%` }}
            role="progressbar"
            aria-valuemin={0}
            aria-valuemax={progress.total}
            aria-valuenow={progress.completed}
          />
        </div>
        {loading ? (
          <p className="text-[11px] text-muted-foreground">正在加载勾选状态…</p>
        ) : null}
        {loadError ? (
          <p className="text-xs text-destructive" data-testid="task-checklist-error">
            {loadError}
          </p>
        ) : null}
        {!canEdit ? (
          <p className="text-[11px] text-muted-foreground" data-testid="task-checklist-readonly">
            只读：仅运行触发者可以勾选任务
          </p>
        ) : null}
      </header>

      <div className="space-y-3">
        {groups.map((group, groupIndex) => (
          <div
            key={group.key === '' ? '__ungrouped__' : group.key}
            className="space-y-1.5"
            data-testid={`task-checklist-group-${groupIndex}`}
          >
            <p
              className="text-xs font-medium text-muted-foreground"
              data-testid={`task-checklist-group-label-${groupIndex}`}
            >
              {group.label}
            </p>
            <ul className="space-y-1.5">
              {group.tasks.map((task) => {
                const checked = checkedIds.has(task.id)
                const pending = pendingIds.has(task.id)
                const disabled = !canEdit || loading || pending
                return (
                  <li
                    key={task.id}
                    className="flex items-start gap-2 rounded-md border px-2.5 py-2"
                    data-testid={`task-checklist-item-${task.id}`}
                  >
                    <input
                      type="checkbox"
                      checked={checked}
                      disabled={disabled}
                      onChange={() => void handleToggle(task.id)}
                      className="mt-0.5 h-4 w-4 shrink-0 cursor-pointer accent-primary disabled:cursor-not-allowed disabled:opacity-60"
                      aria-label={task.title}
                      data-testid={`task-checklist-checkbox-${task.id}`}
                    />
                    <div className="min-w-0 flex-1 space-y-0.5">
                      <p
                        className={cn(
                          'text-sm leading-5',
                          checked && 'text-muted-foreground line-through',
                        )}
                      >
                        {task.title}
                      </p>
                      {task.detail ? (
                        <p className="whitespace-pre-wrap break-words text-xs leading-5 text-muted-foreground">
                          {task.detail}
                        </p>
                      ) : null}
                    </div>
                  </li>
                )
              })}
            </ul>
          </div>
        ))}
      </div>
    </section>
  )
}
