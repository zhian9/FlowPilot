import { ChevronLeft, ChevronRight } from 'lucide-react'

import { Button } from '@/components/ui/button'

interface PaginationProps {
  page: number
  pageSize: number
  total: number
  onPageChange: (page: number) => void
  disabled?: boolean
}

/** 统一分页条：page 从 1 开始，pageSize 1～100。 */
export function Pagination({ page, pageSize, total, onPageChange, disabled = false }: PaginationProps) {
  const totalPages = Math.max(1, Math.ceil(total / pageSize))
  return (
    <div className="flex items-center justify-between gap-4">
      <p className="text-xs text-muted-foreground">
        共 {total} 条 · 第 {Math.min(page, totalPages)} / {totalPages} 页
      </p>
      <div className="flex items-center gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => onPageChange(page - 1)}
          disabled={disabled || page <= 1}
          data-testid="pagination-prev"
        >
          <ChevronLeft />
          上一页
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => onPageChange(page + 1)}
          disabled={disabled || page >= totalPages}
          data-testid="pagination-next"
        >
          下一页
          <ChevronRight />
        </Button>
      </div>
    </div>
  )
}
