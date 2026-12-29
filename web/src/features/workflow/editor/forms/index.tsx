import type { VariableGroup, WorkflowGraphNode } from '../../definition'

import { AgentConfigForm } from './AgentConfigForm'
import { CodeConfigForm } from './CodeConfigForm'
import { ConditionConfigForm } from './ConditionConfigForm'
import { EndConfigForm } from './EndConfigForm'
import { HttpConfigForm } from './HttpConfigForm'
import { HumanApprovalConfigForm } from './HumanApprovalConfigForm'
import { JsonParseConfigForm } from './JsonParseConfigForm'
import { KnowledgeConfigForm } from './KnowledgeConfigForm'
import { LlmConfigForm } from './LlmConfigForm'
import { StartConfigForm } from './StartConfigForm'

interface NodeTypeFormProps {
  node: WorkflowGraphNode
  variables: VariableGroup[]
}

/** 按节点类型渲染对应配置表单（workflow-engine.md 第 4 节）。 */
export function NodeTypeForm({ node, variables }: NodeTypeFormProps) {
  const { kind, config } = node.data
  const key = node.id
  switch (kind) {
    case 'start':
      return <StartConfigForm key={key} nodeId={node.id} config={config} />
    case 'end':
      return <EndConfigForm key={key} nodeId={node.id} config={config} variables={variables} />
    case 'llm':
      return <LlmConfigForm key={key} nodeId={node.id} config={config} variables={variables} />
    case 'condition':
      return <ConditionConfigForm key={key} nodeId={node.id} config={config} variables={variables} />
    case 'http':
      return <HttpConfigForm key={key} nodeId={node.id} config={config} variables={variables} />
    case 'knowledge':
      return <KnowledgeConfigForm key={key} nodeId={node.id} config={config} variables={variables} />
    case 'agent':
      return <AgentConfigForm key={key} nodeId={node.id} config={config} variables={variables} />
    case 'json_parse':
      return <JsonParseConfigForm key={key} nodeId={node.id} config={config} variables={variables} />
    case 'human_approval':
      return <HumanApprovalConfigForm key={key} nodeId={node.id} config={config} variables={variables} />
    case 'code':
      return <CodeConfigForm key={key} nodeId={node.id} config={config} variables={variables} />
    case 'unknown':
      return (
        <p className="rounded-md border border-destructive/40 bg-destructive/5 px-3 py-2 text-xs text-destructive">
          该节点类型暂不支持配置，无法在界面中编辑；请移除或更换节点。
        </p>
      )
  }
}
