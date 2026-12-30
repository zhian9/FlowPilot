import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'

import { ResultView } from './ResultView'
import { TaskChecklist } from './TaskChecklist'

const tasks = [
  { id: 'day1-t1', title: '阅读第一章', date: 'Day 1', detail: '完成笔记' },
  { id: 'day1-t2', title: '完成练习', date: 'Day 1' },
  { id: 'day2-t1', title: '复习总结', date: 'Day 2' },
  { id: 'anytime-t1', title: '随时回顾' },
]

describe('TaskChecklist 渲染', () => {
  it('分组标题、checkbox、标题/说明与进度展示，未提供 runId 时只读', () => {
    const html = renderToStaticMarkup(createElement(TaskChecklist, { tasks }))
    expect(html).toContain('data-testid="task-checklist"')
    expect(html).toContain('每日任务清单')
    expect(html).toContain('已完成 0 / 4')
    expect(html).toContain('data-testid="task-checklist-group-label-0"')
    expect(html).toContain('Day 1')
    expect(html).toContain('Day 2')
    expect(html).toContain('未分组')
    expect(html).toContain('阅读第一章')
    expect(html).toContain('完成笔记')
    expect(html).toContain('data-testid="task-checklist-checkbox-day1-t1"')
    expect(html).toMatch(/type="checkbox"[^>]*disabled/)
    expect(html).toContain('data-testid="task-checklist-readonly"')
  })

  it('当前用户是触发者时 checkbox 可操作且不显示只读提示', () => {
    const html = renderToStaticMarkup(
      createElement(TaskChecklist, {
        tasks,
        runId: 12,
        currentUserId: 8,
        triggeredBy: 8,
      }),
    )
    expect(html).not.toContain('data-testid="task-checklist-readonly"')
    expect(html).not.toContain('disabled=""')
  })

  it('非触发者按只读展示并提示', () => {
    const html = renderToStaticMarkup(
      createElement(TaskChecklist, {
        tasks,
        runId: 12,
        currentUserId: 7,
        triggeredBy: 8,
      }),
    )
    expect(html).toContain('data-testid="task-checklist-readonly"')
    expect(html).toMatch(/type="checkbox"[^>]*disabled/)
  })
})

describe('ResultView 集成任务清单', () => {
  it('在主结果下方渲染清单，合法 tasks 不进入原始数据折叠区', () => {
    const html = renderToStaticMarkup(
      createElement(ResultView, {
        value: { answer: '# 计划', tasks },
        testId: 'test-result',
        runId: 12,
        currentUserId: 8,
        triggeredBy: 8,
      }),
    )
    expect(html).toContain('<h1')
    expect(html).toContain('>计划</h1>')
    expect(html).toContain('data-testid="task-checklist"')
    expect(html).toContain('已完成 0 / 4')
    expect(html).not.toContain('data-testid="test-result-complex"')
  })

  it('仅含 tasks 的结果也能渲染清单且不显示空结果占位', () => {
    const html = renderToStaticMarkup(
      createElement(ResultView, {
        value: { tasks },
        testId: 'test-result',
      }),
    )
    expect(html).toContain('data-testid="task-checklist"')
    expect(html).not.toContain('data-view-mode="empty"')
    expect(html).toContain('data-testid="task-checklist-readonly"')
  })
})
