import type { StartInput } from '@/api'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import type { RunInputErrors, RunInputFormValue, RunInputFormValues } from '@/features/workflow/definition'
import { cn } from '@/lib/utils'

interface RunInputFormProps {
  inputs: StartInput[]
  values: RunInputFormValues
  errors: RunInputErrors
  onChange: (name: string, value: RunInputFormValue) => void
  disabled?: boolean
  /** 控件 id / data-testid 前缀，默认 run-input */
  idPrefix?: string
  className?: string
}

function placeholderFor(type: StartInput['type']): string {
  switch (type) {
    case 'string':
      return '请输入文本'
    case 'number':
      return '请输入数字'
    case 'object':
      return '{"key": "value"}'
    case 'array':
      return '["a", "b"]'
    case 'boolean':
      return ''
  }
}

/**
 * 运行输入表单：按 StartInput[] 动态渲染
 * string → 输入框；number → 数字输入；boolean → 开关；object / array → JSON 文本域。
 */
export function RunInputForm({
  inputs,
  values,
  errors,
  onChange,
  disabled = false,
  idPrefix = 'run-input',
  className,
}: RunInputFormProps) {
  if (inputs.length === 0) {
    return (
      <p className={cn('text-xs text-muted-foreground', className)}>
        开始节点未定义输入参数，可直接运行。
      </p>
    )
  }

  return (
    <div className={cn('space-y-3', className)}>
      {inputs.map((input) => {
        const fieldId = `${idPrefix}-${input.name}`
        const error = errors[input.name]
        const value = values[input.name]
        return (
          <div key={input.name} className="space-y-1.5">
            <Label htmlFor={fieldId} className="flex items-center gap-1">
              <span className="font-mono text-xs">{input.name}</span>
              {input.required ? <span className="text-destructive">*</span> : null}
              <span className="text-[11px] font-normal text-muted-foreground">
                {input.type}
                {!input.required ? ' · 可选' : ''}
              </span>
            </Label>

            {input.type === 'boolean' ? (
              <div className="flex items-center gap-2">
                <Switch
                  id={fieldId}
                  data-testid={fieldId}
                  checked={value === true}
                  onCheckedChange={(checked) => onChange(input.name, checked)}
                  disabled={disabled}
                />
                <span className="text-xs text-muted-foreground">{value === true ? 'true' : 'false'}</span>
              </div>
            ) : input.type === 'object' || input.type === 'array' ? (
              <Textarea
                id={fieldId}
                data-testid={fieldId}
                value={typeof value === 'string' ? value : ''}
                onChange={(event) => onChange(input.name, event.target.value)}
                placeholder={placeholderFor(input.type)}
                rows={3}
                disabled={disabled}
                className="font-mono text-xs"
                aria-invalid={Boolean(error)}
              />
            ) : (
              <Input
                id={fieldId}
                data-testid={fieldId}
                type={input.type === 'number' ? 'number' : 'text'}
                step={input.type === 'number' ? 'any' : undefined}
                value={typeof value === 'string' ? value : ''}
                onChange={(event) => onChange(input.name, event.target.value)}
                placeholder={placeholderFor(input.type)}
                disabled={disabled}
                aria-invalid={Boolean(error)}
              />
            )}

            {error ? (
              <p className="text-xs text-destructive" data-testid={`${fieldId}-error`}>
                {error}
              </p>
            ) : input.description ? (
              <p className="text-xs text-muted-foreground">{input.description}</p>
            ) : null}
          </div>
        )
      })}
    </div>
  )
}
