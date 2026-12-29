import { Plus, Trash2 } from 'lucide-react'
import { useMemo } from 'react'

import { Button } from '@/components/ui/button'
import { Select } from '@/components/ui/select'
import {
  CONDITION_OPERATOR_MAP,
  CONDITION_OPERATOR_META,
  DEFINITION_LIMITS,
  countConditionLeaves,
  createConditionGroup,
  createConditionLeaf,
  getConditionGroupDepth,
  normalizeConditionExpression,
  type ConditionGroup,
  type ConditionLeaf,
  type ConditionOperator,
  type VariableGroup,
} from '@/features/workflow/definition'
import { cn } from '@/lib/utils'

import { useEditorStore } from '../store'
import { TemplateField } from '../TemplateField'
import { Field, Section } from './common'

interface ConditionConfigFormProps {
  nodeId: string
  config: Record<string, unknown>
  variables: VariableGroup[]
}

interface LeafEditorProps {
  leaf: ConditionLeaf
  path: string
  variables: VariableGroup[]
  onChange: (next: ConditionLeaf) => void
  onRemove: () => void
  removeDisabled: boolean
}

function LeafEditor({ leaf, path, variables, onChange, onRemove, removeDisabled }: LeafEditorProps) {
  const operatorMeta =
    CONDITION_OPERATOR_MAP[leaf.operator] ??
    { operator: 'is_empty' as const, label: '为空', requiresRight: false }

  const handleOperatorChange = (next: ConditionOperator) => {
    const nextLeaf: ConditionLeaf = { ...leaf, operator: next }
    if (!CONDITION_OPERATOR_MAP[next].requiresRight) {
      delete nextLeaf.right
    }
    onChange(nextLeaf)
  }

  return (
    <div className="space-y-2 rounded-md border bg-background p-2.5" data-testid={`condition-leaf-${path}`}>
      <div className="flex items-start gap-1.5">
        <div className="min-w-0 flex-1">
          <Field
            label="左值（模板或字面量）"
            htmlFor={`condition-left-${path}`}
            error={leaf.left.trim() === '' ? '左值必填' : null}
          >
            <TemplateField
              id={`condition-left-${path}`}
              testId={`condition-left-${path}`}
              value={leaf.left}
              onChange={(value) => onChange({ ...leaf, left: value })}
              variables={variables}
              placeholder="例如 {{ llm_1.text }}"
            />
          </Field>
        </div>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="mt-6 h-8 w-8 shrink-0 text-muted-foreground hover:text-destructive"
          onClick={onRemove}
          disabled={removeDisabled}
          title={removeDisabled ? '组合至少保留 1 个条件' : '删除条件'}
          data-testid={`condition-remove-${path}`}
        >
          <Trash2 className="h-3.5 w-3.5" />
        </Button>
      </div>

      <Field label="运算符" htmlFor={`condition-operator-${path}`}>
        <Select
          id={`condition-operator-${path}`}
          data-testid={`condition-operator-${path}`}
          value={operatorMeta.operator}
          onChange={(event) => handleOperatorChange(event.target.value as ConditionOperator)}
          className="h-8 text-xs"
        >
          {CONDITION_OPERATOR_META.map((meta) => (
            <option key={meta.operator} value={meta.operator}>
              {meta.label}（{meta.operator}）
            </option>
          ))}
        </Select>
      </Field>

      {operatorMeta.requiresRight ? (
        <Field
          label="右值（模板或字面量）"
          htmlFor={`condition-right-${path}`}
          error={(leaf.right ?? '').trim() === '' ? '右值必填' : null}
        >
          <TemplateField
            id={`condition-right-${path}`}
            testId={`condition-right-${path}`}
            value={leaf.right ?? ''}
            onChange={(value) => onChange({ ...leaf, right: value })}
            variables={variables}
            placeholder="例如 订单 或 {{ start_1.keyword }}"
          />
        </Field>
      ) : null}
    </div>
  )
}

interface GroupEditorProps {
  group: ConditionGroup
  depth: number
  path: string
  variables: VariableGroup[]
  totalLeaves: number
  onChange: (next: ConditionGroup) => void
  onRemove?: () => void
  removeDisabled?: boolean
}

