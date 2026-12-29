import {
  BookOpen,
  ClipboardCheck,
  Cpu,
  History,
  LogOut,
  Send,
  Sparkles,
  Workflow,
  type LucideIcon,
} from 'lucide-react'
import { NavLink, Outlet, useNavigate } from 'react-router-dom'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth'

interface NavItem {
  to: string
  label: string
  icon: LucideIcon
}

const NAV_ITEMS: NavItem[] = [
  { to: '/workflows', label: '工作流', icon: Workflow },
  { to: '/published', label: '已发布', icon: Send },
  { to: '/runs', label: '运行记录', icon: History },
  { to: '/approvals', label: '审批', icon: ClipboardCheck },
  { to: '/knowledge', label: '知识库', icon: BookOpen },
  { to: '/models', label: '模型配置', icon: Cpu },
]

/** 应用主布局：左侧导航（工作流 / 已发布 / 运行记录 / 知识库 / 模型配置）+ 顶栏 + 内容区。 */
export function AppLayout() {
  const user = useAuthStore((state) => state.user)
  const logout = useAuthStore((state) => state.logout)
  const navigate = useNavigate()

  const handleLogout = async () => {
    await logout()
    toast.success('已退出登录')
    navigate('/login', { replace: true })
  }

  const initial = (user?.nickname || user?.username || '?').slice(0, 1).toUpperCase()

  return (
    <div className="flex h-screen min-w-0 overflow-hidden bg-background">
      <aside className="flex w-56 shrink-0 flex-col border-r bg-muted/30">
        <div className="flex h-14 items-center gap-2 border-b px-4">
          <div className="flex h-7 w-7 items-center justify-center rounded-lg bg-primary text-primary-foreground">
            <Sparkles className="h-4 w-4" />
          </div>
          <div className="min-w-0 leading-tight">
            <p className="truncate text-sm font-semibold">FlowPilot</p>
            <p className="truncate text-[11px] text-muted-foreground">AI 工作流平台</p>
          </div>
        </div>

        <nav className="flex-1 space-y-1 overflow-y-auto p-3" aria-label="主导航">
          {NAV_ITEMS.map((item) => {
            const Icon = item.icon
            return (
              <NavLink
                key={item.to}
                to={item.to}
                className={({ isActive }) =>
                  cn(
                    'flex items-center gap-2.5 rounded-md px-3 py-2 text-sm transition-colors',
                    isActive
                      ? 'bg-primary/10 font-medium text-primary'
                      : 'text-muted-foreground hover:bg-accent hover:text-foreground',
                  )
                }
              >
                <Icon className="h-4 w-4 shrink-0" />
                {item.label}
              </NavLink>
            )
          })}
        </nav>

        <div className="border-t px-4 py-3 text-[11px] text-muted-foreground">第一版 · Web</div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 shrink-0 items-center justify-between border-b px-6">
          <p className="text-sm text-muted-foreground">工作台</p>
          <div className="flex items-center gap-3">
            {user ? (
              <div className="flex items-center gap-2">
                <div
                  className="flex h-7 w-7 items-center justify-center rounded-full bg-primary/10 text-xs font-semibold text-primary"
                  aria-hidden="true"
                >
                  {initial}
                </div>
                <div className="leading-tight">
                  <p className="text-sm font-medium">{user.nickname}</p>
                  <p className="text-[11px] text-muted-foreground">@{user.username}</p>
                </div>
              </div>
            ) : null}
            <Button variant="ghost" size="sm" onClick={() => void handleLogout()}>
              <LogOut />
              退出登录
            </Button>
          </div>
        </header>

        <main className="min-h-0 flex-1 overflow-auto p-6">
          <div className="mx-auto w-full max-w-6xl">
            <Outlet />
          </div>
        </main>
      </div>
    </div>
  )
}
