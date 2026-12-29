import { RefreshCw } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'

import {
  getErrorMessage,
  isRequestCanceled,
  knowledgeBasesApi,
  type KnowledgeBase,
} from '@/api'
import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import { DEFINITION_LIMITS, type VariableGroup } from '@/features/workflow/definition'

import { useEditorStore } from '../store'
import { TemplateField } from '../TemplateField'
import { Field, getNumberHint, NumberInput, Section } from './common'

interface KnowledgeConfigFormProps {
  nodeId: string
  config: Record<string, unknown>
  variables: VariableGroup[]
}

/** knowledge 节点配置：knowledgeBaseId / query / topK / scoreThreshold（workflow-engine.md 4.6）。 */
export function KnowledgeConfigForm({ nodeId, config, variables }: KnowledgeConfigFormProps) {
  const updateNode = useEditorStore((state) => state.updateNode)
  const [knowledgeBases, setKnowledgeBases] = useState<KnowledgeBase[] | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [refreshTick, setRefreshTick] = useState(0)

  // 每次选中节点 / 点击刷新时重新拉取最新知识库列表（知识库可能在其它页面新增或删除）
  useEffect(() => {
    const controller = new AbortController()
    setLoadError(null)
    knowledgeBasesApi
      .list(controller.signal)
      .then((items) => {
        if (!controller.signal.aborted) setKnowledgeBases(items)
      })
      .catch((error) => {
        if (isRequestCanceled(error) || controller.signal.aborted) return
        setLoadError(getErrorMessage(error, '加载知识库失败'))
      })
    return () => controller.abort()
  }, [refreshTick])

  const patchConfig = (patch: Record<string, unknown>) => {
    updateNode(nodeId, { config: { ...config, ...patch } })
  }
  const setOptionalNumber = (key: 'topK' | 'scoreThreshold', value: number | undefined) => {
    const next = { ...config }
    if (value === undefined) delete next[key]
    else next[key] = value
    updateNode(nodeId, { config: next })
  }

  const knowledgeBaseId =
    typeof config.knowledgeBaseId === 'number' ? config.knowledgeBaseId : 0
  const query = typeof config.query === 'string' ? config.query : ''
  const topK = typeof config.topK === 'number' ? config.topK : undefined
  const scoreThreshold =
    typeof config.scoreThreshold === 'number' ? config.scoreThreshold : undefined

  const loaded = knowledgeBases !== null
  const selectedMissing =
    loaded && knowledgeBaseId > 0 && !knowledgeBases.some((kb) => kb.id === knowledgeBaseId)

  return (
    <Section title="知识库检索配置">
      <Field
        label="知识库"
        htmlFor="knowledge-base"
        error={knowledgeBaseId <= 0 ? '请选择知识库' : null}
      >
        <div className="flex items-center gap-2">
          <Select
            id="knowledge-base"
            data-testid="knowledge-base"
            value={knowledgeBaseId}
            onChange={(event) => patchConfig({ knowledgeBaseId: Number(event.target.value) })}
          >
            <option value={0}>请选择知识库</option>
            {knowledgeBases?.map((kb) => (
              <option key={kb.id} value={kb.id}>
                {kb.name}（{kb.embeddingModelName} · {kb.dimensions} 维）
              </option>
            ))}
            {selectedMissing ? (
              <option value={knowledgeBaseId}>#{knowledgeBaseId}（已删除或不可用）</option>
            ) : null}
          </Select>
          <Button
            type="button"
            variant="outline"
            size="icon"
            className="h-9 w-9 shrink-0"
            onClick={() => setRefreshTick((tick) => tick + 1)}
            title="刷新知识库列表"
            data-testid="knowledge-base-refresh"
          >
            <RefreshCw className="h-3.5 w-3.5" />
          </Button>
        </div>
      </Field>

      {loadError ? <p className="text-xs text-destructive">{loadError}</p> : null}
      {loaded && knowledgeBases.length === 0 ? (
        <div className="rounded-md border border-dashed bg-muted/30 px-3 py-2 text-xs text-muted-foreground">
          还没有知识库。
          <Link to="/knowledge" target="_blank" rel="noopener noreferrer" className="ml-1 text-primary hover:underline">
            前往「知识库」页创建
          </Link>
        </div>
      ) : null}

      <Field
        label="检索查询（query）"
        htmlFor="knowledge-query"
        error={query.trim() === '' ? '请填写检索查询（求值后不能为空）' : null}
        hint="模板，通常引用上游节点输出，例如 {{ start_1.question }}"
      >
        <TemplateField
          id="knowledge-query"
          testId="knowledge-query"
          value={query}
          onChange={(value) => patchConfig({ query: value })}
          variables={variables}
          multiline
          rows={2}
          placeholder="例如 {{ start_1.question }}"
        />
      </Field>

      <div className="grid grid-cols-2 gap-3">
        <Field
          label="topK"
          htmlFor="knowledge-topk"
          error={getNumberHint(topK, {
            min: DEFINITION_LIMITS.MIN_KNOWLEDGE_TOPK,
            max: DEFINITION_LIMITS.MAX_KNOWLEDGE_TOPK,
            integer: true,
            label: 'topK',
          })}
          hint={`1～10，默认 ${DEFINITION_LIMITS.DEFAULT_KNOWLEDGE_TOPK}`}
        >
          <NumberInput
            id="knowledge-topk"
            testId="knowledge-topk"
            value={topK}
            onChange={(value) => setOptionalNumber('topK', value)}
            min={DEFINITION_LIMITS.MIN_KNOWLEDGE_TOPK}
            max={DEFINITION_LIMITS.MAX_KNOWLEDGE_TOPK}
            step={1}
            placeholder={String(DEFINITION_LIMITS.DEFAULT_KNOWLEDGE_TOPK)}
          />
        </Field>

        <Field
          label="scoreThreshold"
          htmlFor="knowledge-score-threshold"
          error={getNumberHint(scoreThreshold, {
            min: DEFINITION_LIMITS.MIN_KNOWLEDGE_SCORE_THRESHOLD,
            max: DEFINITION_LIMITS.MAX_KNOWLEDGE_SCORE_THRESHOLD,
            label: 'scoreThreshold',
          })}
          hint="0～1，默认 0（不过滤）"
        >
          <NumberInput
            id="knowledge-score-threshold"
            testId="knowledge-score-threshold"
            value={scoreThreshold}
            onChange={(value) => setOptionalNumber('scoreThreshold', value)}
            min={DEFINITION_LIMITS.MIN_KNOWLEDGE_SCORE_THRESHOLD}
            max={DEFINITION_LIMITS.MAX_KNOWLEDGE_SCORE_THRESHOLD}
            step={0.05}
            placeholder={String(DEFINITION_LIMITS.DEFAULT_KNOWLEDGE_SCORE_THRESHOLD)}
          />
        </Field>
      </div>
    </Section>
  )
}
