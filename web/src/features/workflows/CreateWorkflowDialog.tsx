import { Loader2 } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'

import { getErrorMessage, workflowsApi, type WorkflowDetail } from '@/api'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'

interface CreateWorkflowDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  onCreated: (workflow: WorkflowDetail) => void
}

interface FieldErrors {
  name?: string
  description?: string
}

/** 创建工作流对话框：名称（1～100）+ 描述（≤500）；definition 省略，由后端生成默认 start_1 → end_1。 */
export function CreateWorkflowDialog({ open, onOpenChange, onCreated }: CreateWorkflowDialogProps) {
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({})
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!open) return
    setName('')
    setDescription('')
    setFieldErrors({})
    setSubmitError(null)
    setSubmitting(false)
  }, [open])

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (submitting) return
    setSubmitError(null)

    const errors: FieldErrors = {}
    const trimmedName = name.trim()
    const trimmedDescription = description.trim()
    if (!trimmedName) {
      errors.name = '请输入工作流名称'
    } else if (trimmedName.length > 100) {
      errors.name = '名称不能超过 100 个字符'
    }
    if (trimmedDescription.length > 500) {
      errors.description = '描述不能超过 500 个字符'
    }
    setFieldErrors(errors)
    if (Object.keys(errors).length > 0) return

    setSubmitting(true)
    try {
      const created = await workflowsApi.create({
        name: trimmedName,
        ...(trimmedDescription ? { description: trimmedDescription } : {}),
      })
      onCreated(created)
    } catch (error) {
      setSubmitError(getErrorMessage(error, '创建工作流失败，请稍后重试'))
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!submitting) onOpenChange(next)
      }}
    >
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>创建工作流</DialogTitle>
          <DialogDescription>
            创建后将生成默认的「开始 → 结束」定义，可在编辑器中继续编排。
          </DialogDescription>
        </DialogHeader>

        <form id="create-workflow-form" className="space-y-4" onSubmit={(event) => void handleSubmit(event)} noValidate>
          <div className="space-y-2">
            <Label htmlFor="create-workflow-name">名称</Label>
            <Input
              id="create-workflow-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder="例如：售后问答"
              maxLength={100}
              disabled={submitting}
              aria-invalid={Boolean(fieldErrors.name)}
              autoFocus
            />
            {fieldErrors.name ? <p className="text-xs text-destructive">{fieldErrors.name}</p> : null}
          </div>

          <div className="space-y-2">
            <Label htmlFor="create-workflow-description">
              描述 <span className="font-normal text-muted-foreground">（可选）</span>
            </Label>
            <Textarea
              id="create-workflow-description"
              value={description}
              onChange={(event) => setDescription(event.target.value)}
              placeholder="简单说明这个工作流做什么"
              maxLength={500}
              disabled={submitting}
              aria-invalid={Boolean(fieldErrors.description)}
            />
            {fieldErrors.description ? (
              <p className="text-xs text-destructive">{fieldErrors.description}</p>
            ) : null}
          </div>

          {submitError ? (
            <div
              role="alert"
              className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive"
            >
              {submitError}
            </div>
          ) : null}
        </form>

        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => onOpenChange(false)}
            disabled={submitting}
          >
            取消
          </Button>
          <Button type="submit" form="create-workflow-form" disabled={submitting}>
            {submitting ? <Loader2 className="animate-spin" /> : null}
            {submitting ? '创建中…' : '创建并编辑'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
