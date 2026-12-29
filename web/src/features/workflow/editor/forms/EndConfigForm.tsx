import { Plus, Trash2 } from 'lucide-react'
import { useMemo } from 'react'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  DEFINITION_LIMITS,
  START_INPUT_NAME_PATTERN,
  type EndOutputDef,
  type VariableGroup,
} from '@/features/workflow/definition'

import { useEditorStore } from '../store'
import { TemplateField } from '../TemplateField'
import { Field, Section } from './common'

interface EndConfigFormProps {
  nodeId: string
  config: Record<string, unknown>
  variables: VariableGroup[]
}

function toOutputs(raw: unknown): EndOutputDef[] {
  if (!Array.isArray(raw)) return []
  return raw
    .filter((item): item is Record<string, unknown> => typeof item === 'object' && item !== null)
    .map((item) => ({
      name: typeof item.name === 'string' ? item.name : '',
      value: typeof item.value === 'string' ? item.value : '',
    }))
}

/** end 节点配置：outputs（name + 模板 value），1～20 项。 */
export function EndConfigForm({ nodeId, config, variables }: EndConfigFormProps) {
  const updateNode = useEditorStore((state) => state.updateNode)
  const outputs = useMemo(() => toOutputs(config.outputs), [config.outputs])

  const setOutputs = (next: EndOutputDef[]) => {
    updateNode(nodeId, { config: { ...config, outputs: next } })
  }
  const patchOutput = (index: number, patch: Partial<EndOutputDef>) => {
    setOutputs(outputs.map((item, i) => (i === index ? { ...item, ...patch } : item)))
  }
  const removeOutput = (index: number) => {
    setOutputs(outputs.filter((_, i) => i !== index))
  }
  const addOutput = () => {
    let n = outputs.length + 1
    const existing = new Set(outputs.map((item) => item.name))
    while (existing.has(`output_${n}`)) n += 1
    setOutputs([...outputs, { name: `output_${n}`, value: '' }])
  }

  return (
    <Section
      title="输出映射"
      description="运行输出取第一个成功执行的结束节点；值只能引用祖先节点，且结束节点只能引用支配它的节点（如本分支内节点、分支前的节点）"
      extra={`${outputs.length}/${DEFINITION_LIMITS.MAX_END_OUTPUTS}`}
    >
      {outputs.length === 0 ? <p className="text-xs text-destructive">至少需要 1 个输出</p> : null}

      <div className="space-y-3">
        {outputs.map((output, index) => {
          const nameError = (() => {
            if (!output.name) return '请输入输出名'
            if (!START_INPUT_NAME_PATTERN.test(output.name)) {
              return '需以字母或下划线开头，仅含字母、数字、下划线，最多 32 字符'
            }
            if (outputs.some((other, i) => i !== index && other.name === output.name)) return '输出名重复'
            return null
          })()

          return (
            <div key={index} className="space-y-2 rounded-md border p-2.5" data-testid={`end-output-${index}`}>
              <div className="flex items-start gap-1.5">
                <div className="min-w-0 flex-1">
                  <Field label="输出名" htmlFor={`end-output-name-${index}`} error={nameError}>
                    <Input
                      id={`end-output-name-${index}`}
                      data-testid={`end-output-name-${index}`}
                      value={output.name}
                      onChange={(event) => patchOutput(index, { name: event.target.value })}
                      placeholder="例如 answer"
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
                  onClick={() => removeOutput(index)}
                  disabled={outputs.length <= 1}
                  title={outputs.length <= 1 ? '至少保留 1 个输出' : '删除输出'}
                  data-testid={`end-output-remove-${index}`}
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </Button>
              </div>

              <Field
                label="值（模板）"
                htmlFor={`end-output-value-${index}`}
                hint="整串为单个引用时保留原始类型（如 {{ llm_1.text }}）；可插入变量或混合文本"
                error={output.value.trim() === '' ? '请填写输出值模板' : null}
              >
                <TemplateField
                  id={`end-output-value-${index}`}
                  testId={`end-output-value-${index}`}
                  value={output.value}
                  onChange={(value) => patchOutput(index, { value })}
                  variables={variables}
                  placeholder="例如 {{ llm_1.text }}"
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
        onClick={addOutput}
        disabled={outputs.length >= DEFINITION_LIMITS.MAX_END_OUTPUTS}
        data-testid="end-add-output"
      >
        <Plus />
        添加输出
      </Button>
    </Section>
  )
}
