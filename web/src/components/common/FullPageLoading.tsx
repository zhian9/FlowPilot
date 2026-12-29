import { Loader2 } from 'lucide-react'

import { cn } from '@/lib/utils'

interface FullPageLoadingProps {
  label?: string
  className?: string
}

/** 全屏加载态（路由守卫恢复登录态时使用）。 */
export function FullPageLoading({ label = '加载中…', className }: FullPageLoadingProps) {
  return (
    <div
      className={cn(
        'flex min-h-screen w-full flex-col items-center justify-center gap-3 text-muted-foreground',
        className,
      )}
      role="status"
      aria-live="polite"
    >
      <Loader2 className="h-6 w-6 animate-spin text-primary" />
      <span className="text-sm">{label}</span>
    </div>
  )
}
