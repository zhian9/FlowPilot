import { Braces } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import {
  findTemplateIssues,
  type VariableGroup,
  type VariableOption,
} from '@/features/workflow/definition'
import { cn } from '@/lib/utils'

interface TemplateFieldProps {
  id?: string
  value: string
  onChange: (value: string) => void
  /** 可插入的变量分组（按当前节点的祖先节点计算）；省略时不显示变量选择器 */
  variables?: VariableGroup[]
  multiline?: boolean
  rows?: number
  placeholder?: string
  disabled?: boolean
  testId?: string
  inputClassName?: string
}

/** 在光标位置插入变量引用，并在 React 更新后恢复光标位置。 */
function insertAtCursor(
  element: HTMLInputElement | HTMLTextAreaElement | null,
  currentValue: string,
  insertText: string,
): { value: string; caret: number } {
  const start = element?.selectionStart ?? currentValue.length
  const end = element?.selectionEnd ?? currentValue.length
  return {
    value: currentValue.slice(0, start) + insertText + currentValue.slice(end),
    caret: start + insertText.length,
  }
}

/**
 * 模板输入框：
 * - 单行 / 多行；
 * - 附带变量选择器（选择后插入 `{{ 节点ID.字段 }}` 到光标处，整串引用与插值都支持）；
 * - 实时做模板语法提示（仅提示，不阻断输入，服务端校验为准）。
 */
export function TemplateField({
  id,
  value,
  onChange,
  variables,
  multiline = false,
  rows = 3,
  placeholder,
  disabled = false,
  testId,
  inputClassName,
}: TemplateFieldProps) {
  const inputRef = useRef<HTMLInputElement | HTMLTextAreaElement | null>(null)
  const [pickerOpen, setPickerOpen] = useState(false)
  const issues = useMemo(() => findTemplateIssues(value), [value])
  const hasVariables = Boolean(variables && variables.some((group) => group.options.length > 0))

  const handleInsert = (option: VariableOption) => {
    if (option.disabledReason) return
    const text = `{{ ${option.ref} }}`
    const result = insertAtCursor(inputRef.current, value, text)
    onChange(result.value)
    setPickerOpen(false)
    window.requestAnimationFrame(() => {
      const node = inputRef.current
      if (node) {
        node.focus()
        node.setSelectionRange(result.caret, result.caret)
      }
    })
  }

  return (
    <div className="space-y-1.5">
      {multiline ? (
        <Textarea
          id={id}
          data-testid={testId}
          ref={(element) => {
            inputRef.current = element
          }}
          value={value}
          rows={rows}
          placeholder={placeholder}
          disabled={disabled}
          onChange={(event) => onChange(event.target.value)}
          className={cn('font-mono text-xs leading-5', inputClassName)}
        />
      ) : (
        <Input
          id={id}
          data-testid={testId}
          ref={(element) => {
            inputRef.current = element
          }}
          value={value}
          placeholder={placeholder}
          disabled={disabled}
          onChange={(event) => onChange(event.target.value)}
          className={cn('font-mono text-xs', inputClassName)}
        />
      )}

      {hasVariables ? (
        <div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => setPickerOpen((open) => !open)}
            disabled={disabled}
            aria-expanded={pickerOpen}
            data-testid={testId ? `${testId}-picker-toggle` : undefined}
          >
            <Braces />
            插入变量
          </Button>

          {pickerOpen ? (
            <div
              className="mt-1.5 max-h-56 space-y-2 overflow-y-auto rounded-md border bg-popover p-2 shadow-sm"
              data-testid={testId ? `${testId}-picker` : undefined}
            >
              {variables?.map((group) => (
                <div key={group.key}>
                  <p className="mb-1 text-[11px] font-medium text-muted-foreground">{group.label}</p>
                  <div className="flex flex-wrap gap-1">
                    {group.options.map((option) => (
                      <button
                        key={option.ref}
                        type="button"
                        disabled={Boolean(option.disabledReason)}
                        title={option.disabledReason ?? `插入 ${option.ref}`}
                        data-testid={`variable-option-${option.ref}`}
                        onClick={() => handleInsert(option)}
                        className={cn(
                          'rounded border px-1.5 py-0.5 font-mono text-[11px] transition-colors',
                          option.disabledReason
                            ? 'cursor-not-allowed border-dashed text-muted-foreground/60 line-through'
                            : 'bg-background hover:border-primary/50 hover:bg-accent',
                        )}
                      >
                        {option.ref}
                      </button>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          ) : null}
        </div>
      ) : null}

      {issues.length > 0 ? (
        <div className="space-y-0.5">
          {issues.map((issue) => (
            <p key={issue} className="text-xs text-amber-600 dark:text-amber-400">
              模板提示：{issue}
            </p>
          ))}
        </div>
      ) : null}
    </div>
  )
}
