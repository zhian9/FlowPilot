import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'

import {
  getErrorMessage,
  isRequestCanceled,
  modelConfigsApi,
  type ModelConfig,
} from '@/api'
import { Select } from '@/components/ui/select'
import { DEFINITION_LIMITS, type VariableGroup } from '@/features/workflow/definition'

import { useEditorStore } from '../store'
import { TemplateField } from '../TemplateField'
import { Field, getNumberHint, NumberInput, Section } from './common'

interface LlmConfigFormProps {
  nodeId: string
  config: Record<string, unknown>
  variables: VariableGroup[]
}

/** llm 节点配置：modelConfigId / systemPrompt / userPrompt / temperature / maxTokens（workflow-engine.md 4.3）。 */
export function LlmConfigForm({ nodeId, config, variables }: LlmConfigFormProps) {
  const updateNode = useEditorStore((state) => state.updateNode)
  const [models, setModels] = useState<ModelConfig[] | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    modelConfigsApi
      .list('chat', controller.signal)
      .then((items) => {
        if (!controller.signal.aborted) setModels(items)
      })
      .catch((error) => {
        if (isRequestCanceled(error) || controller.signal.aborted) return
        setLoadError(getErrorMessage(error, '加载模型配置失败'))
      })
    return () => controller.abort()
  }, [])

  const patchConfig = (patch: Record<string, unknown>) => {
    updateNode(nodeId, { config: { ...config, ...patch } })
  }
  const setOptionalNumber = (key: 'temperature' | 'maxTokens', value: number | undefined) => {
    const next = { ...config }
    if (value === undefined) delete next[key]
    else next[key] = value
    updateNode(nodeId, { config: next })
  }

  const modelConfigId = typeof config.modelConfigId === 'number' ? config.modelConfigId : 0
  const systemPrompt = typeof config.systemPrompt === 'string' ? config.systemPrompt : ''
  const userPrompt = typeof config.userPrompt === 'string' ? config.userPrompt : ''
  const temperature = typeof config.temperature === 'number' ? config.temperature : undefined
  const maxTokens = typeof config.maxTokens === 'number' ? config.maxTokens : undefined

  const modelsLoaded = models !== null
  const selectedMissing =
    modelsLoaded && modelConfigId > 0 && !models.some((model) => model.id === modelConfigId)

  return (
    <Section title="大语言模型配置">
      <Field
        label="模型配置"
        htmlFor="llm-model-config"
        error={modelConfigId <= 0 ? '请选择模型配置' : null}
        hint={
          modelsLoaded && models.length === 0
            ? undefined
            : '仅列出你名下 kind=chat 的模型配置'
        }
      >
        <Select
          id="llm-model-config"
          data-testid="llm-model-config"
          value={modelConfigId}
          onChange={(event) => patchConfig({ modelConfigId: Number(event.target.value) })}
        >
          <option value={0}>请选择模型配置</option>
          {models?.map((model) => (
            <option key={model.id} value={model.id}>
              {model.name}（{model.model}）
            </option>
          ))}
          {selectedMissing ? <option value={modelConfigId}>#{modelConfigId}（已删除或不可用）</option> : null}
        </Select>
      </Field>

      {loadError ? <p className="text-xs text-destructive">{loadError}</p> : null}
      {modelsLoaded && models.length === 0 ? (
        <div className="rounded-md border border-dashed bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
          还没有对话模型配置。
          <Link to="/models" target="_blank" rel="noopener noreferrer" className="ml-1 text-primary hover:underline">
            前往「模型配置」页添加
          </Link>
        </div>
      ) : null}

      <Field
        label="系统提示词（systemPrompt）"
        htmlFor="llm-system-prompt"
        optional
        hint={`模板，最多 ${DEFINITION_LIMITS.MAX_PROMPT_LENGTH} 字符`}
      >
        <TemplateField
          id="llm-system-prompt"
          testId="llm-system-prompt"
          value={systemPrompt}
          onChange={(value) => patchConfig({ systemPrompt: value })}
          variables={variables}
          multiline
          rows={3}
          placeholder="例如：你是一名售后客服，只根据给定资料回答。"
        />
      </Field>

      <Field
        label="用户提示词（userPrompt）"
        htmlFor="llm-user-prompt"
        error={userPrompt.trim() === '' ? '请填写用户提示词' : null}
        hint={`模板，必填，最多 ${DEFINITION_LIMITS.MAX_PROMPT_LENGTH} 字符；可插入上游节点输出变量`}
      >
        <TemplateField
          id="llm-user-prompt"
          testId="llm-user-prompt"
          value={userPrompt}
          onChange={(value) => patchConfig({ userPrompt: value })}
          variables={variables}
          multiline
          rows={5}
          placeholder="例如：资料：{{ kb_1.context }}\n问题：{{ start_1.question }}"
        />
      </Field>

      <div className="grid grid-cols-2 gap-3">
        <Field
          label="temperature"
          htmlFor="llm-temperature"
          error={getNumberHint(temperature, {
            min: DEFINITION_LIMITS.MIN_LLM_TEMPERATURE,
            max: DEFINITION_LIMITS.MAX_LLM_TEMPERATURE,
            label: 'temperature',
          })}
          hint={`0～2，默认 ${DEFINITION_LIMITS.DEFAULT_LLM_TEMPERATURE}`}
        >
          <NumberInput
            id="llm-temperature"
            testId="llm-temperature"
            value={temperature}
            onChange={(value) => setOptionalNumber('temperature', value)}
            min={DEFINITION_LIMITS.MIN_LLM_TEMPERATURE}
            max={DEFINITION_LIMITS.MAX_LLM_TEMPERATURE}
            step={0.1}
            placeholder={String(DEFINITION_LIMITS.DEFAULT_LLM_TEMPERATURE)}
          />
        </Field>

        <Field
          label="maxTokens"
          htmlFor="llm-max-tokens"
          error={getNumberHint(maxTokens, {
            min: DEFINITION_LIMITS.MIN_LLM_MAX_TOKENS,
            max: DEFINITION_LIMITS.MAX_LLM_MAX_TOKENS,
            integer: true,
            label: 'maxTokens',
          })}
          hint={`1～8192，默认 ${DEFINITION_LIMITS.DEFAULT_LLM_MAX_TOKENS}`}
        >
          <NumberInput
            id="llm-max-tokens"
            testId="llm-max-tokens"
            value={maxTokens}
            onChange={(value) => setOptionalNumber('maxTokens', value)}
            min={DEFINITION_LIMITS.MIN_LLM_MAX_TOKENS}
            max={DEFINITION_LIMITS.MAX_LLM_MAX_TOKENS}
            step={1}
            placeholder={String(DEFINITION_LIMITS.DEFAULT_LLM_MAX_TOKENS)}
          />
        </Field>
      </div>
    </Section>
  )
}
