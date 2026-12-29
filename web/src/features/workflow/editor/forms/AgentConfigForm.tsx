import { Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'

import {
  getErrorMessage,
  isRequestCanceled,
  knowledgeBasesApi,
  modelConfigsApi,
  type KnowledgeBase,
  type ModelConfig,
} from '@/api'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Select } from '@/components/ui/select'
import {
  AGENT_TOOL_NAME_PATTERN,
  AGENT_TOOL_TYPES,
  DEFINITION_LIMITS,
  createDefaultAgentTool,
  type AgentToolType,
  type VariableGroup,
} from '@/features/workflow/definition'

import { useEditorStore } from '../store'
import { TemplateField } from '../TemplateField'
import { Field, getNumberHint, NumberInput, Section } from './common'
import { HttpConfigFields } from './HttpConfigForm'

interface AgentConfigFormProps {
  nodeId: string
  config: Record<string, unknown>
  variables: VariableGroup[]
}

const TOOL_TYPE_LABELS: Record<AgentToolType, string> = {
  knowledge: '知识库检索（knowledge）',
  http: 'HTTP 请求（http）',
}

type RawRecord = Record<string, unknown>

function isRecord(value: unknown): value is RawRecord {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function toRawTools(raw: unknown): RawRecord[] {
  if (!Array.isArray(raw)) return []
  return raw.map((item) => (isRecord(item) ? item : {}))
}

function toolTypeOf(tool: RawRecord): AgentToolType {
  return tool.type === 'http' ? 'http' : 'knowledge'
}

/** 为新增工具生成节点内唯一且符合契约的默认函数名：tool_1、tool_2… */
function nextToolName(tools: readonly RawRecord[]): string {
  const used = new Set(tools.map((tool) => (typeof tool.name === 'string' ? tool.name : '')))
  for (let n = 1; n <= 99; n += 1) {
    const candidate = `tool_${n}`
    if (!used.has(candidate)) return candidate
  }
  return `tool_${tools.length + 1}`
}

/**
 * agent 节点配置：modelConfigId / systemPrompt / userPrompt / temperature /
 * maxTokens / maxIterations / tools（workflow-engine.md 4.7，第二版）。
 */
export function AgentConfigForm({ nodeId, config, variables }: AgentConfigFormProps) {
  const updateNode = useEditorStore((state) => state.updateNode)
  const [models, setModels] = useState<ModelConfig[] | null>(null)
  const [modelLoadError, setModelLoadError] = useState<string | null>(null)
  const [knowledgeBases, setKnowledgeBases] = useState<KnowledgeBase[] | null>(null)
  const [kbLoadError, setKbLoadError] = useState<string | null>(null)
  const [kbRefreshTick, setKbRefreshTick] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    modelConfigsApi
      .list('chat', controller.signal)
      .then((items) => {
        if (!controller.signal.aborted) setModels(items)
      })
      .catch((error) => {
        if (isRequestCanceled(error) || controller.signal.aborted) return
        setModelLoadError(getErrorMessage(error, '加载模型配置失败'))
      })
    return () => controller.abort()
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    setKbLoadError(null)
    knowledgeBasesApi
      .list(controller.signal)
      .then((items) => {
        if (!controller.signal.aborted) setKnowledgeBases(items)
      })
      .catch((error) => {
        if (isRequestCanceled(error) || controller.signal.aborted) return
        setKbLoadError(getErrorMessage(error, '加载知识库失败'))
      })
    return () => controller.abort()
  }, [kbRefreshTick])

  const patchConfig = (patch: RawRecord) => {
    updateNode(nodeId, { config: { ...config, ...patch } })
  }
  const setOptionalNumber = (key: string, value: number | undefined) => {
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
  const maxIterations = typeof config.maxIterations === 'number' ? config.maxIterations : undefined

  const rawTools = useMemo(() => toRawTools(config.tools), [config.tools])
  const duplicateNames = useMemo(() => {
    const counts = new Map<string, number>()
    for (const tool of rawTools) {
      if (typeof tool.name === 'string' && tool.name) {
        counts.set(tool.name, (counts.get(tool.name) ?? 0) + 1)
      }
    }
    return new Set([...counts.entries()].filter(([, count]) => count > 1).map(([name]) => name))
  }, [rawTools])

  const updateTool = (index: number, patch: RawRecord) => {
    const next = rawTools.map((tool, i) => (i === index ? { ...tool, ...patch } : tool))
    patchConfig({ tools: next })
  }
  const updateToolRaw = (index: number, tool: RawRecord) => {
    const next = rawTools.map((item, i) => (i === index ? tool : item))
    patchConfig({ tools: next })
  }
  const removeTool = (index: number) => {
    patchConfig({ tools: rawTools.filter((_, i) => i !== index) })
  }
  const addTool = (type: AgentToolType) => {
    if (rawTools.length >= DEFINITION_LIMITS.MAX_AGENT_TOOLS) return
    const tool = createDefaultAgentTool(type, nextToolName(rawTools))
    patchConfig({ tools: [...rawTools, tool as unknown as RawRecord] })
  }
  const changeToolType = (index: number, nextType: AgentToolType) => {
    const current = rawTools[index] ?? {}
    const name = typeof current.name === 'string' ? current.name : ''
    const description = typeof current.description === 'string' ? current.description : ''
    if (toolTypeOf(current) === nextType) return
    const defaults = createDefaultAgentTool(nextType, name)
    updateTool(index, { ...(defaults as unknown as RawRecord), name, description })
  }

  const tools = toRawTools(config.tools)
  const toolsAtLimit = tools.length >= DEFINITION_LIMITS.MAX_AGENT_TOOLS

  const modelsLoaded = models !== null
  const selectedModelMissing =
    modelsLoaded && modelConfigId > 0 && !models.some((model) => model.id === modelConfigId)
  const kbLoaded = knowledgeBases !== null

  return (
    <>
      <Section title="Agent 配置">
        <Field
          label="模型配置"
          htmlFor="agent-model-config"
          error={modelConfigId <= 0 ? '请选择模型配置' : null}
          hint={
            modelsLoaded && models.length === 0
              ? undefined
              : '仅列出你名下 kind=chat 的模型配置；模型需支持 OpenAI 兼容 Tool Calling'
          }
        >
          <Select
            id="agent-model-config"
            data-testid="agent-model-config"
            value={modelConfigId}
            onChange={(event) => patchConfig({ modelConfigId: Number(event.target.value) })}
          >
            <option value={0}>请选择模型配置</option>
            {models?.map((model) => (
              <option key={model.id} value={model.id}>
                {model.name}（{model.model}）
              </option>
            ))}
            {selectedModelMissing ? (
              <option value={modelConfigId}>#{modelConfigId}（已删除或不可用）</option>
            ) : null}
          </Select>
        </Field>

        {modelLoadError ? <p className="text-xs text-destructive">{modelLoadError}</p> : null}
        {modelsLoaded && models.length === 0 ? (
          <div className="rounded-md border border-dashed bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
            还没有对话模型配置。
            <Link
              to="/models"
              target="_blank"
              rel="noopener noreferrer"
              className="ml-1 text-primary hover:underline"
            >
              前往「模型配置」页添加
            </Link>
          </div>
        ) : null}

        <Field
          label="系统提示词（systemPrompt）"
          htmlFor="agent-system-prompt"
          optional
          error={
            systemPrompt.length > DEFINITION_LIMITS.MAX_PROMPT_LENGTH
              ? `systemPrompt 不能超过 ${DEFINITION_LIMITS.MAX_PROMPT_LENGTH} 字符`
              : null
          }
          hint={`模板，最多 ${DEFINITION_LIMITS.MAX_PROMPT_LENGTH} 字符`}
        >
          <TemplateField
            id="agent-system-prompt"
            testId="agent-system-prompt"
            value={systemPrompt}
            onChange={(value) => patchConfig({ systemPrompt: value })}
            variables={variables}
            multiline
            rows={3}
            placeholder="例如：你是订单助手，需要时调用提供的工具。"
          />
        </Field>

        <Field
          label="用户提示词（userPrompt）"
          htmlFor="agent-user-prompt"
          error={
            userPrompt.length > DEFINITION_LIMITS.MAX_PROMPT_LENGTH
              ? `userPrompt 不能超过 ${DEFINITION_LIMITS.MAX_PROMPT_LENGTH} 字符`
              : userPrompt.trim() === ''
                ? '请填写用户提示词'
                : null
          }
          hint={`模板，必填，最多 ${DEFINITION_LIMITS.MAX_PROMPT_LENGTH} 字符；可插入上游节点输出变量`}
        >
          <TemplateField
            id="agent-user-prompt"
            testId="agent-user-prompt"
            value={userPrompt}
            onChange={(value) => patchConfig({ userPrompt: value })}
            variables={variables}
            multiline
            rows={4}
            placeholder="例如：{{ start_1.query }}"
          />
        </Field>

        <div className="grid grid-cols-2 gap-3">
          <Field
            label="temperature"
            htmlFor="agent-temperature"
            error={getNumberHint(temperature, {
              min: DEFINITION_LIMITS.MIN_LLM_TEMPERATURE,
              max: DEFINITION_LIMITS.MAX_LLM_TEMPERATURE,
              label: 'temperature',
            })}
            hint={`0～2，默认 ${DEFINITION_LIMITS.DEFAULT_LLM_TEMPERATURE}（每次模型调用）`}
          >
            <NumberInput
              id="agent-temperature"
              testId="agent-temperature"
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
            htmlFor="agent-max-tokens"
            error={getNumberHint(maxTokens, {
              min: DEFINITION_LIMITS.MIN_LLM_MAX_TOKENS,
              max: DEFINITION_LIMITS.MAX_LLM_MAX_TOKENS,
              integer: true,
              label: 'maxTokens',
            })}
            hint={`1～8192，默认 ${DEFINITION_LIMITS.DEFAULT_LLM_MAX_TOKENS}（每次模型调用）`}
          >
            <NumberInput
              id="agent-max-tokens"
              testId="agent-max-tokens"
              value={maxTokens}
              onChange={(value) => setOptionalNumber('maxTokens', value)}
              min={DEFINITION_LIMITS.MIN_LLM_MAX_TOKENS}
              max={DEFINITION_LIMITS.MAX_LLM_MAX_TOKENS}
              step={1}
              placeholder={String(DEFINITION_LIMITS.DEFAULT_LLM_MAX_TOKENS)}
            />
          </Field>
        </div>

        <Field
          label="最大迭代轮数（maxIterations）"
          htmlFor="agent-max-iterations"
          error={getNumberHint(maxIterations, {
            min: DEFINITION_LIMITS.MIN_AGENT_MAX_ITERATIONS,
            max: DEFINITION_LIMITS.MAX_AGENT_MAX_ITERATIONS,
            integer: true,
            label: 'maxIterations',
          })}
          hint={`${DEFINITION_LIMITS.MIN_AGENT_MAX_ITERATIONS}～${DEFINITION_LIMITS.MAX_AGENT_MAX_ITERATIONS}，默认 ${DEFINITION_LIMITS.DEFAULT_AGENT_MAX_ITERATIONS}：最多调用模型的轮数`}
        >
          <NumberInput
            id="agent-max-iterations"
            testId="agent-max-iterations"
            value={maxIterations}
            onChange={(value) => setOptionalNumber('maxIterations', value)}
            min={DEFINITION_LIMITS.MIN_AGENT_MAX_ITERATIONS}
            max={DEFINITION_LIMITS.MAX_AGENT_MAX_ITERATIONS}
            step={1}
            placeholder={String(DEFINITION_LIMITS.DEFAULT_AGENT_MAX_ITERATIONS)}
          />
        </Field>
      </Section>

      <Section
        title="工具列表（tools）"
        description={`0～${DEFINITION_LIMITS.MAX_AGENT_TOOLS} 项；模型只能为 HTTP 工具附加 query 与 body，URL / headers 固定来自节点配置`}
        extra={
          <span data-testid="agent-tools-count">
            {tools.length}/{DEFINITION_LIMITS.MAX_AGENT_TOOLS}
          </span>
        }
      >
        {kbLoadError ? <p className="text-xs text-destructive">{kbLoadError}</p> : null}

        {tools.length === 0 ? (
          <p className="text-xs text-muted-foreground">未配置工具：Agent 将只进行模型对话。</p>
        ) : (
          <div className="space-y-3">
            {tools.map((tool, index) => {
              const type = toolTypeOf(tool)
              const name = typeof tool.name === 'string' ? tool.name : ''
              const description = typeof tool.description === 'string' ? tool.description : ''
              const nameError = !name.trim()
                ? '请填写工具名称'
                : !AGENT_TOOL_NAME_PATTERN.test(name)
                  ? '名称需匹配 ^[a-zA-Z_][a-zA-Z0-9_]{0,31}$'
                  : duplicateNames.has(name)
                    ? '工具名称在节点内必须唯一'
                    : null
              const descriptionError = !description.trim()
                ? '请填写工具描述'
                : description.length > DEFINITION_LIMITS.MAX_AGENT_TOOL_DESCRIPTION_LENGTH
                  ? `描述不能超过 ${DEFINITION_LIMITS.MAX_AGENT_TOOL_DESCRIPTION_LENGTH} 字符`
                  : null
              const knowledgeBaseId =
                typeof tool.knowledgeBaseId === 'number' ? tool.knowledgeBaseId : 0
              const topK = typeof tool.topK === 'number' ? tool.topK : undefined
              const scoreThreshold =
                typeof tool.scoreThreshold === 'number' ? tool.scoreThreshold : undefined
              const selectedKbMissing =
                kbLoaded && knowledgeBaseId > 0 && !knowledgeBases.some((kb) => kb.id === knowledgeBaseId)

              return (
                <div
                  key={`${index}`}
                  className="space-y-3 rounded-md border p-3"
                  data-testid={`agent-tool-${index}`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <p className="text-xs font-medium">工具 {index + 1}</p>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      className="h-7 w-7 text-muted-foreground hover:text-destructive"
                      onClick={() => removeTool(index)}
                      title="删除工具"
                      data-testid={`agent-tool-${index}-remove`}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  </div>

                  <div className="grid grid-cols-2 gap-3">
                    <Field label="类型（type）" htmlFor={`agent-tool-${index}-type`}>
                      <Select
                        id={`agent-tool-${index}-type`}
                        data-testid={`agent-tool-${index}-type`}
                        value={type}
                        onChange={(event) =>
                          changeToolType(index, event.target.value as AgentToolType)
                        }
                      >
                        {AGENT_TOOL_TYPES.map((item) => (
                          <option key={item} value={item}>
                            {TOOL_TYPE_LABELS[item]}
                          </option>
                        ))}
                      </Select>
                    </Field>
                    <Field
                      label="函数名（name）"
                      htmlFor={`agent-tool-${index}-name`}
                      error={nameError}
                      hint="模型可见，节点内唯一"
                    >
                      <Input
                        id={`agent-tool-${index}-name`}
                        data-testid={`agent-tool-${index}-name`}
                        value={name}
                        maxLength={32}
                        placeholder="例如：query_order"
                        className="font-mono text-xs"
                        onChange={(event) => updateTool(index, { name: event.target.value })}
                        aria-invalid={Boolean(nameError)}
                      />
                    </Field>
                  </div>

                  <Field
                    label="工具描述（description）"
                    htmlFor={`agent-tool-${index}-description`}
                    error={descriptionError}
                    hint={`1～${DEFINITION_LIMITS.MAX_AGENT_TOOL_DESCRIPTION_LENGTH} 字符，提供给模型理解工具用途`}
                  >
                    <Input
                      id={`agent-tool-${index}-description`}
                      data-testid={`agent-tool-${index}-description`}
                      value={description}
                      maxLength={DEFINITION_LIMITS.MAX_AGENT_TOOL_DESCRIPTION_LENGTH}
                      placeholder="例如：按订单号查询订单接口"
                      onChange={(event) => updateTool(index, { description: event.target.value })}
                      aria-invalid={Boolean(descriptionError)}
                    />
                  </Field>

                  {type === 'knowledge' ? (
                    <>
                      <Field
                        label="知识库"
                        htmlFor={`agent-tool-${index}-kb`}
                        error={knowledgeBaseId <= 0 ? '请选择知识库' : null}
                      >
                        <div className="flex items-center gap-2">
                          <Select
                            id={`agent-tool-${index}-kb`}
                            data-testid={`agent-tool-${index}-kb`}
                            value={knowledgeBaseId}
                            onChange={(event) =>
                              updateTool(index, { knowledgeBaseId: Number(event.target.value) })
                            }
                          >
                            <option value={0}>请选择知识库</option>
                            {knowledgeBases?.map((kb) => (
                              <option key={kb.id} value={kb.id}>
                                {kb.name}（{kb.embeddingModelName} · {kb.dimensions} 维）
                              </option>
                            ))}
                            {selectedKbMissing ? (
                              <option value={knowledgeBaseId}>#{knowledgeBaseId}（已删除或不可用）</option>
                            ) : null}
                          </Select>
                          <Button
                            type="button"
                            variant="outline"
                            size="icon"
                            className="h-9 w-9 shrink-0"
                            onClick={() => setKbRefreshTick((tick) => tick + 1)}
                            title="刷新知识库列表"
                            data-testid={`agent-tool-${index}-kb-refresh`}
                          >
                            <RefreshCw className="h-3.5 w-3.5" />
                          </Button>
                        </div>
                      </Field>

                      {kbLoaded && knowledgeBases.length === 0 ? (
                        <div className="rounded-md border border-dashed bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
                          还没有知识库。
                          <Link
                            to="/knowledge"
                            target="_blank"
                            rel="noopener noreferrer"
                            className="ml-1 text-primary hover:underline"
                          >
                            前往「知识库」页创建
                          </Link>
                        </div>
                      ) : null}

                      <div className="grid grid-cols-2 gap-3">
                        <Field
                          label="topK"
                          htmlFor={`agent-tool-${index}-topk`}
                          error={getNumberHint(topK, {
                            min: DEFINITION_LIMITS.MIN_KNOWLEDGE_TOPK,
                            max: DEFINITION_LIMITS.MAX_KNOWLEDGE_TOPK,
                            integer: true,
                            label: 'topK',
                          })}
                          hint={`1～10，默认 ${DEFINITION_LIMITS.DEFAULT_KNOWLEDGE_TOPK}`}
                        >
                          <NumberInput
                            id={`agent-tool-${index}-topk`}
                            testId={`agent-tool-${index}-topk`}
                            value={topK}
                            onChange={(value) => {
                              if (value === undefined) {
                                const next = { ...tool }
                                delete next.topK
                                updateToolRaw(index, next)
                              } else {
                                updateTool(index, { topK: value })
                              }
                            }}
                            min={DEFINITION_LIMITS.MIN_KNOWLEDGE_TOPK}
                            max={DEFINITION_LIMITS.MAX_KNOWLEDGE_TOPK}
                            step={1}
                            placeholder={String(DEFINITION_LIMITS.DEFAULT_KNOWLEDGE_TOPK)}
                          />
                        </Field>

                        <Field
                          label="scoreThreshold"
                          htmlFor={`agent-tool-${index}-score-threshold`}
                          error={getNumberHint(scoreThreshold, {
                            min: DEFINITION_LIMITS.MIN_KNOWLEDGE_SCORE_THRESHOLD,
                            max: DEFINITION_LIMITS.MAX_KNOWLEDGE_SCORE_THRESHOLD,
                            label: 'scoreThreshold',
                          })}
                          hint="0～1，默认 0（不过滤）"
                        >
                          <NumberInput
                            id={`agent-tool-${index}-score-threshold`}
                            testId={`agent-tool-${index}-score-threshold`}
                            value={scoreThreshold}
                            onChange={(value) => {
                              if (value === undefined) {
                                const next = { ...tool }
                                delete next.scoreThreshold
                                updateToolRaw(index, next)
                              } else {
                                updateTool(index, { scoreThreshold: value })
                              }
                            }}
                            min={DEFINITION_LIMITS.MIN_KNOWLEDGE_SCORE_THRESHOLD}
                            max={DEFINITION_LIMITS.MAX_KNOWLEDGE_SCORE_THRESHOLD}
                            step={0.05}
                            placeholder={String(DEFINITION_LIMITS.DEFAULT_KNOWLEDGE_SCORE_THRESHOLD)}
                          />
                        </Field>
                      </div>
                    </>
                  ) : (
                    <>
                      <p className="rounded-md border border-dashed bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
                        模型只能为 HTTP 工具附加 query 与 body；URL / headers 固定来自节点配置，模板在节点执行开始时求值一次。
                      </p>
                      <HttpConfigFields
                        config={tool}
                        patchConfig={(patch) => updateTool(index, patch)}
                        variables={variables}
                        idPrefix={`agent-tool-${index}-http`}
                        testIdPrefix={`agent-tool-${index}-http`}
                        resetKey={`${nodeId}-${index}`}
                      />
                    </>
                  )}
                </div>
              )
            })}
          </div>
        )}

        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => addTool('knowledge')}
            disabled={toolsAtLimit}
            data-testid="agent-tool-add-knowledge"
          >
            <Plus />
            添加知识库工具
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => addTool('http')}
            disabled={toolsAtLimit}
            data-testid="agent-tool-add-http"
          >
            <Plus />
            添加 HTTP 工具
          </Button>
        </div>
      </Section>
    </>
  )
}
