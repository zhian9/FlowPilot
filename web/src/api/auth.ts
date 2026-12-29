import { post, request } from './client'
import type {
  LoginRequest,
  RefreshRequest,
  RegisterRequest,
  TokenPair,
  User,
  WechatLoginRequest,
} from './types'

const publicAuthConfig = {
  skipAuth: true,
  skipAuthRefresh: true,
  skipAuthRedirect: true,
} as const

/** 认证相关接口（docs/api/openapi.yaml tags: Auth）。 */
export const authApi = {
  /** 注册：成功返回用户（不返回 Token，需要随后登录）。 */
  register(body: RegisterRequest): Promise<User> {
    return post<User>('/auth/register', body, publicAuthConfig)
  },

  /** 账号密码登录：返回 TokenPair（含 user）。 */
  login(body: LoginRequest): Promise<TokenPair> {
    return post<TokenPair>('/auth/login', body, publicAuthConfig)
  },

  /**
   * 刷新 Token（轮换，旧 refreshToken 立即失效）。
   * 注意：业务代码通常不需要直接调用它 —— api/client.ts 在收到 40102 时已自动刷新并重放。
   */
  refresh(body: RefreshRequest): Promise<TokenPair> {
    return post<TokenPair>('/auth/refresh', body, publicAuthConfig)
  },

  /** 退出登录：吊销当前 refreshToken（需要携带 Access Token）。 */
  logout(body: RefreshRequest): Promise<null> {
    return request<null>({
      method: 'POST',
      url: '/auth/logout',
      data: body,
      skipAuthRedirect: true,
    })
  },

  /** 微信小程序 code 登录（小程序暂缓：后端固定返回 50301，契约保留）。 */
  wechatLogin(body: WechatLoginRequest): Promise<TokenPair> {
    return post<TokenPair>('/auth/wechat/login', body, publicAuthConfig)
  },
}
