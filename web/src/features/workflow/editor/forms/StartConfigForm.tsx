import { Plus, Trash2 } from 'lucide-react'
import { useMemo, useState } from 'react'

import { START_INPUT_TYPES, type StartInputType } from '@/api'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import {
  DEFINITION_LIMITS,
  START_INPUT_NAME_PATTERN,
  type StartInputDef,
} from '@/features/workflow/definition'

import { useEditorStore } from '../store'
import { Field, NumberInput, Section } from './common'

const TYPE_LABELS: Record<StartInputType, string> = {
  string: '文本（string）',
  number: '数字（number）',
  boolean: '布尔（boolean）',
  object: 'JSON 对象（object）',
  array: 'JSON 数组（array）',
}

interface StartConfigFormProps {
  nodeId: string
  config: Record<string, unknown>
}

function cleanInput(item: StartInputDef): StartInputDef {
  if (item.default !== undefined) return item
  const copy = { ...item }
  delete copy.default
  return copy
}

function toInputDefs(raw: unknown): StartInputDef[] {
  if (!Array.isArray(raw)) return []
  return raw
    .filter((item): item is Record<string, unknown> => typeof item === 'object' && item !== null)
    .map((item) => ({
      name: typeof item.name === 'string' ? item.name : '',
      type: (typeof item.type === 'string' && (START_INPUT_TYPES as readonly string[]).includes(item.type)
        ? item.type
        : 'string') as StartInputType,
      required: item.required === true,
      ...(item.default !== undefined ? { default: item.default } : {}),
      description: typeof item.description === 'string' ? item.description : '',
    }))
}

/** 默认值编辑器：按输入参数类型渲染对应控件（required 时由父组件禁用）。 */
function DefaultValueEditor({
  input,
  index,
  disabled,
  onChange,
}: {
  input: StartInputDef
  index: number
  disabled: boolean
  onChange: (value: unknown) => void
}) {
  const [jsonText, setJsonText] = useState(() =>
    input.default !== undefined && input.default !== null ? JSON.stringify(input.default) : '',
  )
  const [jsonError, setJsonError] = useState<string | null>(null)

  switch (input.type) {
    case 'string':
      return (
        <Input
          value={typeof input.default === 'string' ? input.default : ''}
          onChange={(event) => onChange(event.target.value)}
          disabled={disabled}
          placeholder="默认文本"
          data-testid={`start-input-default-${index}`}
        />
      )
    case 'number':
      return (
        <NumberInput
          value={typeof input.default === 'number' ? input.default : undefined}
          onChange={(value) => onChange(value)}
          disabled={disabled}
          placeholder="默认数字"
          step="any"
          testId={`start-input-default-${index}`}
        />
      )
    case 'boolean':
      return (
        <div className="flex items-center gap-2">
          <Switch
            checked={input.default === true}
            onCheckedChange={(checked) => onChange(checked)}
            disabled={disabled}
            data-testid={`start-input-default-${index}`}
          />
          <span className="text-xs text-muted-foreground">{input.default === true ? 'true' : 'false'}</span>
        </div>
      )
    case 'object':
    case 'array':
      return (
        <div className="space-y-1">
          <Textarea
            value={jsonText}
            onChange={(event) => {
              const next = event.target.value
              setJsonText(next)
              if (next.trim() === '') {
                setJsonError(null)
                onChange(undefined)
                return
              }
              try {
                const parsed: unknown = JSON.parse(next)
                const isObject = typeof parsed === 'object' && parsed !== null && !Array.isArray(parsed)
                if (input.type === 'object' && !isObject) {
                  setJsonError('默认值需为 JSON 对象（{...}）')
                  return
                }
                if (input.type === 'array' && !Array.isArray(parsed)) {
                  setJsonError('默认值需为 JSON 数组（[...]）')
                  return
                }
                setJsonError(null)
                onChange(parsed)
              } catch {
                setJsonError('JSON 格式不正确')
              }
            }}
            disabled={disabled}
            placeholder={input.type === 'object' ? '{"key": "value"}' : '["a", "b"]'}
            className="min-h-[56px] font-mono text-xs"
            data-testid={`start-input-default-${index}`}
          />
          {jsonError ? <p className="text-[11px] text-destructive">{jsonError}</p> : null}
        </div>
      )
  }
}

