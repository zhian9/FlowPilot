import { Navigate, createBrowserRouter } from 'react-router-dom'

import { LoginPage } from '@/features/auth/LoginPage'
import { RegisterPage } from '@/features/auth/RegisterPage'
import { RunDetailPage } from '@/features/execution/RunDetailPage'
import { RunsPage } from '@/features/execution/RunsPage'
import { KnowledgeDetailPage } from '@/features/knowledge/KnowledgeDetailPage'
import { KnowledgeListPage } from '@/features/knowledge/KnowledgeListPage'
import { ModelConfigsPage } from '@/features/model-configs/ModelConfigsPage'
import { NotFoundPage } from '@/features/not-found/NotFoundPage'
import { PublishedPage } from '@/features/published/PublishedPage'
import { PublishedWorkflowDetailPage } from '@/features/published/PublishedWorkflowDetailPage'
import { WorkflowEditorPage } from '@/features/workflow/editor/WorkflowEditorPage'
import { WorkflowsPage } from '@/features/workflows/WorkflowsPage'
import { AppLayout } from '@/layouts/AppLayout'
import { AuthLayout } from '@/layouts/AuthLayout'
import { GuestRoute, ProtectedRoute } from '@/router/guards'

/**
 * 路由表（P0 骨架）。
 * 公开：/login、/register；受保护：侧边导航五个模块；其余 404。
 */
export const router = createBrowserRouter([
  {
    element: <GuestRoute />,
    children: [
      {
        element: <AuthLayout />,
        children: [
          { path: '/login', element: <LoginPage /> },
          { path: '/register', element: <RegisterPage /> },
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
          { path: 'workflows', element: <WorkflowsPage /> },
          { path: 'published', element: <PublishedPage /> },
          { path: 'published/:id', element: <PublishedWorkflowDetailPage /> },
          { path: 'runs', element: <RunsPage /> },
          { path: 'runs/:id', element: <RunDetailPage /> },
          { path: 'knowledge', element: <KnowledgeListPage /> },
          { path: 'knowledge/:id', element: <KnowledgeDetailPage /> },
          { path: 'models', element: <ModelConfigsPage /> },
        ],
      },
      // 编辑器使用全屏布局（不套 AppLayout）
      { path: '/workflows/:id/edit', element: <WorkflowEditorPage /> },
    ],
  },
  { path: '*', element: <NotFoundPage /> },
])
