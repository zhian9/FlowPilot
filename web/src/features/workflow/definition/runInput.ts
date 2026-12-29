/**
 * 运行输入表单（StartInput[] → 表单值 / 校验 / 提交对象）的纯函数。
 * 校验口径见 docs/workflow-engine.md 4.1：
 * - 必填缺失 → 错误；
 * - number 不接受字符串、boolean 不接受字符串、object 必须是 JSON 对象、array 必须是 JSON 数组；
 * - 可选且未提供时不发送（由后端补 default 或 null）。
 */
import { START_INPUT_TYPES, type StartInput, type StartInputType } from '@/api'

export type RunInputFormValue = string | boolean
export type RunInputFormValues = Record<string, RunInputFormValue>
export type RunInputErrors = Record<string, string>

export type ValidateRunInputResult =
  | { ok: true; input: Record<string, unknown> }
  | { ok: false; errors: RunInputErrors }

/** 从 start 节点的 config.inputs（unknown）中提取可用的 StartInput 列表。 */
export function normalizeStartInputs(raw: unknown): StartInput[] {
  if (!Array.isArray(raw)) return []
  const result: StartInput[] = []
  for (const item of raw) {
    if (typeof item !== 'object' || item === null) continue
    const record = item as Record<string, unknown>
    if (typeof record.name !== 'string' || record.name.length === 0) continue
    const type: StartInputType =
      typeof record.type === 'string' && (START_INPUT_TYPES as readonly string[]).includes(record.type)
        ? (record.type as StartInputType)
        : 'string'
    const input: StartInput = {
      name: record.name,
      type,
      required: record.required === true,
      description: typeof record.description === 'string' ? record.description : '',
    }
    if (record.default !== undefined) {
      input.default = record.default
    }
    result.push(input)
  }
  return result
}

function initialFormValue(input: StartInput): RunInputFormValue {
  const def = input.default
  switch (input.type) {
    case 'string':
      return typeof def === 'string' ? def : typeof def === 'number' || typeof def === 'boolean' ? String(def) : ''
    case 'number':
      return typeof def === 'number' && Number.isFinite(def) ? String(def) : ''
    case 'boolean':
      return typeof def === 'boolean' ? def : false
    case 'object':
    case 'array':
      return def !== undefined && def !== null ? JSON.stringify(def) : ''
  }
}

/** 按 start.inputs 初始化表单值（带 default 的预填）。 */
export function createRunInputFormValues(inputs: readonly StartInput[]): RunInputFormValues {
  const values: RunInputFormValues = {}
  for (const input of inputs) {
    values[input.name] = initialFormValue(input)
  }
  return values
}

/** 校验表单值并转换为提交给后端的 input 对象。 */
export function validateRunInputForm(
  inputs: readonly StartInput[],
  values: RunInputFormValues,
): ValidateRunInputResult {
  const input: Record<string, unknown> = {}
  const errors: RunInputErrors = {}

  for (const schema of inputs) {
    const raw = values[schema.name]
    switch (schema.type) {
      case 'string': {
        const text = typeof raw === 'string' ? raw : ''
        if (schema.required && text.trim() === '') {
          errors[schema.name] = '必填'
          break
        }
        if (text !== '') {
          input[schema.name] = text
        }
        break
      }
      case 'number': {
        const text = typeof raw === 'string' ? raw.trim() : ''
        if (text === '') {
          if (schema.required) errors[schema.name] = '必填'
          break
        }
        const num = Number(text)
        if (!Number.isFinite(num)) {
          errors[schema.name] = '请输入合法的数字'
          break
        }
        input[schema.name] = num
        break
      }
      case 'boolean': {
        if (schema.required && raw === undefined) {
          errors[schema.name] = '必填'
          break
        }
        input[schema.name] = raw === true
        break
      }
      case 'object':
      case 'array': {
        const text = typeof raw === 'string' ? raw.trim() : ''
        if (text === '') {
          if (schema.required) errors[schema.name] = '必填'
          break
        }
        let parsed: unknown
        try {
          parsed = JSON.parse(text)
        } catch {
          errors[schema.name] = '请输入合法的 JSON'
          break
        }
        if (schema.type === 'object') {
          if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) {
            errors[schema.name] = '请输入 JSON 对象（{...}）'
            break
          }
        } else if (!Array.isArray(parsed)) {
          errors[schema.name] = '请输入 JSON 数组（[...]）'
          break
        }
        input[schema.name] = parsed
        break
      }
    }
  }

  if (Object.keys(errors).length > 0) {
    return { ok: false, errors }
  }
  return { ok: true, input }
}
