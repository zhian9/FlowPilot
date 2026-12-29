import { describe, expect, it } from 'vitest'

import { buildVariableRef, findTemplateIssues } from './template'

describe('findTemplateIssues', () => {
  it('合法的整串引用与插值不产生问题', () => {
    expect(findTemplateIssues('{{ start_1.query }}')).toEqual([])
    expect(findTemplateIssues('问题：{{ start_1.q }}，资料：{{ kb_1.context }}')).toEqual([])
    expect(findTemplateIssues('{{ run.id }} / {{ run.mode }} / {{ run.triggerSource }}')).toEqual([])
    expect(findTemplateIssues('{{ http_1.body.data.items[0].name }}')).toEqual([])
    expect(findTemplateIssues('{{start_1.question}}')).toEqual([])
  })

  it('普通文本与单个花括号（如 JSON 示例）不产生问题', () => {
    expect(findTemplateIssues('')).toEqual([])
    expect(findTemplateIssues('请返回 JSON：{"answer": "..."}')).toEqual([])
    expect(findTemplateIssues('没有模板')).toEqual([])
  })

  it('未闭合或不完整的 {{ 给出提示', () => {
    const issues = findTemplateIssues('问题：{{ start_1.query')
    expect(issues.some((issue) => issue.includes('未闭合'))).toBe(true)
    expect(findTemplateIssues('{{ }}').length).toBeGreaterThan(0)
    expect(findTemplateIssues('{{ start_1.query }} 与 {{').some((issue) => issue.includes('未闭合'))).toBe(true)
  })

  it('路径格式不合法给出提示', () => {
    expect(findTemplateIssues('{{ start_1. }}').some((issue) => issue.includes('格式不正确'))).toBe(true)
    expect(findTemplateIssues('{{ 123abc }}').some((issue) => issue.includes('格式不正确'))).toBe(true)
    expect(findTemplateIssues('{{ start_1..x }}').some((issue) => issue.includes('格式不正确'))).toBe(true)
  })

  it('同一问题不重复返回', () => {
    const issues = findTemplateIssues('{{ .bad }} 和 {{ .bad }}')
    expect(issues).toEqual(['变量引用格式不正确：{{ .bad }}'])
  })
})

describe('buildVariableRef', () => {
  it('生成 {{ node.field }} 形态', () => {
    expect(buildVariableRef('start_1', 'question')).toBe('{{ start_1.question }}')
    expect(buildVariableRef('kb_1', 'context')).toBe('{{ kb_1.context }}')
  })
})
