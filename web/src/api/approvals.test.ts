import { beforeEach, describe, expect, it, vi } from 'vitest'

import { get, post } from './client'
import { approvalsApi } from './approvals'

vi.mock('./client', () => ({
  get: vi.fn(),
  post: vi.fn(),
}))

describe('approvalsApi', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('list 调用 GET /approvals 并透传查询参数与 signal', async () => {
    const page = { items: [], total: 0, page: 1, pageSize: 20 }
    vi.mocked(get).mockResolvedValue(page)
    const controller = new AbortController()
    const query = { status: 'pending' as const, runId: 3, page: 1, pageSize: 20 }

    const result = await approvalsApi.list(query, controller.signal)

    expect(get).toHaveBeenCalledWith('/approvals', { params: query, signal: controller.signal })
    expect(result).toBe(page)
  })

  it('decide 调用 POST /approvals/{id}/decision', async () => {
    const approval = { id: 7 }
    vi.mocked(post).mockResolvedValue(approval)

    const result = await approvalsApi.decide(7, { decision: 'approved', comment: '同意' })

    expect(post).toHaveBeenCalledWith('/approvals/7/decision', {
      decision: 'approved',
      comment: '同意',
    })
    expect(result).toBe(approval)
  })
})
