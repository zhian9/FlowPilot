import { Loader2, Upload } from 'lucide-react'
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

import { UPLOAD_ACCEPT, humanFileSize, validateUploadFile } from './utils'

interface DocumentUploadDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  knowledgeBaseId: number
  onUploaded: (doc: Document) => void
}

/** 上传文档对话框：.txt / .md / .pdf，≤ 20MB；可选显示名（缺省由后端取文件名去扩展名）。 */
export function DocumentUploadDialog({
  open,
  onOpenChange,
  knowledgeBaseId,
  onUploaded,
}: DocumentUploadDialogProps) {
  const [file, setFile] = useState<File | null>(null)
  const [name, setName] = useState('')
  const [inputKey, setInputKey] = useState(0)
  const [clientError, setClientError] = useState<string | null>(null)
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!open) return
    setFile(null)
    setName('')
    setClientError(null)
    setSubmitError(null)
    setSubmitting(false)
    setInputKey((key) => key + 1)
  }, [open])

  const handleFileChange = (selected: File | null) => {
    setFile(selected)
    setSubmitError(null)
    if (!selected) {
      setClientError(null)
      return
    }
    setClientError(validateUploadFile(selected))
  }

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (submitting) return
    setSubmitError(null)
    if (!file) {
      setClientError('请选择要上传的文件')
      return
    }
    const clientValidation = validateUploadFile(file)
    if (clientValidation) {
      setClientError(clientValidation)
      return
    }

    setSubmitting(true)
    try {
      const created = await knowledgeBasesApi.uploadDocument(
        knowledgeBaseId,
        file,
        name.trim() || undefined,
      )
      onUploaded(created)
    } catch (uploadError) {
      setSubmitError(getErrorMessage(uploadError, '上传失败，请稍后重试'))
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
          <DialogTitle>上传文档</DialogTitle>
          <DialogDescription>
            支持 .txt / .md / .pdf 文件，单文件不超过 20MB；上传后由后台异步解析、切分并向量化。
          </DialogDescription>
        </DialogHeader>

        <form id="document-upload-form" className="space-y-4" onSubmit={(event) => void handleSubmit(event)} noValidate>
          <div className="space-y-1.5">
            <Label htmlFor="document-file-input">文件</Label>
            <Input
              key={inputKey}
              id="document-file-input"
              data-testid="document-file-input"
              type="file"
              accept={UPLOAD_ACCEPT}
              disabled={submitting}
              onChange={(event) => handleFileChange(event.target.files?.[0] ?? null)}
            />
            {file ? (
              <p className="text-xs text-muted-foreground" data-testid="document-upload-file-info">
                已选择：{file.name}（{humanFileSize(file.size)}）
              </p>
            ) : (
              <p className="text-xs text-muted-foreground">仅支持 .txt / .md / .pdf，≤ 20MB</p>
            )}
            {clientError ? (
              <p className="text-xs text-destructive" data-testid="document-upload-client-error">
                {clientError}
              </p>
            ) : null}
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="document-upload-name">
              显示名 <span className="font-normal text-muted-foreground">（可选）</span>
            </Label>
            <Input
              id="document-upload-name"
              data-testid="document-upload-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder="留空则取文件名（去扩展名）"
              maxLength={255}
              disabled={submitting}
            />
          </div>

          {submitError ? (
            <div
              role="alert"
              className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive"
              data-testid="document-upload-error"
            >
              {submitError}
            </div>
          ) : null}
        </form>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={submitting}>
            取消
          </Button>
          <Button
            type="submit"
            form="document-upload-form"
            disabled={submitting || !file || Boolean(clientError)}
            data-testid="document-upload-submit"
          >
            {submitting ? <Loader2 className="animate-spin" /> : <Upload />}
            {submitting ? '上传中…' : '上传'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
