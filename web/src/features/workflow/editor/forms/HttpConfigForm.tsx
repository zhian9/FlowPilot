import { useMemo, useState } from 'react'

import { Select } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import {
  DEFINITION_LIMITS,
  HTTP_BODY_TYPES,
  HTTP_METHODS,
  type HttpBodyType,
  type HttpMethod,
  type KeyValueItem,
  type VariableGroup,
} from '@/features/workflow/definition'

import { useEditorStore } from '../store'
import { TemplateField } from '../TemplateField'
import { Field, KeyValueEditor, Section } from './common'

interface HttpConfigFormProps {
  nodeId: string
  config: Record<string, unknown>
  variables: VariableGroup[]
}

const BODY_TYPE_LABELS: Record<HttpBodyType, string> = {
  none: '无请求体（none）',
  json: 'JSON（json）',
  text: '文本（text）',
  form: '表单（form）',
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function toKeyValueItems(raw: unknown): KeyValueItem[] {
  if (!Array.isArray(raw)) return []
  return raw.filter(isRecord).map((item) => ({
    key: typeof item.key === 'string' ? item.key : '',
    value: typeof item.value === 'string' ? item.value : '',
  }))
}

function validateHeaderKey(key: string): string | null {
  const trimmed = key.trim()
  if (!trimmed) return 'key 必填'
  if (trimmed.length > DEFINITION_LIMITS.MAX_HTTP_KEY_LENGTH) {
    return `key 不能超过 ${DEFINITION_LIMITS.MAX_HTTP_KEY_LENGTH} 字符`
  }
  if ((DEFINITION_LIMITS.FORBIDDEN_HTTP_HEADERS as readonly string[]).includes(trimmed.toLowerCase())) {
    return `不允许设置 ${trimmed} 请求头`
  }
  return null
}

function validateQueryKey(key: string): string | null {
  const trimmed = key.trim()
  if (!trimmed) return 'key 必填'
  if (trimmed.length > DEFINITION_LIMITS.MAX_HTTP_KEY_LENGTH) {
    return `key 不能超过 ${DEFINITION_LIMITS.MAX_HTTP_KEY_LENGTH} 字符`
  }
  return null
}

/** JSON 请求体编辑器：保留原始文本便于编辑，只有合法 JSON 时才写回配置。 */
function JsonBodyEditor({
  initialValue,
  onChange,
  testId = 'http-body-json',
}: {
  initialValue: unknown
  onChange: (value: unknown) => void
  testId?: string
}) {
  const [text, setText] = useState(() => {
    try {
      return JSON.stringify(initialValue ?? {}, null, 2)
    } catch {
      return '{}'
    }
  })
  const [error, setError] = useState<string | null>(null)

  return (
    <div className="space-y-1">
      <Textarea
        value={text}
        rows={6}
        onChange={(event) => {
          const next = event.target.value
          setText(next)
          if (next.trim() === '') {
            setError('JSON 请求体不能为空')
            return
          }
          try {
            const parsed: unknown = JSON.parse(next)
            setError(null)
            onChange(parsed)
          } catch {
            setError('JSON 格式不正确，修改尚未写入配置')
          }
        }}
        className="font-mono text-xs"
        placeholder='{"key": "{{ start_1.question }}"}'
        data-testid={testId}
        aria-invalid={Boolean(error)}
      />
      {error ? (
        <p className="text-xs text-destructive">{error}</p>
      ) : (
        <p className="text-xs text-muted-foreground">任意 JSON 值；字符串叶子中可使用 {'{{ 变量 }}'} 模板</p>
      )}
    </div>
  )
}

export interface HttpConfigFieldsProps {
  config: Record<string, unknown>
  patchConfig: (patch: Record<string, unknown>) => void
  variables: VariableGroup[]
  /** 控件 id 前缀（默认 http，与 http 节点原有测试选择器一致） */
  idPrefix?: string
  /** data-testid 前缀（默认 http） */
  testIdPrefix?: string
  /** JSON 请求体编辑器重置键（切换节点/工具时用） */
  resetKey?: string
}

/** http 表单字段（workflow-engine.md 4.5）；http 节点与 agent 的 http 工具共用。 */
export function HttpConfigFields({
  config,
  patchConfig,
  variables,
  idPrefix = 'http',
  testIdPrefix = 'http',
  resetKey = 'http',
}: HttpConfigFieldsProps) {

  const method = (typeof config.method === 'string' && (HTTP_METHODS as readonly string[]).includes(config.method)
    ? config.method
    : 'GET') as HttpMethod
  const url = typeof config.url === 'string' ? config.url : ''
  const bodyType = (
    typeof config.bodyType === 'string' && (HTTP_BODY_TYPES as readonly string[]).includes(config.bodyType)
      ? config.bodyType
      : 'none'
  ) as HttpBodyType
  const failOnHttpError = config.failOnHttpError !== false

  const headers = useMemo(() => toKeyValueItems(config.headers), [config.headers])
  const query = useMemo(() => toKeyValueItems(config.query), [config.query])
  const formItems = useMemo(() => toKeyValueItems(config.body), [config.body])

  const urlError = (() => {
    const trimmed = url.trim()
    if (!trimmed) return '请填写 URL'
    if (!/^https?:\/\//.test(trimmed)) return 'URL 必须以 http:// 或 https:// 开头'
    return null
  })()

  const handleBodyTypeChange = (next: HttpBodyType) => {
    const body = next === 'none' ? null : next === 'json' ? {} : next === 'text' ? '' : []
    patchConfig({ bodyType: next, body })
  }

  return (
    <>
      <div className="grid grid-cols-[96px_1fr] gap-2">
        <Field label="方法" htmlFor={`${idPrefix}-method`}>
          <Select
            id={`${idPrefix}-method`}
            data-testid={`${testIdPrefix}-method`}
            value={method}
            onChange={(event) => patchConfig({ method: event.target.value as HttpMethod })}
          >
            {HTTP_METHODS.map((item) => (
              <option key={item} value={item}>
                {item}
              </option>
            ))}
          </Select>
        </Field>
        <Field
          label="URL（模板）"
          htmlFor={`${idPrefix}-url`}
          error={urlError}
          hint={urlError ? null : '必须以 http:// 或 https:// 开头，可插入变量'}
        >
          <TemplateField
            id={`${idPrefix}-url`}
            testId={`${testIdPrefix}-url`}
            value={url}
            onChange={(value) => patchConfig({ url: value })}
            variables={variables}
            placeholder="https://api.example.com/orders/{{ start_1.orderId }}"
          />
        </Field>
      </div>

      <Field
        label="Headers"
        hint="key 为静态字符串（不能是 Host / Content-Length），value 为模板；最多 20 项"
      >
        <KeyValueEditor
          items={headers}
          onChange={(items) => patchConfig({ headers: items })}
          variables={variables}
          maxItems={DEFINITION_LIMITS.MAX_HTTP_HEADERS}
          addLabel="添加 Header"
          keyPlaceholder="Authorization"
          valuePlaceholder="Bearer {{ start_1.token }}"
          testIdPrefix={`${testIdPrefix}-header`}
          validateKey={validateHeaderKey}
        />
      </Field>

      <Field label="Query 参数" hint="key 为静态字符串，value 为模板；最多 20 项">
        <KeyValueEditor
          items={query}
          onChange={(items) => patchConfig({ query: items })}
          variables={variables}
          maxItems={DEFINITION_LIMITS.MAX_HTTP_QUERY}
          addLabel="添加 Query 参数"
          keyPlaceholder="detail"
          valuePlaceholder="true 或 {{ start_1.orderId }}"
          testIdPrefix={`${testIdPrefix}-query`}
          validateKey={validateQueryKey}
        />
      </Field>

      <Field label="请求体类型" htmlFor={`${idPrefix}-body-type`}>
        <Select
          id={`${idPrefix}-body-type`}
          data-testid={`${testIdPrefix}-body-type`}
          value={bodyType}
          onChange={(event) => handleBodyTypeChange(event.target.value as HttpBodyType)}
        >
          {HTTP_BODY_TYPES.map((item) => (
            <option key={item} value={item}>
              {BODY_TYPE_LABELS[item]}
            </option>
          ))}
        </Select>
      </Field>

      {bodyType === 'none' ? (
        <p className="text-xs text-muted-foreground">不发送请求体</p>
      ) : bodyType === 'json' ? (
        <Field label="JSON 请求体">
          <JsonBodyEditor
            key={`${resetKey}-json-body`}
            initialValue={config.body}
            onChange={(value) => patchConfig({ body: value })}
            testId={`${testIdPrefix}-body-json`}
          />
        </Field>
      ) : bodyType === 'text' ? (
        <Field label="文本请求体（模板）" htmlFor={`${idPrefix}-body-text`}>
          <TemplateField
            id={`${idPrefix}-body-text`}
            testId={`${testIdPrefix}-body-text`}
            value={typeof config.body === 'string' ? config.body : ''}
            onChange={(value) => patchConfig({ body: value })}
            variables={variables}
            multiline
            rows={4}
            placeholder="例如 {{ start_1.question }}"
          />
        </Field>
      ) : (
        <Field label="表单请求体（form）" hint="key 为静态字符串，value 为模板；最多 20 项">
          <KeyValueEditor
            items={formItems}
            onChange={(items) => patchConfig({ body: items })}
            variables={variables}
            maxItems={DEFINITION_LIMITS.MAX_HTTP_QUERY}
            addLabel="添加表单项"
            keyPlaceholder="field"
            valuePlaceholder="{{ start_1.question }}"
            testIdPrefix={`${testIdPrefix}-form`}
          />
        </Field>
      )}

      <div className="flex items-start justify-between gap-3 rounded-md border px-3 py-2.5">
        <div>
          <p className="text-sm font-medium">HTTP 错误视为节点失败</p>
          <p className="mt-0.5 text-xs text-muted-foreground">
            failOnHttpError=true 时状态码 ≥ 400 视为失败（429/5xx 可重试）；false 时由下游条件判断
          </p>
        </div>
        <Switch
          id={`${idPrefix}-fail-on-error`}
          data-testid={`${testIdPrefix}-fail-on-error`}
          checked={failOnHttpError}
          onCheckedChange={(checked) => patchConfig({ failOnHttpError: checked })}
        />
      </div>
    </>
  )
}

/** http 节点配置：method / url / headers / query / bodyType + body / failOnHttpError（workflow-engine.md 4.5）。 */
export function HttpConfigForm({ nodeId, config, variables }: HttpConfigFormProps) {
  const updateNode = useEditorStore((state) => state.updateNode)

  const patchConfig = (patch: Record<string, unknown>) => {
    updateNode(nodeId, { config: { ...config, ...patch } })
  }

  return (
    <Section title="HTTP 请求配置">
      <HttpConfigFields
        config={config}
        patchConfig={patchConfig}
        variables={variables}
        resetKey={nodeId}
      />
    </Section>
  )
}
