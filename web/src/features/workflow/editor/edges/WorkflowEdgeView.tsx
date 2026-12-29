/**
 * 自定义边：条件分支起点显示「是 / 否」标签；校验错误（按 edgeId 映射）或选中时高亮。
 */
import {
  BaseEdge,
  EdgeLabelRenderer,
  getBezierPath,
  type EdgeProps,
  type EdgeTypes,
} from '@xyflow/react'

import { HANDLE, type WorkflowGraphEdge } from '../../definition'
import { useEditorStore } from '../store'

export function WorkflowEdgeView({
  id,
  sourceX,
  sourceY,
  targetX,
  targetY,
  sourcePosition,
  targetPosition,
  sourceHandleId,
  selected,
}: EdgeProps<WorkflowGraphEdge>) {
  const hasError = useEditorStore((state) => Boolean(state.validation.edgeErrors[id]))
  const [edgePath, labelX, labelY] = getBezierPath({
    sourceX,
    sourceY,
    sourcePosition,
    targetX,
    targetY,
    targetPosition,
  })

  const branchLabel =
    sourceHandleId === HANDLE.CONDITION_TRUE
      ? '是'
      : sourceHandleId === HANDLE.CONDITION_FALSE
        ? '否'
        : null

  const stroke = hasError
    ? 'hsl(var(--destructive))'
    : selected
      ? 'hsl(var(--primary))'
      : 'hsl(var(--muted-foreground))'

  return (
    <>
      <BaseEdge
        id={id}
        path={edgePath}
        style={{ stroke, strokeWidth: hasError || selected ? 2 : 1.5 }}
      />
      {branchLabel ? (
        <EdgeLabelRenderer>
          <div
            className="nodrag nopan pointer-events-none absolute rounded bg-background px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground shadow-sm ring-1 ring-border"
            style={{
              transform: `translate(-50%, -50%) translate(${labelX}px, ${labelY}px)`,
            }}
          >
            {branchLabel}
          </div>
        </EdgeLabelRenderer>
      ) : null}
    </>
  )
}

export const edgeTypes = {
  workflow: WorkflowEdgeView,
} as unknown as EdgeTypes
