import type { NodeType } from '../definition'
import { cn } from '@/lib/utils'

import { NODE_DRAG_MIME } from './constants'
import { NODE_VISUAL_META } from './nodes/WorkflowNodes'
import { NODE_TYPE_META, NODE_TYPES } from '../definition'

interface NodePaletteProps {
  onAdd: (type: NodeType) => void
  disabled?: boolean
}

/** 左侧节点面板：点击添加到画布中心，或拖拽到画布指定位置。 */
export function NodePalette({ onAdd, disabled = false }: NodePaletteProps) {
  return (
    <div className="p-3">
      <p className="px-1 text-xs font-medium text-muted-foreground">节点</p>
      <p className="mt-1 px-1 text-[11px] leading-4 text-muted-foreground">
        点击添加，或拖拽到画布
      </p>
      <div className="mt-3 space-y-2">
        {NODE_TYPES.map((type) => {
          const meta = NODE_TYPE_META[type]
          const visual = NODE_VISUAL_META[type]
          const Icon = visual.icon
          return (
            <button
              key={type}
              type="button"
              draggable={!disabled}
              disabled={disabled}
              data-testid={`palette-${type}`}
              onDragStart={(event) => {
                event.dataTransfer.setData(NODE_DRAG_MIME, type)
                event.dataTransfer.effectAllowed = 'move'
              }}
              onClick={() => onAdd(type)}
              className={cn(
                'flex w-full cursor-grab items-start gap-2 rounded-md border bg-card p-2 text-left transition-colors',
                'hover:border-primary/50 hover:bg-accent/50 active:cursor-grabbing',
                'disabled:cursor-not-allowed disabled:opacity-50',
              )}
              title={`${meta.label}：${meta.description}`}
            >
              <span
                className={cn(
                  'flex h-6 w-6 shrink-0 items-center justify-center rounded-md',
                  visual.iconClassName,
                )}
              >
                <Icon className="h-3.5 w-3.5" />
              </span>
              <span className="min-w-0">
                <span className="block text-sm font-medium leading-5">{meta.label}</span>
                <span className="block text-[11px] leading-4 text-muted-foreground">
                  {meta.description}
                </span>
              </span>
            </button>
          )
        })}
      </div>
    </div>
  )
}
