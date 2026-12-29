import { Plus, Trash2 } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { cn } from '@/lib/utils'

import { TemplateField } from '../TemplateField'
import type { VariableGroup } from '../../definition'

interface NumberInputProps {
  id?: string
  value: number | undefined
  onChange: (value: number | undefined) => void
  min?: number
  max?: number
  step?: number | 'any'
  placeholder?: string
  disabled?: boolean
  className?: string
  testId?: string
}

/**
 * 数字输入：内部保留用户输入的原始文本，仅在能解析为有限数字时回写 store；
 * 空字符串表示"未设置"（使用默认值或被省略）。
 */
export function NumberInput({
  id,
  value,
  onChange,
  min,
  max,
  step,
  placeholder,
  disabled = false,
  className,
  testId,
}: NumberInputProps) {
  const [text, setText] = useState(value !== undefined ? String(value) : '')

  // 外部值变化（如切换节点、重置）时同步显示
  useEffect(() => {
    setText((current) => {
      if (current.trim() === '') {
        return value === undefined ? current : String(value)
      }
      const parsed = Number(current)
      if (value === undefined) return ''
      return Number.isFinite(parsed) && parsed === value ? current : String(value)
    })
  }, [value])

  const handleChange = (next: string) => {
    setText(next)
    const trimmed = next.trim()
    if (trimmed === '') {
      onChange(undefined)
      return
    }
    const parsed = Number(trimmed)
    if (Number.isFinite(parsed)) {
      onChange(parsed)
    }
  }

  return (
    <Input
      id={id}
      data-testid={testId}
      type="number"
      inputMode="decimal"
      value={text}
      min={min}
      max={max}
      step={step}
      placeholder={placeholder}
      disabled={disabled}
      onChange={(event) => handleChange(event.target.value)}
      className={cn('tabular-nums', className)}
    />
  )
}

export interface NumberRule {
  min?: number
  max?: number
  integer?: boolean
  label: string
}

/** 校验数字字段的取值范围，返回可读提示（合法或未设置时返回 null）。 */
export function getNumberHint(value: number | undefined, rule: NumberRule): string | null {
  if (value === undefined) return null
  if (!Number.isFinite(value)) return `${rule.label}需为合法数字`
  if (rule.integer && !Number.isInteger(value)) {
    return `${rule.label}需为${rule.min !== undefined && rule.max !== undefined ? ` ${rule.min}～${rule.max} 的` : ''}整数`
  }
  if ((rule.min !== undefined && value < rule.min) || (rule.max !== undefined && value > rule.max)) {
    if (rule.min !== undefined && rule.max !== undefined) {
      return `${rule.label}需在 ${rule.min}～${rule.max} 之间`
    }
    if (rule.min !== undefined) return `${rule.label}不能小于 ${rule.min}`
    return `${rule.label}不能大于 ${rule.max}`
  }
  return null
}

interface FieldProps {
  label: string
  htmlFor?: string
  hint?: string | null
  error?: string | null
  optional?: boolean
  children: ReactNode
}

/** 表单字段：label + 控件 + 错误（优先）/提示。 */
export function Field({ label, htmlFor, hint, error, optional, children }: FieldProps) {
  return (
    <div className="space-y-1.5">
      <Label htmlFor={htmlFor} className="text-xs">
        {label}
        {optional ? <span className="ml-1 font-normal text-muted-foreground">（可选）</span> : null}
      </Label>
      {children}
      {error ? (
        <p className="text-xs text-destructive">{error}</p>
      ) : hint ? (
        <p className="text-xs text-muted-foreground">{hint}</p>
      ) : null}
    </div>
  )
}

interface SectionProps {
  title: string
  description?: string
  extra?: ReactNode
  children: ReactNode
}

/** 配置分组标题。 */
export function Section({ title, description, extra, children }: SectionProps) {
  return (
    <section className="space-y-3 border-t pt-4 first:border-t-0 first:pt-0">
      <div className="flex items-start justify-between gap-2">
        <div>
          <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">{title}</h3>
          {description ? <p className="mt-1 text-[11px] text-muted-foreground">{description}</p> : null}
        </div>
        {extra ? <div className="shrink-0 text-[11px] text-muted-foreground">{extra}</div> : null}
      </div>
      {children}
    </section>
  )
}

interface KeyValueEditorProps {
  items: { key: string; value: string }[]
  onChange: (items: { key: string; value: string }[]) => void
  variables?: VariableGroup[]
  maxItems: number
  addLabel: string
  keyPlaceholder?: string
  valuePlaceholder?: string
  testIdPrefix: string
  /** 校验 key 的额外规则（例如禁止 Host / Content-Length）；返回错误文本或 null */
  validateKey?: (key: string) => string | null
}

/** headers / query / form 的键值列表编辑器（key 为静态字符串，value 为模板）。 */
export function KeyValueEditor({
  items,
  onChange,
  variables,
  maxItems,
  addLabel,
  keyPlaceholder = 'key',
  valuePlaceholder = 'value（支持 {{ 变量 }}）',
  testIdPrefix,
  validateKey,
}: KeyValueEditorProps) {
  const patchItem = (index: number, patch: Partial<{ key: string; value: string }>) => {
    onChange(items.map((item, i) => (i === index ? { ...item, ...patch } : item)))
  }
  const removeItem = (index: number) => {
    onChange(items.filter((_, i) => i !== index))
  }

  return (
    <div className="space-y-2">
      {items.length === 0 ? (
        <p className="text-xs text-muted-foreground">未配置</p>
      ) : (
        <div className="space-y-2">
          {items.map((item, index) => {
            const keyError = validateKey ? validateKey(item.key) : null
            return (
              <div key={index} className="rounded-md border p-2">
                <div className="flex items-start gap-1.5">
                  <div className="min-w-0 flex-1 space-y-1">
                    <Input
                      value={item.key}
                      placeholder={keyPlaceholder}
                      onChange={(event) => patchItem(index, { key: event.target.value })}
                      className="h-8 font-mono text-xs"
                      data-testid={`${testIdPrefix}-key-${index}`}
                      aria-invalid={Boolean(keyError)}
                    />
                    {keyError ? <p className="text-[11px] text-destructive">{keyError}</p> : null}
                  </div>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="h-8 w-8 shrink-0 text-muted-foreground hover:text-destructive"
                    onClick={() => removeItem(index)}
                    title="删除"
                    data-testid={`${testIdPrefix}-remove-${index}`}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </Button>
                </div>
                <div className="mt-1.5">
                  <TemplateField
                    value={item.value}
                    onChange={(value) => patchItem(index, { value })}
                    variables={variables}
                    placeholder={valuePlaceholder}
                    testId={`${testIdPrefix}-value-${index}`}
                  />
                </div>
              </div>
            )
          })}
        </div>
      )}
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => onChange([...items, { key: '', value: '' }])}
        disabled={items.length >= maxItems}
        data-testid={`${testIdPrefix}-add`}
      >
        <Plus />
        {addLabel}
        <span className="text-[11px] text-muted-foreground">
          {items.length}/{maxItems}
        </span>
      </Button>
    </div>
  )
}
