/**
 * 运行结果任务清单（run.output.tasks，docs/workflow-engine.md 7.6）解析与分组纯函数。
 *
 * 约定：
 * - 顶层 tasks 为数组，0～200 项；
 * - tasks[].id 字符串 1～64，匹配 ^[A-Za-z0-9_.:-]+$，运行内唯一；
 * - tasks[].title 字符串 1～200；
 * - tasks[].date 可选字符串 0～64，分组标签（空串视为未提供）；
 * - tasks[].detail 可选字符串 0～1000；
 * - 任一结构非法时整体按“无清单”处理（返回 null）。
 */

export const MAX_CHECKLIST_TASKS = 200
export const TASK_ID_MAX_LENGTH = 64
export const TASK_TITLE_MAX_LENGTH = 200
export const TASK_DATE_MAX_LENGTH = 64
export const TASK_DETAIL_MAX_LENGTH = 1000
export const TASK_ID_PATTERN = /^[A-Za-z0-9_.:-]+$/
export const UNGROUPED_TASK_LABEL = '未分组'

export interface ChecklistTask {
  id: string
  title: string
  /** 空串/缺省已归一化为 undefined（归入未分组） */
  date?: string
  detail?: string
}

export interface ChecklistGroup {
  /** 分组键：date 或 ''（未分组） */
  key: string
  /** 分组展示标题：date 或「未分组」 */
  label: string
  tasks: ChecklistTask[]
}

export interface ChecklistProgress {
  completed: number
  total: number
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

/**
 * 解析 run.output.tasks：
 * - 返回 null 表示缺失或结构非法（调用方按无清单处理）；
 * - 返回 [] 表示合法的空清单；
 * - 返回数组表示合法的任务项（按输出原顺序）。
 */
export function parseRunTasks(output: unknown): ChecklistTask[] | null {
  if (!isRecord(output)) return null
  const raw = output.tasks
  if (raw === undefined) return null
  if (!Array.isArray(raw)) return null
  if (raw.length > MAX_CHECKLIST_TASKS) return null

  const seenIds = new Set<string>()
  const tasks: ChecklistTask[] = []
  for (const item of raw) {
    if (!isRecord(item)) return null
    const id = item.id
    if (typeof id !== 'string' || id.length < 1 || id.length > TASK_ID_MAX_LENGTH) {
      return null
    }
    if (!TASK_ID_PATTERN.test(id) || seenIds.has(id)) return null

    const title = item.title
    if (
      typeof title !== 'string' ||
      title.length < 1 ||
      title.length > TASK_TITLE_MAX_LENGTH
    ) {
      return null
    }

    let date: string | undefined
    if (item.date !== undefined) {
      if (typeof item.date !== 'string' || item.date.length > TASK_DATE_MAX_LENGTH) {
        return null
      }
      date = item.date.length > 0 ? item.date : undefined
    }

    let detail: string | undefined
    if (item.detail !== undefined) {
      if (typeof item.detail !== 'string' || item.detail.length > TASK_DETAIL_MAX_LENGTH) {
        return null
      }
      detail = item.detail
    }

    seenIds.add(id)
    tasks.push({
      id,
      title,
      ...(date !== undefined ? { date } : {}),
      ...(detail !== undefined ? { detail } : {}),
    })
  }
  return tasks
}

/** 按 date 首次出现顺序分组；缺省 date 归入「未分组」。 */
export function groupChecklistTasks(tasks: readonly ChecklistTask[]): ChecklistGroup[] {
  const groupMap = new Map<string, ChecklistGroup>()
  for (const task of tasks) {
    const key = task.date ?? ''
    let group = groupMap.get(key)
    if (!group) {
      group = { key, label: key === '' ? UNGROUPED_TASK_LABEL : key, tasks: [] }
      groupMap.set(key, group)
    }
    group.tasks.push(task)
  }
  return [...groupMap.values()]
}

/** 统计已完成数（只统计属于 tasks 的已勾选 id）。 */
export function countChecklistProgress(
  tasks: readonly ChecklistTask[],
  checkedIds: ReadonlySet<string> | readonly string[],
): ChecklistProgress {
  const set = checkedIds instanceof Set ? checkedIds : new Set(checkedIds)
  let completed = 0
  for (const task of tasks) {
    if (set.has(task.id)) completed += 1
  }
  return { completed, total: tasks.length }
}

/** 判断 taskId 是否存在于 run.output 的合法 tasks 中。 */
export function hasChecklistTask(output: unknown, taskId: string): boolean {
  const tasks = parseRunTasks(output)
  if (!tasks) return false
  return tasks.some((task) => task.id === taskId)
}
