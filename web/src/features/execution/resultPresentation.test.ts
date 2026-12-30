import { describe, expect, it } from 'vitest'

import {
  buildJsonDownload,
  buildMarkdownDownload,
  hasMarkdownDownload,
  presentResult,
} from './resultPresentation'

describe('presentResult', () => {
  it('字符串输出作为 Markdown 主结果', () => {
    const result = presentResult('# 标题\n\n- 条目')
    expect(result.isEmpty).toBe(false)
    expect(result.markdown).toBe('# 标题\n\n- 条目')
    expect(result.meta).toEqual([])
    expect(result.complex).toEqual({})
    expect(result.rawJson).toBe('"# 标题\\n\\n- 条目"')
    expect(result.copyText).toBe('# 标题\n\n- 条目')
  })

  it('对象输出优先按字段优先级选择 Markdown 主结果，其余简单字段作为元信息', () => {
    const output = {
      summary: '低优先级',
      answer: '# 结论\n\n- 第一项',
      approved: true,
      comment: '同意退款',
      iterations: 2,
      weeks: [1, 2, 3],
    }
    const result = presentResult(output)
    expect(result.markdown).toBe('# 结论\n\n- 第一项')
    expect(result.meta).toEqual([
      { key: 'summary', value: '低优先级' },
      { key: 'approved', value: 'true' },
      { key: 'comment', value: '同意退款' },
      { key: 'iterations', value: '2' },
    ])
    expect(result.complex).toEqual({ weeks: [1, 2, 3] })
    expect(result.copyText).toBe('# 结论\n\n- 第一项')
    expect(result.rawJson).toContain('"approved": true')
  })

  it.each([
    ['markdown', { answer: 'a', markdown: 'm' }, 'm'],
    ['answer', { content: 'c', answer: 'a' }, 'a'],
    ['content', { text: 't', content: 'c' }, 'c'],
    ['text', { result: 'r', text: 't' }, 't'],
    ['result', { summary: 's', result: 'r' }, 'r'],
    ['summary', { summary: 's' }, 's'],
  ])('Markdown 字段优先级：%s', (_name, output, expected) => {
    expect(presentResult(output).markdown).toBe(expected)
  })

  it('无字符串候选字段时只展示元信息 / 复杂字段，复制回退为原始 JSON', () => {
    const result = presentResult({ approved: false, count: 0, detail: { a: 1 } })
    expect(result.markdown).toBeNull()
    expect(result.meta).toEqual([
      { key: 'approved', value: 'false' },
      { key: 'count', value: '0' },
    ])
    expect(result.complex).toEqual({ detail: { a: 1 } })
    expect(result.copyText).toBe(result.rawJson)
  })

  it('识别截断预览结构', () => {
    const result = presentResult({ truncated: true, preview: '前 4KB 文本' })
    expect(result.truncated).toBe(true)
    expect(result.preview).toBe('前 4KB 文本')
    expect(result.markdown).toBeNull()
    expect(result.copyText).toBe('前 4KB 文本')
    expect(hasMarkdownDownload(result)).toBe(false)
  })

  it('空结果：null / undefined / 空字符串 / 空对象 / 空数组', () => {
    expect(presentResult(null).isEmpty).toBe(true)
    expect(presentResult(undefined).isEmpty).toBe(true)
    expect(presentResult('   ').isEmpty).toBe(true)
    expect(presentResult({}).isEmpty).toBe(true)
    expect(presentResult([]).isEmpty).toBe(true)
  })

  it('合法 tasks 被解析并从复杂字段消费，原始 JSON 仍保留完整输出', () => {
    const output = {
      answer: '# 学习计划',
      tasks: [
        { id: 'day1-t1', title: '阅读第一章', date: 'Day 1', detail: '完成笔记' },
        { id: 'day2-t1', title: '复习总结', date: 'Day 2' },
      ],
    }
    const result = presentResult(output)
    expect(result.tasks).toEqual(output.tasks)
    expect(result.complex).toEqual({})
    expect(result.markdown).toBe('# 学习计划')
    expect(result.rawJson).toContain('"tasks"')
    expect(result.rawJson).toContain('day1-t1')
  })

  it('仅 tasks 的输出非空；非法 tasks 不展示清单且按普通字段处理', () => {
    const tasksOnly = presentResult({ tasks: [{ id: 't1', title: '任务' }] })
    expect(tasksOnly.isEmpty).toBe(false)
    expect(tasksOnly.tasks).toEqual([{ id: 't1', title: '任务' }])
    expect(tasksOnly.markdown).toBeNull()

    const invalid = presentResult({ answer: 'ok', tasks: [{ id: 'bad id', title: '任务' }] })
    expect(invalid.tasks).toBeNull()
    expect(invalid.complex).toEqual({ tasks: [{ id: 'bad id', title: '任务' }] })
  })
})

describe('结果下载内容', () => {
  it('有 Markdown 时生成 .md 下载；始终可生成 .json 下载', () => {
    const presentation = presentResult({ answer: '# hi', count: 1 })
    expect(buildMarkdownDownload(presentation, 'run-1-result')).toEqual({
      filename: 'run-1-result.md',
      content: '# hi',
      mimeType: 'text/markdown;charset=utf-8',
    })
    expect(buildJsonDownload(presentation, 'run-1-result')).toEqual({
      filename: 'run-1-result.json',
      content: presentation.rawJson,
      mimeType: 'application/json;charset=utf-8',
    })
  })

  it('无 Markdown 时不生成 .md 下载', () => {
    const presentation = presentResult({ approved: true })
    expect(hasMarkdownDownload(presentation)).toBe(false)
    expect(buildMarkdownDownload(presentation)).toBeNull()
    expect(buildJsonDownload(presentation).filename).toBe('result.json')
  })
})