/** start 节点配置：inputs 列表（name / type / required / default / description）。 */
export function StartConfigForm({ nodeId, config }: StartConfigFormProps) {
  const updateNode = useEditorStore((state) => state.updateNode)
  const inputs = useMemo(() => toInputDefs(config.inputs), [config.inputs])

  const setInputs = (next: StartInputDef[]) => {
    updateNode(nodeId, { config: { ...config, inputs: next.map(cleanInput) } })
  }
  const patchInput = (index: number, patch: Partial<StartInputDef>) => {
    setInputs(inputs.map((item, i) => (i === index ? { ...item, ...patch } : item)))
  }
  const removeInput = (index: number) => {
    setInputs(inputs.filter((_, i) => i !== index))
  }
  const addInput = () => {
    let n = inputs.length + 1
    const existing = new Set(inputs.map((item) => item.name))
    while (existing.has(`input_${n}`)) n += 1
    setInputs([...inputs, { name: `input_${n}`, type: 'string', required: false, description: '' }])
  }

  return (
    <Section
      title="输入参数"
      description="工作流运行前由使用者填写的参数，1～20 项"
      extra={`${inputs.length}/${DEFINITION_LIMITS.MAX_START_INPUTS}`}
    >
      {inputs.length === 0 ? (
        <p className="text-xs text-destructive">至少需要 1 个输入参数</p>
      ) : null}

      <div className="space-y-3">
        {inputs.map((input, index) => {
          const nameError = (() => {
            if (!input.name) return '请输入参数名'
            if (!START_INPUT_NAME_PATTERN.test(input.name)) {
              return '需以字母或下划线开头，仅含字母、数字、下划线，最多 32 字符'
            }
            if (input.name === 'run') return '不能使用保留名 run'
            if (inputs.some((other, i) => i !== index && other.name === input.name)) return '参数名重复'
            return null
          })()

          return (
            <div key={index} className="space-y-2.5 rounded-md border p-2.5" data-testid={`start-input-${index}`}>
              <div className="flex items-start gap-1.5">
                <div className="min-w-0 flex-1 space-y-2">
                  <Field label="参数名" htmlFor={`start-input-name-${index}`} error={nameError}>
                    <Input
                      id={`start-input-name-${index}`}
                      data-testid={`start-input-name-${index}`}
                      value={input.name}
                      onChange={(event) => patchInput(index, { name: event.target.value })}
                      placeholder="例如 question"
                      className="font-mono text-xs"
                      aria-invalid={Boolean(nameError)}
                    />
                  </Field>
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="mt-6 h-8 w-8 shrink-0 text-muted-foreground hover:text-destructive"
                  onClick={() => removeInput(index)}
                  disabled={inputs.length <= 1}
                  title={inputs.length <= 1 ? '至少保留 1 个输入参数' : '删除参数'}
                  data-testid={`start-input-remove-${index}`}
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </Button>
              </div>

              <div className="grid grid-cols-2 gap-2">
                <Field label="类型" htmlFor={`start-input-type-${index}`}>
                  <Select
                    id={`start-input-type-${index}`}
                    data-testid={`start-input-type-${index}`}
                    value={input.type}
                    onChange={(event) =>
                      patchInput(index, { type: event.target.value as StartInputType, default: undefined })
                    }
                  >
                    {START_INPUT_TYPES.map((type) => (
                      <option key={type} value={type}>
                        {TYPE_LABELS[type]}
                      </option>
                    ))}
                  </Select>
                </Field>
                <div className="space-y-1.5">
                  <span className="text-xs font-medium">必填</span>
                  <div className="flex h-9 items-center gap-2">
                    <Switch
                      id={`start-input-required-${index}`}
                      data-testid={`start-input-required-${index}`}
                      checked={input.required}
                      onCheckedChange={(checked) =>
                        patchInput(
                          index,
                          checked ? { required: true, default: undefined } : { required: false },
                        )
                      }
                    />
                    <span className="text-xs text-muted-foreground">{input.required ? '是' : '否'}</span>
                  </div>
                </div>
              </div>

              <Field
                label="默认值"
                hint={
                  input.required
                    ? '必填参数不能设置默认值'
                    : '可选；未填写时运行输入必须由使用者提供'
                }
              >
                <DefaultValueEditor
                  key={`${index}-${input.type}`}
                  input={input}
                  index={index}
                  disabled={input.required}
                  onChange={(value) => patchInput(index, { default: value })}
                />
              </Field>

              <Field label="描述" htmlFor={`start-input-description-${index}`} optional>
                <Input
                  id={`start-input-description-${index}`}
                  data-testid={`start-input-description-${index}`}
                  value={input.description}
                  maxLength={DEFINITION_LIMITS.MAX_INPUT_DESCRIPTION_LENGTH}
                  onChange={(event) => patchInput(index, { description: event.target.value })}
                  placeholder="作为运行表单的输入提示（≤200 字符）"
                />
              </Field>
            </div>
          )
        })}
      </div>

      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={addInput}
        disabled={inputs.length >= DEFINITION_LIMITS.MAX_START_INPUTS}
        data-testid="start-add-input"
      >
        <Plus />
        添加输入参数
      </Button>
    </Section>
  )
}
