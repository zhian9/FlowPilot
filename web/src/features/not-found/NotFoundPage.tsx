import { Link } from 'react-router-dom'

import { Button } from '@/components/ui/button'

export function NotFoundPage() {
  return (
    <div className="flex min-h-screen flex-col items-center justify-center gap-4 px-4 text-center">
      <p className="text-5xl font-semibold tracking-tight text-primary">404</p>
      <div>
        <p className="text-lg font-medium">页面不存在</p>
        <p className="mt-1 text-sm text-muted-foreground">你访问的页面不存在或已被移除。</p>
      </div>
      <Button asChild>
        <Link to="/workflows">返回工作流</Link>
      </Button>
    </div>
  )
}
