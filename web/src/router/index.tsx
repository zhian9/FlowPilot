import { Loader2 } from 'lucide-react'
import { Suspense, lazy, type ReactNode } from 'react'
import { Navigate, createBrowserRouter } from 'react-router-dom'

import { NotFoundPage } from '@/features/not-found/NotFoundPage'
import { AppLayout } from '@/layouts/AppLayout'
import { AuthLayout } from '@/layouts/AuthLayout'
import { GuestRoute, ProtectedRoute } from '@/router/guards'

// 路由级懒加载：每个页面独立 chunk（编辑器 / React Flow、知识库、模型配置等按访问按需加载）
const LoginPage = lazy(() =>
  import('@/features/auth/LoginPage').then((module) => ({ default: module.LoginPage })),
)
const RegisterPage = lazy(() =>
  import('@/features/auth/RegisterPage').then((module) => ({ default: module.RegisterPage })),
)
const WorkflowsPage = lazy(() =>
  import('@/features/workflows/WorkflowsPage').then((module) => ({ default: module.WorkflowsPage })),
)
const WorkflowEditorPage = lazy(() =>
  import('@/features/workflow/editor/WorkflowEditorPage').then((module) => ({
    default: module.WorkflowEditorPage,
  })),
)
const PublishedPage = lazy(() =>
  import('@/features/published/PublishedPage').then((module) => ({ default: module.PublishedPage })),
)
const PublishedWorkflowDetailPage = lazy(() =>
  import('@/features/published/PublishedWorkflowDetailPage').then((module) => ({
    default: module.PublishedWorkflowDetailPage,
  })),
)
const RunsPage = lazy(() =>
  import('@/features/execution/RunsPage').then((module) => ({ default: module.RunsPage })),
)
const RunDetailPage = lazy(() =>
  import('@/features/execution/RunDetailPage').then((module) => ({ default: module.RunDetailPage })),
)
const ApprovalsPage = lazy(() =>
  import('@/features/approvals/ApprovalsPage').then((module) => ({ default: module.ApprovalsPage })),
)
const KnowledgeListPage = lazy(() =>
  import('@/features/knowledge/KnowledgeListPage').then((module) => ({
    default: module.KnowledgeListPage,
  })),
)
const KnowledgeDetailPage = lazy(() =>
  import('@/features/knowledge/KnowledgeDetailPage').then((module) => ({
    default: module.KnowledgeDetailPage,
  })),
)
const ModelConfigsPage = lazy(() =>
  import('@/features/model-configs/ModelConfigsPage').then((module) => ({
    default: module.ModelConfigsPage,
  })),
)

function RouteFallback() {
  return (
    <div
      className="flex min-h-[50vh] items-center justify-center gap-2 text-sm text-muted-foreground"
      role="status"
      aria-live="polite"
    >
      <Loader2 className="h-4 w-4 animate-spin text-primary" />
      加载中…
    </div>
  )
}

function withSuspense(node: ReactNode) {
  return <Suspense fallback={<RouteFallback />}>{node}</Suspense>
}

/**
 * 路由表。
 * 公开：/login、/register；受保护：工作台各模块（侧边导航：工作流 / 已发布 / 运行记录 / 知识库 / 模型配置）；编辑器为全屏路由；其余 404。
 */
export const router = createBrowserRouter([
  {
    element: <GuestRoute />,
    children: [
      {
        element: <AuthLayout />,
        children: [
          { path: '/login', element: withSuspense(<LoginPage />) },
          { path: '/register', element: withSuspense(<RegisterPage />) },
        ],
      },
    ],
  },
  {
    element: <ProtectedRoute />,
    children: [
      {
        element: <AppLayout />,
        children: [
          { index: true, element: <Navigate to="/workflows" replace /> },
          { path: 'workflows', element: withSuspense(<WorkflowsPage />) },
          { path: 'published', element: withSuspense(<PublishedPage />) },
          { path: 'published/:id', element: withSuspense(<PublishedWorkflowDetailPage />) },
          { path: 'runs', element: withSuspense(<RunsPage />) },
          { path: 'runs/:id', element: withSuspense(<RunDetailPage />) },
          { path: 'approvals', element: withSuspense(<ApprovalsPage />) },
          { path: 'knowledge', element: withSuspense(<KnowledgeListPage />) },
          { path: 'knowledge/:id', element: withSuspense(<KnowledgeDetailPage />) },
          { path: 'models', element: withSuspense(<ModelConfigsPage />) },
        ],
      },
      // 编辑器使用全屏布局（不套 AppLayout）
      { path: '/workflows/:id/edit', element: withSuspense(<WorkflowEditorPage />) },
    ],
  },
  { path: '*', element: <NotFoundPage /> },
])