function GroupEditor({
  group,
  depth,
  path,
  variables,
  totalLeaves,
  onChange,
  onRemove,
  removeDisabled = false,
}: GroupEditorProps) {
  const canAddLeaf = totalLeaves < DEFINITION_LIMITS.MAX_CONDITION_LEAVES
  const canAddGroup = depth < DEFINITION_LIMITS.MAX_CONDITION_DEPTH && canAddLeaf
  const canRemoveChild = group.conditions.length > 1

  const updateChild = (index: number, next: ConditionGroup | ConditionLeaf) => {
    onChange({
      ...group,
      conditions: group.conditions.map((child, i) => (i === index ? next : child)),
    })
  }
  const removeChild = (index: number) => {
    if (!canRemoveChild) return
    onChange({ ...group, conditions: group.conditions.filter((_, i) => i !== index) })
  }

  return (
    <div
      className={cn('space-y-2 rounded-md border p-2.5', depth > 1 && 'bg-muted/20')}
      data-testid={`condition-group-${path}`}
    >
      <div className="flex items-center gap-2">
        <Select
          value={group.logic === 'or' ? 'or' : 'and'}
          onChange={(event) =>
            onChange({ ...group, logic: event.target.value === 'or' ? 'or' : 'and' })
          }
          className="h-8 w-36 text-xs"
          data-testid={`condition-logic-${path}`}
          aria-label="组合方式"
        >
          <option value="and">全部满足（and）</option>
          <option value="or">任一满足（or）</option>
        </Select>
        <span className="text-[11px] text-muted-foreground">第 {depth} 层组合</span>
        {onRemove ? (
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="ml-auto h-8 w-8 text-muted-foreground hover:text-destructive"
            onClick={onRemove}
            disabled={removeDisabled}
            title={removeDisabled ? '组合至少保留 1 个条件' : '删除条件组'}
            data-testid={`condition-group-remove-${path}`}
          >
            <Trash2 className="h-3.5 w-3.5" />
          </Button>
        ) : null}
      </div>

      <div className="space-y-2 border-l-2 border-dashed pl-2.5">
        {group.conditions.map((child, index) => {
          const childPath = `${path}-${index}`
          return child.type === 'group' ? (
            <GroupEditor
              key={index}
              group={child}
              depth={depth + 1}
              path={childPath}
              variables={variables}
              totalLeaves={totalLeaves}
              onChange={(next) => updateChild(index, next)}
              onRemove={() => removeChild(index)}
              removeDisabled={!canRemoveChild}
            />
          ) : (
            <LeafEditor
              key={index}
              leaf={child}
              path={childPath}
              variables={variables}
              onChange={(next) => updateChild(index, next)}
              onRemove={() => removeChild(index)}
              removeDisabled={!canRemoveChild}
            />
          )
        })}
      </div>

      <div className="flex flex-wrap gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => onChange({ ...group, conditions: [...group.conditions, createConditionLeaf()] })}
          disabled={!canAddLeaf}
          data-testid={depth === 1 ? 'condition-add-leaf' : `condition-add-leaf-${path}`}
        >
          <Plus />
          添加条件
        </Button>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => onChange({ ...group, conditions: [...group.conditions, createConditionGroup()] })}
          disabled={!canAddGroup}
          data-testid={depth === 1 ? 'condition-add-group' : `condition-add-group-${path}`}
        >
          <Plus />
          添加条件组
        </Button>
      </div>
      {!canAddLeaf ? (
        <p className="text-[11px] text-muted-foreground">
          条件叶子数量已达上限 {DEFINITION_LIMITS.MAX_CONDITION_LEAVES}
        </p>
      ) : !canAddGroup ? (
        <p className="text-[11px] text-muted-foreground">
          已达到最大嵌套深度 {DEFINITION_LIMITS.MAX_CONDITION_DEPTH} 层
        </p>
      ) : null}
    </div>
  )
}

/** condition 节点配置：递归条件树编辑器（根 group；嵌套 ≤ 3 层；叶子 ≤ 20）。 */
export function ConditionConfigForm({ nodeId, config, variables }: ConditionConfigFormProps) {
  const updateNode = useEditorStore((state) => state.updateNode)
  const expression = useMemo(
    () => normalizeConditionExpression(config.expression),
    [config.expression],
  )
  const totalLeaves = countConditionLeaves(expression)
  const depth = getConditionGroupDepth(expression)

  const updateExpression = (next: ConditionGroup) => {
    updateNode(nodeId, { config: { ...config, expression: next } })
  }

  return (
    <Section
      title="条件表达式"
      description="根为组合条件；命中走「是（true）」分支，否则走「否（false）」分支"
      extra={`条件 ${totalLeaves}/${DEFINITION_LIMITS.MAX_CONDITION_LEAVES} · 深度 ${depth}/${DEFINITION_LIMITS.MAX_CONDITION_DEPTH}`}
    >
      <GroupEditor
        group={expression}
        depth={1}
        path="root"
        variables={variables}
        totalLeaves={totalLeaves}
        onChange={updateExpression}
      />
    </Section>
  )
}
