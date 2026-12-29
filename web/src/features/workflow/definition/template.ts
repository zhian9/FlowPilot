/**
 * 模板字符串轻量检查（纯函数，用于编辑器即时提示；最终校验以服务端为准）。
 * 语法见 docs/workflow-engine.md 6.1：`{{ 路径 }}`，路径为 `根( .key | [非负整数] )*`。
 */

export const TEMPLATE_REF_PATTERN = /\{\{\s*([^{}]*?)\s*\}\}/g

/** 合法的变量路径：根 + ( .key | [非负整数] )* */
export const VARIABLE_PATH_PATTERN =
  /^[A-Za-z_][A-Za-z0-9_]*((\.[A-Za-z_][A-Za-z0-9_]*)|(\[\d+\]))*$/

/** 生成插入到模板中的引用文本：`{{ nodeId.field }}`。 */
export function buildVariableRef(nodeId: string, field: string): string {
  return field ? `{{ ${nodeId}.${field} }}` : `{{ ${nodeId} }}`
}

/**
 * 返回模板字符串中的语法问题（可读提示，已去重；无问题时返回空数组）。
 * - 出现无法匹配 `{{ 路径 }}` 的 `{{` → 未闭合或不完整；
 * - 路径不符合 路径 语法 → 变量引用格式不正确。
 * 单个 `{` / `}` 不受影响。
 */
export function findTemplateIssues(value: string): string[] {
  if (!value || !value.includes('{{')) return []
  const issues: string[] = []

  const pattern = new RegExp(TEMPLATE_REF_PATTERN.source, 'g')
  let match: RegExpExecArray | null
  while ((match = pattern.exec(value)) !== null) {
    const path = (match[1] ?? '').trim()
    if (!VARIABLE_PATH_PATTERN.test(path)) {
      const issue = `变量引用格式不正确：{{ ${path} }}`
      if (!issues.includes(issue)) issues.push(issue)
    }
  }

  const leftover = value.replace(new RegExp(TEMPLATE_REF_PATTERN.source, 'g'), '')
  if (leftover.includes('{{')) {
    issues.push('存在未闭合或不完整的 {{ }}')
  }

  return issues
}
