import { get, patch } from './client'
import type { UpdateMeRequest, User } from './types'

/** 当前用户资料（docs/api/openapi.yaml tags: Users）。 */
export const usersApi = {
  getMe(): Promise<User> {
    return get<User>('/users/me')
  },

  updateMe(body: UpdateMeRequest): Promise<User> {
    return patch<User>('/users/me', body)
  },
}
