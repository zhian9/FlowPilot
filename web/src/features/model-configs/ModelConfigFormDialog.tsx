import { Loader2 } from 'lucide-react'
import { useEffect, useState, type FormEvent, type ReactNode } from 'react'

import {
  getErrorMessage,
  modelConfigsApi,
  type CreateModelConfigRequest,
  type ModelConfig,
  type ModelKind,
  type ModelProvider,
  type UpdateModelConfigRequest,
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
import { Switch } from '@/components/ui/switch'

import {
  API_KEY_MAX_LENGTH,
  BASE_URL_MAX_LENGTH,
  DEFAULT_DEEPSEEK_BASE_URL,
  DIMENSIONS_MAX,
  DIMENSIONS_MIN,
  MODEL_KIND_LABEL,
  MODEL_MAX_LENGTH,
  MODEL_PROVIDER_LABEL,
  NAME_MAX_LENGTH,
  providersForKind,
} from './constants'

export type ModelConfigDialogMode = 'create' | 'edit'

interface ModelConfigFormDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  mode: ModelConfigDialogMode
  /** 编辑时的原始配置；创建时为 null */
  initial: ModelConfig | null
  /** 创建时的默认类型（缺省 chat） */
  defaultKind?: ModelKind
  onSaved: (config: ModelConfig, mode: ModelConfigDialogMode) => void
}

interface FieldErrors {
  name?: string
  baseUrl?: string
  model?: string
  apiKey?: string
  dimensions?: string
}

const BASE_URL_PATTERN = /^https?:\/\//
const POSITIVE_INT_PATTERN = /^[1-9]\d*$/

function Field({
  label,
  htmlFor,
  hint,
  error,
  children,
}: {
  label: string
  htmlFor: string
  hint?: string
  error?: string
  children: ReactNode
}) {
  return (
    <div className="space-y-2">
      <Label htmlFor={htmlFor}>{label}</Label>
      {children}
      {error ? (
        <p className="text-xs text-destructive">{error}</p>
      ) : hint ? (
        <p className="text-xs text-muted-foreground">{hint}</p>
      ) : null}
    </div>
  )
}

