import { useEffect } from 'react'
import { Navigate, Outlet, useLocation } from 'react-router-dom'

import { FullPageLoading } from '@/components/common/FullPageLoading'
import { useAuthStore } from '@/stores/auth'

/**
 * 受保护路由：未登录跳转 /login（并记住来源路径，登录后返回）。
 * 登录态恢复中显示全屏加载。
 */
export function ProtectedRoute() {
  const status = useAuthStore((state) => state.status)
  const bootstrap = useAuthStore((state) => state.bootstrap)
  const location = useLocation()

  useEffect(() => {
    if (status === 'idle') {
      void bootstrap()
    }
  }, [status, bootstrap])

  if (status === 'idle' || status === 'loading') {
    return <FullPageLoading label="正在恢复登录状态…" />
  }

  if (status === 'unauthenticated') {
    return <Navigate to="/login" replace state={{ from: location }} />
  }

  return <Outlet />
}

/**
 * 仅未登录用户可访问的路由（登录页、注册页）：已登录则跳转到来源页或 /workflows。
 */
export function GuestRoute() {
  const status = useAuthStore((state) => state.status)
  const bootstrap = useAuthStore((state) => state.bootstrap)
  const location = useLocation()

  useEffect(() => {
    if (status === 'idle') {
      void bootstrap()
    }
  }, [status, bootstrap])

  if (status === 'idle' || status === 'loading') {
    return <FullPageLoading label="正在恢复登录状态…" />
  }

  if (status === 'authenticated') {
    return <Navigate to={resolveRedirectTarget(location.state)} replace />
  }

  return <Outlet />
}

/** 从路由 state 或查询参数中解析登录后的跳转目标，只允许站内路径。 */
export function resolveRedirectTarget(state: unknown): string {
  const fallback = '/workflows'
  if (typeof state === 'object' && state !== null && 'from' in state) {
    const from = (state as { from?: unknown }).from
    if (from && typeof from === 'object' && 'pathname' in from) {
      const location = from as { pathname?: unknown; search?: unknown; hash?: unknown }
      if (typeof location.pathname === 'string' && location.pathname.startsWith('/')) {
        const search = typeof location.search === 'string' ? location.search : ''
        const hash = typeof location.hash === 'string' ? location.hash : ''
        const target = `${location.pathname}${search}${hash}`
        if (!target.startsWith('//') && !location.pathname.startsWith('/login') && !location.pathname.startsWith('/register')) {
          return target
        }
      }
    }
  }
  return fallback
}
