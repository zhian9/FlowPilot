import { get, put } from './client'
import type {
  ChecklistToggleRequest,
  ChecklistToggleResult,
  RunChecklist,
} from './types'

/** 获取运行结果任务清单的已勾选 taskId 集合（权限同运行详情）。 */
export function getRunChecklist(runId: number, signal?: AbortSignal): Promise<RunChecklist> {
  return get<RunChecklist>(`/runs/${runId}/checklist`, { signal })
}

/** 勾选/取消勾选任务（仅运行触发者）；taskId 需 URL 编码。 */
export function setRunChecklistItem(
  runId: number,
  taskId: string,
  checked: boolean,
): Promise<ChecklistToggleResult> {
  const body: ChecklistToggleRequest = { checked }
  return put<ChecklistToggleResult>(
    `/runs/${runId}/checklist/${encodeURIComponent(taskId)}`,
    body,
  )
}
