import { ReactFlowProvider } from '@xyflow/react'
import { CircleAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router-dom'

import {
  getErrorMessage,
  isRequestCanceled,
  workflowsApi,
  type WorkflowDetail,
} from '@/api'
import { FullPageLoading } from '@/components/common/FullPageLoading'
import { Button } from '@/components/ui/button'

import { assertWorkflowDefinition } from '../definition'
import { EditorWorkspace } from './EditorWorkspace'
import { useEditorStore } from './store'

/** 工作流编辑器页面（路由 /workflows/:id/edit）：加载工作流元信息与草稿，再渲染 React Flow 编辑器。 */
export function WorkflowEditorPage() {
  const { id: idParam } = useParams()
  const workflowId = Number(idParam)
  const validId = Number.isInteger(workflowId) && workflowId > 0

  const [workflow, setWorkflow] = useState<WorkflowDetail | null>(null)
  const [loading, setLoading] = useState(validId)
  const [error, setError] = useState<string | null>(null)
  const [reloadTick, setReloadTick] = useState(0)

  useEffect(() => {
    if (!validId) {
      setError('工作流不存在')
      setLoading(false)
      return
    }
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    Promise.all([
      workflowsApi.get(workflowId, controller.signal),
      workflowsApi.getDraft(workflowId, controller.signal),
    ])
      .then(([detail, draft]) => {
        if (controller.signal.aborted) return
        assertWorkflowDefinition(draft.definition)
        useEditorStore.getState().loadGraph(draft.definition, draft.revision)
        setWorkflow(detail)
      })
      .catch((loadError) => {
        if (isRequestCanceled(loadError) || controller.signal.aborted) return
        setWorkflow(null)
        setError(getErrorMessage(loadError, '加载工作流失败'))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [validId, workflowId, reloadTick])

  // 离开编辑器时清空编辑器状态（包括未保存的修改）
  useEffect(() => {
    return () => {
      useEditorStore.getState().reset()
    }
  }, [])

  if (loading) {
    return <FullPageLoading label="正在加载工作流草稿…" />
  }

  if (error || !workflow) {
    return (
      <div className="flex h-screen flex-col items-center justify-center gap-4 px-4 text-center">
        <CircleAlert className="h-8 w-8 text-destructive" />
        <div>
          <p className="text-base font-medium">无法打开工作流</p>
          <p className="mt-1 text-sm text-muted-foreground">{error ?? '工作流不存在'}</p>
        </div>
        <div className="flex items-center gap-2">
          <Button asChild variant="outline">
            <Link to="/workflows">返回工作流列表</Link>
          </Button>
          {validId ? (
            <Button
              type="button"
              onClick={() => setReloadTick((tick) => tick + 1)}
              data-testid="editor-retry-load"
            >
              重试
            </Button>
          ) : null}
        </div>
      </div>
    )
  }

  return (
    <ReactFlowProvider>
      <EditorWorkspace key={workflow.id} workflow={workflow} />
    </ReactFlowProvider>
  )
}
