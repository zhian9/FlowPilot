import { Textarea } from '@/components/ui/textarea'
import { DEFINITION_LIMITS, type VariableGroup } from '@/features/workflow/definition'

import { useEditorStore } from '../store'
import { TemplateField } from '../TemplateField'
import { Field, Section } from './common'

interface CodeConfigFormProps {
  nodeId: string
  config: Record<string, unknown>
  variables: VariableGroup[]
}

/**
 * code 节点配置：input 模板（必填，≤ 2000）+ code 函数体源码（非模板，必填且 trim 非空，≤ 4000）
 * 见 workflow-engine.md 4.10 与 ADR-0009。
 */
export function CodeConfigForm({ nodeId, config, variables }: CodeConfigFormProps) {
  const updateNode = useEditorStore((state) => state.updateNode)

  const patchConfig = (patch: Record<string, unknown>) => {
    updateNode(nodeId, { config: { ...config, ...patch } })
  }

  const input = typeof config.input === 'string' ? config.input : ''
  const code = typeof config.code === 'string' ? config.code : ''

  const inputError =
    input.length > DEFINITION_LIMITS.MAX_TEMPLATE_LENGTH
      ? `input 不能超过 ${DEFINITION_LIMITS.MAX_TEMPLATE_LENGTH} 字符`
      : input.trim() === ''
        ? '请填写输入（input）模板'
        : null

  const codeError =
    code.trim() === ''
      ? '请填写代码（code）'
      : code.length > DEFINITION_LIMITS.MAX_CODE_SOURCE_LENGTH
        ? `code 不能超过 ${DEFINITION_LIMITS.MAX_CODE_SOURCE_LENGTH} 字符`
        : null

  const lineCount = code === '' ? 0 : code.split('\n').length

  return (
    <Section title="代码执行配置">
      <Field
        label="输入（input）"
        htmlFor="code-input"
        error={inputError}
        hint={`模板，必填，最多 ${DEFINITION_LIMITS.MAX_TEMPLATE_LENGTH} 字符；求值结果作为脚本全局变量 input 传入（整串引用保留原始类型）`}
      >
        <TemplateField
          id="code-input"
          testId="code-input"
          value={input}
          onChange={(value) => patchConfig({ input: value })}
          variables={variables}
          multiline
          rows={3}
          placeholder="例如 {{ json_1.value }} 或 {{ start_1.query }}"
        />
      </Field>

      <Field
        label="代码（code，JavaScript 函数体）"
        htmlFor="code-code"
        error={codeError}
        hint="ES5.1 函数体，使用全局 input 并 return JSON 可序列化值；禁止 eval/Function/fetch/require/timers 等宿主机能力；非模板，不支持 {{ }} 插值"
      >
        <Textarea
          id="code-code"
          data-testid="code-code"
          value={code}
          rows={12}
          placeholder={'// 例如：\nvar data = JSON.parse(input);\nreturn { count: data.items.length };'}
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
          className="font-mono text-xs leading-5"
          onChange={(event) => patchConfig({ code: event.target.value })}
          aria-invalid={Boolean(codeError)}
        />
        <p className="text-right text-[11px] text-muted-foreground" data-testid="code-source-meta">
          {lineCount} 行 · {code.length}/{DEFINITION_LIMITS.MAX_CODE_SOURCE_LENGTH}
        </p>
      </Field>
    </Section>
  )
}
