import { beforeEach, describe, expect, it, vi } from 'vitest'

import { get, put } from './client'
import { getRunChecklist, setRunChecklistItem } from './checklist'

vi.mock('./client', () => ({
  get: vi.fn(),
  put: vi.fn(),
}))

describe('checklist API', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('getRunChecklist 调用 GET /runs/{id}/checklist 并透传 signal', async () => {
    const result = { checkedTaskIds: ['day1-t1'] }
    vi.mocked(get).mockResolvedValue(result)
    const controller = new AbortController()

    const actual = await getRunChecklist(12, controller.signal)

    expect(get).toHaveBeenCalledWith('/runs/12/checklist', { signal: controller.signal })
    expect(actual).toBe(result)
  })

  it('setRunChecklistItem 调用 PUT 并 URL 编码 taskId', async () => {
    const result = { taskId: 'day1:t1', checked: true, updatedAt: '2026-12-30T00:00:00.000Z' }
    vi.mocked(put).mockResolvedValue(result)

    const actual = await setRunChecklistItem(12, 'day1:t1', true)

    expect(put).toHaveBeenCalledWith('/runs/12/checklist/day1%3At1', { checked: true })
    expect(actual).toBe(result)
  })
})
