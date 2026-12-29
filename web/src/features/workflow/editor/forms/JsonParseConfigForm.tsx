import { Input } from '@/components/ui/input'
import { DEFINITION_LIMITS, JSON_PARSE_PATH_PATTERN, type VariableGroup } from '@/features/workflow/definition'

import { useEditorStore } from '../store'
import { TemplateField } from '../TemplateField'
import { Field, Section } from './common'

interface JsonParseConfigFormProps {
  nodeId: string
  config: Record<string, unknown>
  variables: VariableGroup[]
}

/**
 * json_parse 节点配置：input 模板（必填，≤ 2000）+ 静态 path（可空，≤ 200）
 * 见 workflow-engine.md 4.8。
 */
export function JsonParseConfigForm({ nodeId, config, variables }: JsonParseConfigFormProps) {
  const updateNode = useEditorStore((state) => state.updateNode)

  const patchConfig = (patch: Record<string, unknown>) => {
    updateNode(nodeId, { config: { ...config, ...patch } })
  }

  const input = typeof config.input === 'string' ? config.input : ''
  const path = typeof config.path === 'string' ? config.path : ''

  const inputError =
    input.length > DEFINITION_LIMITS.MAX_TEMPLATE_LENGTH
      ? `input 不能超过 ${DEFINITION_LIMITS.MAX_TEMPLATE_LENGTH} 字符`
      : input.trim() === ''
        ? '请填写 JSON 输入（模板）'
        : null

  const pathError =
    path.length > DEFINITION_LIMITS.MAX_JSON_PARSE_PATH_LENGTH
      ? `path 不能超过 ${DEFINITION_LIMITS.MAX_JSON_PARSE_PATH_LENGTH} 字符`
      : path !== '' && !JSON_PARSE_PATH_PATTERN.test(path)
        ? 'path 格式不合法：需为标识符或以 . / [n] 连接的路径（如 data.items[0].name）'
        : null

  return (
    <Section title="JSON 解析配置">
      <Field
        label="输入（input）"
        htmlFor="json-parse-input"
        error={inputError}
        hint={`模板，必填，最多 ${DEFINITION_LIMITS.MAX_TEMPLATE_LENGTH} 字符；求值结果必须是字符串（例如 {"intent":"refund"}）`}
      >
        <TemplateField
          id="json-parse-input"
          testId="json-parse-input"
          value={input}
          onChange={(value) => patchConfig({ input: value })}
          variables={variables}
          multiline
          rows={4}
          placeholder='例如 {{ llm_1.text }} 或 {"intent":"{{ start_1.query }}"}'
        />
      </Field>

      <Field
        label="提取路径（path）"
        htmlFor="json-parse-path"
        optional
        error={pathError}
        hint={`静态路径（非模板），最多 ${DEFINITION_LIMITS.MAX_JSON_PARSE_PATH_LENGTH} 字符；留空表示取整个 JSON 文档。格式：对象键以 . 连接、数组下标用 [n]，例如 data.items[0].name`}
      >
        <Input
          id="json-parse-path"
          data-testid="json-parse-path"
          value={path}
          maxLength={DEFINITION_LIMITS.MAX_JSON_PARSE_PATH_LENGTH}
          placeholder="例如 intent 或 data.items[0].name"
          autoComplete="off"
          spellCheck={false}
          className="font-mono text-xs"
          onChange={(event) => patchConfig({ path: event.target.value })}
          aria-invalid={Boolean(pathError)}
        />
      </Field>
    </Section>
  )
}
