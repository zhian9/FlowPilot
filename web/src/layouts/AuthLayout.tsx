import { Sparkles } from 'lucide-react'
import { Outlet } from 'react-router-dom'

/** 登录 / 注册页布局：居中的品牌卡片。 */
export function AuthLayout() {
  return (
    <div className="flex min-h-screen items-center justify-center bg-muted/40 px-4 py-10">
      <div className="w-full max-w-sm">
        <div className="mb-6 flex flex-col items-center gap-2 text-center">
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-primary text-primary-foreground shadow-sm">
            <Sparkles className="h-5 w-5" />
          </div>
          <div>
            <p className="text-lg font-semibold tracking-tight">FlowPilot</p>
            <p className="text-xs text-muted-foreground">AI Agent 工作流编排平台</p>
          </div>
        </div>
        <Outlet />
      </div>
    </div>
  )
}
