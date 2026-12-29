import { DEFINITION_LIMITS, type VariableGroup } from '@/features/workflow/definition'

import { useEditorStore } from '../store'
import { TemplateField } from '../TemplateField'
import { Field, Section } from './common'

interface HumanApprovalConfigFormProps {
  nodeId: string
  config: Record<string, unknown>
  variables: VariableGroup[]
}

/**
 * human_approval 节点配置：title（模板必填，≤ 200）+ description（模板可选，≤ 2000）
 * 见 workflow-engine.md 4.9。
 */
export function HumanApprovalConfigForm({
  nodeId,
  config,
  variables,
}: HumanApprovalConfigFormProps) {
  const updateNode = useEditorStore((state) => state.updateNode)

  const patchConfig = (patch: Record<string, unknown>) => {
    updateNode(nodeId, { config: { ...config, ...patch } })
  }

  const title = typeof config.title === 'string' ? config.title : ''
  const description = typeof config.description === 'string' ? config.description : ''

  const titleError =
    title.length > DEFINITION_LIMITS.MAX_APPROVAL_TITLE_LENGTH
      ? `title 不能超过 ${DEFINITION_LIMITS.MAX_APPROVAL_TITLE_LENGTH} 字符`
      : title.trim() === ''
        ? '请填写审批标题'
        : null

  const descriptionError =
    description.length > DEFINITION_LIMITS.MAX_APPROVAL_DESCRIPTION_LENGTH
      ? `description 不能超过 ${DEFINITION_LIMITS.MAX_APPROVAL_DESCRIPTION_LENGTH} 字符`
      : null

  return (
    <Section title="人工审批配置">
      <Field
        label="审批标题（title）"
        htmlFor="human-approval-title"
        error={titleError}
        hint={`模板，必填，最多 ${DEFINITION_LIMITS.MAX_APPROVAL_TITLE_LENGTH} 字符；求值后去空白不能为空，可插入上游节点输出变量`}
      >
        <TemplateField
          id="human-approval-title"
          testId="human-approval-title"
          value={title}
          onChange={(value) => patchConfig({ title: value })}
          variables={variables}
          placeholder="例如：确认执行退款操作"
        />
      </Field>

      <Field
        label="审批说明（description）"
        htmlFor="human-approval-description"
        optional
        error={descriptionError}
        hint={`模板，最多 ${DEFINITION_LIMITS.MAX_APPROVAL_DESCRIPTION_LENGTH} 字符，默认空串`}
      >
        <TemplateField
          id="human-approval-description"
          testId="human-approval-description"
          value={description}
          onChange={(value) => patchConfig({ description: value })}
          variables={variables}
          multiline
          rows={4}
          placeholder="例如：用户问题：{{ start_1.query }}"
        />
      </Field>
    </Section>
  )
}
