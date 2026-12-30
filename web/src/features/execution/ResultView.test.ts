import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { ResultView } from './ResultView'

function renderResult(value: unknown): string {
  return renderToStaticMarkup(
    createElement(ResultView, {
      value,
      testId: 'test-result',
      runId: 12,
    }),
  )
}

describe('ResultView Markdown 渲染', () => {
  it('默认渲染标题、列表、粗体、行内代码、代码块、引用、GFM 表格、链接与分隔线', () => {
    const markdown = [
      '# 标题一',
      '',
      '- 条目一',
      '- 条目二',
      '',
      '**粗体** 与 `inline()`',
      '',
      '```js',
      'var x = 1;',
      '```',
      '',
      '> 引用内容',
      '',
      '| 列 | 值 |',
      '| --- | --- |',
      '| A | 1 |',
      '',
      '---',
      '',
      '[示例链接](https://example.com)',
    ].join('\n')
    const html = renderResult({ answer: markdown })

    expect(html).toContain('data-view-mode="rendered"')
    expect(html).toContain('<h1')
    expect(html).toContain('>标题一</h1>')
    expect(html).toContain('<ul')
    expect(html).toContain('<li')
    expect(html).toContain('>条目一</li>')
    expect(html).toContain('<strong')
    expect(html).toContain('>粗体</strong>')
    expect(html).toContain('inline()')
    expect(html).toContain('<pre')
    expect(html).toContain('var x = 1;')
    expect(html).toContain('<blockquote')
    expect(html).toContain('引用内容')
    expect(html).toContain('<table')
    expect(html).toContain('<th')
    expect(html).toContain('列')
    expect(html).toContain('<hr')
    expect(html).toContain('href="https://example.com"')
    expect(html).toContain('target="_blank"')
    expect(html).toContain('rel="noopener noreferrer"')
    // 默认渲染视图不展示原始 JSON pre
    expect(html).not.toContain('data-testid="test-result-raw"')
    // 操作按钮存在
    expect(html).toContain('data-testid="test-result-copy"')
    expect(html).toContain('data-testid="test-result-download-md"')
    expect(html).toContain('data-testid="test-result-download-json"')
    expect(html).toContain('data-testid="test-result-copy-link"')
  })

  it('不渲染原始 HTML，也不执行脚本', () => {
    const html = renderResult({
      answer: '<script>alert(1)</script>\n\n<img src=x onerror=alert(1)>\n\n**安全文本**',
    })
    expect(html).not.toContain('<script')
    expect(html).not.toContain('<img')
    expect(html).not.toContain('onerror')
    expect(html).toContain('>安全文本</strong>')
  })

  it('元信息字段与复杂字段分开展示', () => {
    const html = renderResult({
      answer: '主结果',
      approved: true,
      comment: '同意',
      raw: { nested: 1 },
    })
    expect(html).toContain('data-testid="test-result-markdown"')
    expect(html).toContain('主结果')
    expect(html).toContain('data-testid="test-result-meta"')
    expect(html).toContain('approved')
    expect(html).toContain('true')
    expect(html).toContain('同意')
    expect(html).toContain('data-testid="test-result-complex"')
    expect(html).toContain('原始数据字段')
  })

  it('空结果与截断预览兼容展示', () => {
    const emptyHtml = renderResult(null)
    expect(emptyHtml).toContain('data-view-mode="empty"')
    expect(emptyHtml).toContain('暂无结果')

    const truncatedHtml = renderResult({ truncated: true, preview: '前 4KB 预览' })
    expect(truncatedHtml).toContain('已截断')
    expect(truncatedHtml).toContain('前 4KB 预览')
    expect(truncatedHtml).not.toContain('data-testid="test-result-download-md"')
  })
})
