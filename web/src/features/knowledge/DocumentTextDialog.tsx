import { Loader2 } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'

import { getErrorMessage, knowledgeBasesApi, type Document } from '@/api'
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

const MAX_CONTENT_LENGTH = 1_000_000

interface DocumentTextDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  knowledgeBaseId: number
  onCreated: (doc: Document) => void
}

/** 粘贴文本创建文档对话框：name 1～255，content 1～1,000,000 字符。 */
export function DocumentTextDialog({
  open,
  onOpenChange,
  knowledgeBaseId,
  onCreated,
}: DocumentTextDialogProps) {
  const [name, setName] = useState('')
  const [content, setContent] = useState('')
  const [fieldErrors, setFieldErrors] = useState<{ name?: string; content?: string }>({})
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!open) return
    setName('')
    setContent('')
    setFieldErrors({})
    setSubmitError(null)
    setSubmitting(false)
  }, [open])

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (submitting) return
    setSubmitError(null)

    const errors: { name?: string; content?: string } = {}
    const trimmedName = name.trim()
    if (!trimmedName) {
      errors.name = '请输入文档名称'
    } else if (trimmedName.length > 255) {
      errors.name = '名称不能超过 255 个字符'
    }
    if (content.trim() === '') {
      errors.content = '请输入文本内容'
    } else if (content.length > MAX_CONTENT_LENGTH) {
      errors.content = '内容不能超过 1,000,000 个字符'
    }
    setFieldErrors(errors)
    if (Object.keys(errors).length > 0) return

    setSubmitting(true)
    try {
      const created = await knowledgeBasesApi.createTextDocument(knowledgeBaseId, {
        name: trimmedName,
        content,
      })
      onCreated(created)
    } catch (createError) {
      setSubmitError(getErrorMessage(createError, '创建文档失败，请稍后重试'))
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
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>粘贴文本创建文档</DialogTitle>
          <DialogDescription>
            提交后同样经过解析、切分与向量化，处理完成后可用于检索。
          </DialogDescription>
        </DialogHeader>

        <form id="document-text-form" className="space-y-4" onSubmit={(event) => void handleSubmit(event)} noValidate>
          <div className="space-y-1.5">
            <Label htmlFor="document-text-name">名称</Label>
            <Input
              id="document-text-name"
              data-testid="document-text-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder="例如：退款说明"
              maxLength={255}
              disabled={submitting}
              aria-invalid={Boolean(fieldErrors.name)}
            />
            {fieldErrors.name ? <p className="text-xs text-destructive">{fieldErrors.name}</p> : null}
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="document-text-content">文本内容</Label>
            <Textarea
              id="document-text-content"
              data-testid="document-text-content"
              value={content}
              onChange={(event) => setContent(event.target.value)}
              placeholder="粘贴要入库的文本内容"
              rows={10}
              disabled={submitting}
              aria-invalid={Boolean(fieldErrors.content)}
            />
            <div className="flex items-center justify-between text-xs">
              <span className="text-destructive">{fieldErrors.content ?? ''}</span>
              <span className="tabular-nums text-muted-foreground">
                {content.length.toLocaleString()} / {MAX_CONTENT_LENGTH.toLocaleString()}
              </span>
            </div>
          </div>

          {submitError ? (
            <div
              role="alert"
              className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive"
              data-testid="document-text-error"
            >
              {submitError}
            </div>
          ) : null}
        </form>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={submitting}>
            取消
          </Button>
          <Button type="submit" form="document-text-form" disabled={submitting} data-testid="document-text-submit">
            {submitting ? <Loader2 className="animate-spin" /> : null}
            {submitting ? '提交中…' : '创建文档'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