/** 模型配置 创建 / 编辑对话框（字段规则见 docs/api/README.md 4.3）。 */
export function ModelConfigFormDialog({
  open,
  onOpenChange,
  mode,
  initial,
  defaultKind = 'chat',
  onSaved,
}: ModelConfigFormDialogProps) {
  const [name, setName] = useState('')
  const [kind, setKind] = useState<ModelKind>('chat')
  const [provider, setProvider] = useState<ModelProvider>('deepseek')
  const [baseUrl, setBaseUrl] = useState('')
  const [model, setModel] = useState('')
  const [apiKey, setApiKey] = useState('')
  const [dimensions, setDimensions] = useState('')
  const [isDefault, setIsDefault] = useState(false)

  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({})
  const [submitError, setSubmitError] = useState<string | null>(null)
  const [submitting, setSubmitting] = useState(false)

  // 每次打开对话框时按模式重置表单（关闭时清空 apiKey，避免密钥停留在内存里）
  useEffect(() => {
    if (!open) return
    if (mode === 'edit' && initial) {
      setName(initial.name)
      setKind(initial.kind)
      setProvider(initial.provider)
      setBaseUrl(initial.baseUrl)
      setModel(initial.model)
      setDimensions(initial.dimensions !== null ? String(initial.dimensions) : '')
      setIsDefault(initial.isDefault)
    } else {
      setName('')
      setKind(defaultKind)
      setProvider(defaultKind === 'embedding' ? 'openai_compatible' : 'deepseek')
      setBaseUrl('')
      setModel('')
      setDimensions('')
      setIsDefault(false)
    }
    setApiKey('')
    setFieldErrors({})
    setSubmitError(null)
    setSubmitting(false)
  }, [open, mode, initial, defaultKind])

  const providerOptions = providersForKind(kind)
  const providerLocked = providerOptions.length === 1

  const handleKindChange = (nextKind: ModelKind) => {
    setKind(nextKind)
    // embedding 仅支持 openai_compatible；chat 默认 deepseek
    setProvider(nextKind === 'embedding' ? 'openai_compatible' : 'deepseek')
    setDimensions('')
    setFieldErrors((prev) => ({ ...prev, dimensions: undefined, baseUrl: undefined }))
  }

  const validate = (): FieldErrors => {
    const errors: FieldErrors = {}

    const trimmedName = name.trim()
    if (!trimmedName) {
      errors.name = '请输入名称'
    } else if (trimmedName.length > NAME_MAX_LENGTH) {
      errors.name = `名称不能超过 ${NAME_MAX_LENGTH} 个字符`
    }

    const trimmedModel = model.trim()
    if (!trimmedModel) {
      errors.model = '请输入模型名称'
    } else if (trimmedModel.length > MODEL_MAX_LENGTH) {
      errors.model = `模型名称不能超过 ${MODEL_MAX_LENGTH} 个字符`
    }

    const trimmedBaseUrl = baseUrl.trim()
    if (!trimmedBaseUrl) {
      if (provider !== 'deepseek') {
        errors.baseUrl = 'OpenAI 兼容服务需要填写 Base URL'
      }
    } else if (
      trimmedBaseUrl.length > BASE_URL_MAX_LENGTH ||
      !BASE_URL_PATTERN.test(trimmedBaseUrl)
    ) {
      errors.baseUrl = `Base URL 需以 http:// 或 https:// 开头，且不超过 ${BASE_URL_MAX_LENGTH} 个字符`
    }

    if (mode === 'create') {
      if (!apiKey) {
        errors.apiKey = '请输入 API Key'
      } else if (apiKey.length > API_KEY_MAX_LENGTH) {
        errors.apiKey = `API Key 不能超过 ${API_KEY_MAX_LENGTH} 个字符`
      }
    } else if (apiKey.length > API_KEY_MAX_LENGTH) {
      errors.apiKey = `API Key 不能超过 ${API_KEY_MAX_LENGTH} 个字符`
    }

    if (kind === 'embedding') {
      const trimmedDimensions = dimensions.trim()
      if (!trimmedDimensions) {
        errors.dimensions = '向量模型必须填写维度'
      } else if (!POSITIVE_INT_PATTERN.test(trimmedDimensions)) {
        errors.dimensions = `维度需为 ${DIMENSIONS_MIN}～${DIMENSIONS_MAX} 的整数`
      } else {
        const parsed = Number(trimmedDimensions)
        if (parsed < DIMENSIONS_MIN || parsed > DIMENSIONS_MAX) {
          errors.dimensions = `维度需为 ${DIMENSIONS_MIN}～${DIMENSIONS_MAX} 的整数`
        }
      }
    }

    return errors
  }

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (submitting) return
    setSubmitError(null)

    const errors = validate()
    setFieldErrors(errors)
    if (Object.keys(errors).length > 0) return

    const trimmedName = name.trim()
    const trimmedModel = model.trim()
    const trimmedBaseUrl = baseUrl.trim()
    const effectiveBaseUrl =
      trimmedBaseUrl || (provider === 'deepseek' ? DEFAULT_DEEPSEEK_BASE_URL : '')
    const effectiveDimensions = kind === 'embedding' ? Number(dimensions.trim()) : null

    setSubmitting(true)
    try {
      let saved: ModelConfig
      if (mode === 'create') {
        const payload: CreateModelConfigRequest = {
          name: trimmedName,
          kind,
          provider,
          // provider=deepseek 且未填写时可省略（后端补默认地址）
          ...(effectiveBaseUrl ? { baseUrl: effectiveBaseUrl } : {}),
          model: trimmedModel,
          apiKey,
          dimensions: effectiveDimensions,
          isDefault,
        }
        saved = await modelConfigsApi.create(payload)
      } else if (initial) {
        const payload: UpdateModelConfigRequest = {
          name: trimmedName,
          provider,
          baseUrl: effectiveBaseUrl,
          model: trimmedModel,
          // 留空表示不修改 API Key
          ...(apiKey ? { apiKey } : {}),
          dimensions: effectiveDimensions,
          isDefault,
        }
        saved = await modelConfigsApi.update(initial.id, payload)
      } else {
        throw new Error('缺少待编辑的模型配置')
      }
      onSaved(saved, mode)
    } catch (error) {
      setSubmitError(getErrorMessage(error, '保存失败，请稍后重试'))
    } finally {
      setSubmitting(false)
    }
  }

  const isEdit = mode === 'edit'

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!submitting) onOpenChange(next)
      }}
    >
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <DialogTitle>{isEdit ? '编辑模型配置' : '添加模型配置'}</DialogTitle>
          <DialogDescription>
            API Key 仅提交给后端加密存储，之后只展示掩码（末 4 位）。
          </DialogDescription>
        </DialogHeader>

        <form id="model-config-form" className="space-y-4" onSubmit={(event) => void handleSubmit(event)} noValidate>
          <Field label="名称" htmlFor="model-config-name" error={fieldErrors.name}>
            <Input
              id="model-config-name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              placeholder="例如：DeepSeek 对话"
              maxLength={NAME_MAX_LENGTH}
              disabled={submitting}
              aria-invalid={Boolean(fieldErrors.name)}
            />
          </Field>

          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              label="类型"
              htmlFor="model-config-kind"
              hint={isEdit ? '创建后不可修改类型' : '向量模型用于知识库检索'}
            >
              <Select
                id="model-config-kind"
                value={kind}
                onChange={(event) => handleKindChange(event.target.value as ModelKind)}
                disabled={isEdit || submitting}
              >
                <option value="chat">{MODEL_KIND_LABEL.chat}（chat）</option>
                <option value="embedding">{MODEL_KIND_LABEL.embedding}（embedding）</option>
              </Select>
            </Field>

            <Field
              label="供应商"
              htmlFor="model-config-provider"
              hint={kind === 'embedding' ? '向量模型仅支持 OpenAI 兼容协议' : undefined}
            >
              <Select
                id="model-config-provider"
                value={provider}
                onChange={(event) => setProvider(event.target.value as ModelProvider)}
                disabled={providerLocked || submitting}
              >
                {providerOptions.map((option) => (
                  <option key={option} value={option}>
                    {MODEL_PROVIDER_LABEL[option]}（{option}）
                  </option>
                ))}
              </Select>
            </Field>
          </div>

          <Field
            label="模型名称"
            htmlFor="model-config-model"
            error={fieldErrors.model}
            hint={`例如 deepseek-chat、text-embedding-3-small（最多 ${MODEL_MAX_LENGTH} 字符）`}
          >
            <Input
              id="model-config-model"
              value={model}
              onChange={(event) => setModel(event.target.value)}
              placeholder="请输入模型名称"
              disabled={submitting}
              aria-invalid={Boolean(fieldErrors.model)}
            />
          </Field>

          <Field
            label="Base URL"
            htmlFor="model-config-base-url"
            error={fieldErrors.baseUrl}
            hint={
              provider === 'deepseek'
                ? `可留空，默认使用 ${DEFAULT_DEEPSEEK_BASE_URL}`
                : '以 http:// 或 https:// 开头，最多 255 字符'
            }
          >
            <Input
              id="model-config-base-url"
              value={baseUrl}
              onChange={(event) => setBaseUrl(event.target.value)}
              placeholder={
                provider === 'deepseek'
                  ? DEFAULT_DEEPSEEK_BASE_URL
                  : 'https://api.example.com/v1'
              }
              autoComplete="off"
              spellCheck={false}
              disabled={submitting}
              aria-invalid={Boolean(fieldErrors.baseUrl)}
            />
          </Field>

          <Field
            label={isEdit ? 'API Key（留空表示不修改）' : 'API Key'}
            htmlFor="model-config-api-key"
            error={fieldErrors.apiKey}
            hint={
              isEdit && initial
                ? `当前密钥：${initial.apiKeyMasked}（留空表示不修改，填写则替换）`
                : '仅提交给后端加密存储，之后只展示掩码，不会写回前端存储'
            }
          >
            <Input
              id="model-config-api-key"
              type="password"
              autoComplete="new-password"
              value={apiKey}
              onChange={(event) => setApiKey(event.target.value)}
              placeholder={isEdit && initial ? initial.apiKeyMasked : '请输入 API Key'}
              disabled={submitting}
              aria-invalid={Boolean(fieldErrors.apiKey)}
            />
          </Field>

          {kind === 'embedding' ? (
            <Field
              label="向量维度（dimensions）"
              htmlFor="model-config-dimensions"
              error={fieldErrors.dimensions}
              hint={`必填，${DIMENSIONS_MIN}～${DIMENSIONS_MAX} 的整数，需与模型输出维度一致`}
            >
              <Input
                id="model-config-dimensions"
                type="number"
                inputMode="numeric"
                min={DIMENSIONS_MIN}
                max={DIMENSIONS_MAX}
                step={1}
                value={dimensions}
                onChange={(event) => setDimensions(event.target.value)}
                placeholder="例如 1024"
                disabled={submitting}
                aria-invalid={Boolean(fieldErrors.dimensions)}
              />
            </Field>
          ) : null}

          <div className="flex items-center justify-between rounded-md border px-3 py-2.5">
            <div className="space-y-0.5">
              <Label htmlFor="model-config-default">设为默认配置</Label>
              <p className="text-xs text-muted-foreground">
                同类型（{MODEL_KIND_LABEL[kind]}）只能有一个默认配置，自动替换原默认项
              </p>
            </div>
            <Switch
              id="model-config-default"
              checked={isDefault}
              onCheckedChange={setIsDefault}
              disabled={submitting}
            />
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
          <Button type="submit" form="model-config-form" disabled={submitting}>
            {submitting ? <Loader2 className="animate-spin" /> : null}
            {submitting ? '保存中…' : '保存'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
