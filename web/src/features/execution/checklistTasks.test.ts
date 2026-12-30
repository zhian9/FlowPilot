import { describe, expect, it } from 'vitest'

import {
  countChecklistProgress,
  groupChecklistTasks,
  hasChecklistTask,
  parseRunTasks,
  type ChecklistTask,
} from './checklistTasks'

const validTasks = [
  { id: 'day1-t1', title: '阅读第一章', date: 'Day 1', detail: '完成笔记' },
  { id: 'day1:t2', title: '完成练习', date: 'Day 1' },
  { id: 'anytime_t1', title: '随时回顾' },
  { id: 'day2.t1', title: '复习总结', date: 'Day 2', detail: '' },
  { id: 'day1-t3', title: '补充任务', date: 'Day 1' },
]

describe('parseRunTasks', () => {
  it('解析合法 tasks（0～200 项，保留可选字段，空 date 归一化为未分组）', () => {
    expect(parseRunTasks({ tasks: validTasks })).toEqual([
      { id: 'day1-t1', title: '阅读第一章', date: 'Day 1', detail: '完成笔记' },
      { id: 'day1:t2', title: '完成练习', date: 'Day 1' },
      { id: 'anytime_t1', title: '随时回顾' },
      { id: 'day2.t1', title: '复习总结', date: 'Day 2', detail: '' },
      { id: 'day1-t3', title: '补充任务', date: 'Day 1' },
    ])
    expect(parseRunTasks({ tasks: [] })).toEqual([])
    expect(parseRunTasks({ tasks: [{ id: 't1', title: '任务', date: '' }] })).toEqual([
      { id: 't1', title: '任务' },
    ])
  })

  it('200 项合法，超过 200 项整体忽略', () => {
    const max = Array.from({ length: 200 }, (_, i) => ({ id: `t${i}`, title: `任务${i}` }))
    expect(parseRunTasks({ tasks: max })).toHaveLength(200)
    const tooMany = [...max, { id: 't200', title: '超限' }]
    expect(parseRunTasks({ tasks: tooMany })).toBeNull()
  })

  it.each([
    ['output 非对象', 'text'],
    ['output 为 null', null],
    ['缺少 tasks', {}],
    ['tasks 非数组', { tasks: {} }],
    ['任务项非对象', { tasks: ['x'] }],
    ['缺少 id', { tasks: [{ title: 't' }] }],
    ['id 为空', { tasks: [{ id: '', title: 't' }] }],
    ['id 非法字符', { tasks: [{ id: 'bad id', title: 't' }] }],
    ['id 超过 64', { tasks: [{ id: 'a'.repeat(65), title: 't' }] }],
    ['id 重复', { tasks: [{ id: 't1', title: 'a' }, { id: 't1', title: 'b' }] }],
    ['缺少 title', { tasks: [{ id: 't1' }] }],
    ['title 为空', { tasks: [{ id: 't1', title: '' }] }],
    ['title 超过 200', { tasks: [{ id: 't1', title: 'x'.repeat(201) }] }],
    ['date 非字符串', { tasks: [{ id: 't1', title: 'a', date: 1 }] }],
    ['date 超过 64', { tasks: [{ id: 't1', title: 'a', date: 'x'.repeat(65) }] }],
    ['detail 非字符串', { tasks: [{ id: 't1', title: 'a', detail: null }] }],
    ['detail 超过 1000', { tasks: [{ id: 't1', title: 'a', detail: 'x'.repeat(1001) }] }],
    ['任一任务非法即整体忽略', { tasks: [{ id: 't1', title: 'ok' }, { id: 'bad id', title: 'bad' }] }],
  ])('非法结构按无清单处理：%s', (_name, output) => {
    expect(parseRunTasks(output)).toBeNull()
  })
})

describe('groupChecklistTasks', () => {
  it('按 date 首次出现顺序分组，缺省归入未分组', () => {
    const tasks = parseRunTasks({ tasks: validTasks }) as ChecklistTask[]
    const groups = groupChecklistTasks(tasks)
    expect(groups.map((group) => group.label)).toEqual(['Day 1', '未分组', 'Day 2'])
    expect(groups.map((group) => group.key)).toEqual(['Day 1', '', 'Day 2'])
    expect(groups[0]?.tasks.map((task) => task.id)).toEqual(['day1-t1', 'day1:t2', 'day1-t3'])
    expect(groups[1]?.tasks.map((task) => task.id)).toEqual(['anytime_t1'])
    expect(groups[2]?.tasks.map((task) => task.id)).toEqual(['day2.t1'])
  })

  it('未分组先出现时排在第一位', () => {
    const groups = groupChecklistTasks([
      { id: 'a', title: 'A' },
      { id: 'b', title: 'B', date: 'Day 2' },
      { id: 'c', title: 'C', date: 'Day 1' },
    ])
    expect(groups.map((group) => group.label)).toEqual(['未分组', 'Day 2', 'Day 1'])
  })
})

describe('countChecklistProgress / hasChecklistTask', () => {
  it('只统计属于当前任务列表的已勾选 id', () => {
    const tasks: ChecklistTask[] = [
      { id: 't1', title: 'A' },
      { id: 't2', title: 'B' },
      { id: 't3', title: 'C' },
    ]
    expect(countChecklistProgress(tasks, new Set(['t1', 't3', 'unknown']))).toEqual({
      completed: 2,
      total: 3,
    })
    expect(countChecklistProgress(tasks, [])).toEqual({ completed: 0, total: 3 })
    expect(countChecklistProgress([], new Set(['t1']))).toEqual({ completed: 0, total: 0 })
  })

  it('taskId 必须存在于合法 tasks 中', () => {
    const output = { tasks: validTasks }
    expect(hasChecklistTask(output, 'day1-t1')).toBe(true)
    expect(hasChecklistTask(output, 'day1')).toBe(false)
    expect(hasChecklistTask({}, 'day1-t1')).toBe(false)
    expect(hasChecklistTask({ tasks: [{ id: 'bad id', title: 'x' }] }, 'bad id')).toBe(false)
  })
})
