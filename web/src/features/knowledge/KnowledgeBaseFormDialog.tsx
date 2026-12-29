import { Loader2 } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'

import {
  getErrorMessage,
  isRequestCanceled,
  knowledgeBasesApi,
  modelConfigsApi,
  type CreateKnowledgeBaseRequest,
  type KnowledgeBase,
  type ModelConfig,
  type UpdateKnowledgeBaseRequest,
} from '@/api'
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
import { Select } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'

import { Field, NumberInput, getNumberHint } from '@/features/workflow/editor/forms/common'

import {
  CHUNK_OVERLAP_DEFAULT,
  CHUNK_SIZE_DEFAULT,
  CHUNK_SIZE_MAX,
  CHUNK_SIZE_MIN,
  validateChunkParams,
} from './utils'

export type KnowledgeBaseDialogMode = 'create' | 'edit'

interface KnowledgeBaseFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  mode: KnowledgeBaseDialogMode
  /** 编辑时的原始知识库；创建时为 null */
  initial: KnowledgeBase | null
  onSaved: (kb: KnowledgeBase, mode: KnowledgeBaseDialogMode) => void
}

interface FieldErrors {
  name?: string
  description?: string
  embeddingModelId?: string
  chunkSize?: string
  chunkOverlap?: string
}

/** 知识库 创建 / 编辑 对话框（字段规则见 docs/api/README.md 4.7）。 */
export function KnowledgeBaseFormDialog({
  open,
  onOpenChange,
  mode,
  initial,
  onSaved,
}: KnowledgeBaseFormDialogProps) {
  const isEdit = mode === 'edit'

  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [embeddingModelId, setEmbeddingModelId] = useState(0)
  const [chunkSize, setChunkSize] = useState<number | undefined>(CHUNK_SIZE_DEFAULT)
  const [chunkOverlap, setChunkOverlap] = useState<number | undefined>(CHUNK_OVERLAP_DEFAULT)

  const [models, setModels] = useState<ModelConfig[] | null>(null)
  const [modelsError, setModelsError] = useState<string | null>(null)
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({})
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  useEffect(() => {
    if (!open) return
    if (mode === 'edit' && initial) {
      setName(initial.name)
      setDescription(initial.description)
      setEmbeddingModelId(initial.embeddingModelId)
      setChunkSize(initial.chunkSize)
      setChunkOverlap(initial.chunkOverlap)
    } else {
      setName('')
      setDescription('')
      setEmbeddingModelId(0)
      setChunkSize(CHUNK_SIZE_DEFAULT)
      setChunkOverlap(CHUNK_OVERLAP_DEFAULT)
    }
    setFieldErrors({})
    setSubmitError(null)
    setSubmitting(false)
  }, [initial, mode, open])

  // 创建时加载 embedding 类型模型配置
  useEffect(() => {
    if (!open || mode !== 'create') return
    const controller = new AbortController()
    setModels(null)
    setModelsError(null)
    modelConfigsApi
      .list('embedding', controller.signal)
      .then((items) => {
        if (!controller.signal.aborted) setModels(items)
      })
      .catch((error) => {
        if (isRequestCanceled(error) || controller.signal.aborted) return
        setModelsError(getErrorMessage(error, '加载向量模型配置失败'))
        setModels([])
      })
    return () => controller.abort()
  }, [mode, open])

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (submitting) return
    setSubmitError(null)

    const errors: FieldErrors = {}
    const trimmedName = name.trim()
    const trimmedDescription = description.trim()
    if (!trimmedName) {
      errors.name = '请输入知识库名称'
    } else if (trimmedName.length > 100) {
      errors.name = '名称不能超过 100 个字符'
    }
    if (trimmedDescription.length > 500) {
      errors.description = '描述不能超过 500 个字符'
    }

    if (!isEdit) {
      if (embeddingModelId <= 0) {
        errors.embeddingModelId = '请选择向量模型'
      } else if (models && !models.some((model) => model.id === embeddingModelId)) {
        errors.embeddingModelId = '所选向量模型不可用，请重新选择'
      }
      const chunkErrors = validateChunkParams(chunkSize, chunkOverlap)
      if (chunkErrors.chunkSize) errors.chunkSize = chunkErrors.chunkSize
      if (chunkErrors.chunkOverlap) errors.chunkOverlap = chunkErrors.chunkOverlap
    }

    setFieldErrors(errors)
    if (Object.keys(errors).length > 0) return

    setSubmitting(true)
    try {
      let saved: KnowledgeBase
      if (isEdit && initial) {
        const payload: UpdateKnowledgeBaseRequest = {
          name: trimmedName,
          description: trimmedDescription,
        }
        saved = await knowledgeBasesApi.update(initial.id, payload)
      } else {
        const payload: CreateKnowledgeBaseRequest = {
          name: trimmedName,
          description: trimmedDescription,
          embeddingModelId,
          chunkSize: chunkSize ?? CHUNK_SIZE_DEFAULT,
          chunkOverlap: chunkOverlap ?? CHUNK_OVERLAP_DEFAULT,
        }
        saved = await knowledgeBasesApi.create(payload)
      }
      onSaved(saved, mode)
    } catch (error) {
      setSubmitError(getErrorMessage(error, isEdit ? '保存知识库失败' : '创建知识库失败'))
    } finally {
      setSubmitting(false)
    }
  }

  const maxOverlap =
    typeof chunkSize === 'number' && chunkSize >= CHUNK_SIZE_MIN
      ? Math.floor(chunkSize / 2)
      : CHUNK_SIZE_MAX / 2

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!submitting) onOpenChange(next)
      }}
    >
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{isEdit ? '编辑知识库' : '创建知识库'}</DialogTitle>
          <DialogDescription>
            {isEdit
              ? '仅可修改名称与描述；向量模型与切分参数创建后不可修改。'
              : '知识库绑定一个向量模型配置，创建时会在向量库中建立集合；文档将按切分参数处理。'}
          </DialogDescription>
        </DialogHeader>

        <form id="kb-form" className="space-y-4" onSubmit={(event) => void handleSubmit(event)} noValidate>
          <div className="space-y-1.5">
            <Label htmlFor="kb-form-name">名称</Label>
            <Input
              id="kb-form-name"
              data-testid="kb-form-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder="例如：售后政策"
              maxLength={100}
              disabled={submitting}
              aria-invalid={Boolean(fieldErrors.name)}
            />
            {fieldErrors.name ? <p className="text-xs text-destructive">{fieldErrors.name}</p> : null}
          </div>

          <div className="space-y-1.5">
            <Label htmlFor="kb-form-description">
              描述 <span className="font-normal text-muted-foreground">（可选）</span>
            </Label>
            <Textarea
              id="kb-form-description"
              data-testid="kb-form-description"
              value={description}
              onChange={(event) => setDescription(event.target.value)}
              placeholder="简单说明知识库的内容"
              maxLength={500}
              disabled={submitting}
              aria-invalid={Boolean(fieldErrors.description)}
            />
            {fieldErrors.description ? (
              <p className="text-xs text-destructive">{fieldErrors.description}</p>
            ) : null}
          </div>

          {isEdit ? (
            <div className="rounded-md border border-dashed bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
              向量模型与切分参数创建后不可修改（{initial?.embeddingModelName} · {initial?.dimensions} 维 · chunkSize{' '}
              {initial?.chunkSize} / overlap {initial?.chunkOverlap}）。
            </div>
          ) : (
            <>
              <div className="space-y-1.5">
                <Label htmlFor="kb-form-embedding">向量模型配置</Label>
                <Select
                  id="kb-form-embedding"
                  data-testid="kb-form-embedding"
                  value={embeddingModelId}
                  onChange={(event) => setEmbeddingModelId(Number(event.target.value))}
                  disabled={submitting || models === null}
                  aria-invalid={Boolean(fieldErrors.embeddingModelId)}
                >
                  <option value={0}>{models === null ? '加载中…' : '请选择向量模型'}</option>
                  {models?.map((model) => (
                    <option key={model.id} value={model.id}>
                      {model.name}（{model.model} · {model.dimensions ?? '?'} 维）
                    </option>
                  ))}
                </Select>
                {fieldErrors.embeddingModelId ? (
                  <p className="text-xs text-destructive">{fieldErrors.embeddingModelId}</p>
                ) : null}
                {modelsError ? <p className="text-xs text-destructive">{modelsError}</p> : null}
                {models !== null && models.length === 0 ? (
                  <div className="rounded-md border border-dashed bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
                    还没有 embedding（向量模型）配置。
                    <Link
                      to="/models"
                      target="_blank"
                      rel="noopener noreferrer"
                      className="ml-1 text-primary hover:underline"
                    >
                      前往「模型配置」页创建
                    </Link>
                  </div>
                ) : null}
              </div>

              <div className="grid grid-cols-2 gap-3">
                <Field
                  label="chunkSize"
                  htmlFor="kb-form-chunk-size"
                  error={
                    fieldErrors.chunkSize ??
                    getNumberHint(chunkSize, {
                      min: CHUNK_SIZE_MIN,
                      max: CHUNK_SIZE_MAX,
                      integer: true,
                      label: 'chunkSize',
                    })
                  }
                  hint={`${CHUNK_SIZE_MIN}～${CHUNK_SIZE_MAX}，默认 ${CHUNK_SIZE_DEFAULT}`}
                >
                  <NumberInput
                    id="kb-form-chunk-size"
                    testId="kb-form-chunk-size"
                    value={chunkSize}
                    onChange={setChunkSize}
                    min={CHUNK_SIZE_MIN}
                    max={CHUNK_SIZE_MAX}
                    step={50}
                    placeholder={String(CHUNK_SIZE_DEFAULT)}
                    disabled={submitting}
                  />
                </Field>
                <Field
                  label="chunkOverlap"
                  htmlFor="kb-form-chunk-overlap"
                  error={
                    fieldErrors.chunkOverlap ??
                    (typeof chunkOverlap === 'number' && chunkOverlap > maxOverlap
                      ? `chunkOverlap 不能超过 chunkSize 的一半（当前最大 ${maxOverlap}）`
                      : null)
                  }
                  hint={`0～chunkSize/2（当前最大 ${maxOverlap}），默认 ${CHUNK_OVERLAP_DEFAULT}`}
                >
                  <NumberInput
                    id="kb-form-chunk-overlap"
                    testId="kb-form-chunk-overlap"
                    value={chunkOverlap}
                    onChange={setChunkOverlap}
                    min={0}
                    max={maxOverlap}
                    step={10}
                    placeholder={String(CHUNK_OVERLAP_DEFAULT)}
                    disabled={submitting}
                  />
                </Field>
              </div>
            </>
          )}

          {submitError ? (
            <div
              role="alert"
              className="rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-sm text-destructive"
              data-testid="kb-form-error"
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
          <Button type="submit" form="kb-form" disabled={submitting} data-testid="kb-form-submit">
            {submitting ? <Loader2 className="animate-spin" /> : null}
            {submitting ? '保存中…' : isEdit ? '保存' : '创建'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
