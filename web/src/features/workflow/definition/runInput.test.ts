import { describe, expect, it } from 'vitest'

import type { StartInput } from '@/api'

import {
  createRunInputFormValues,
  normalizeStartInputs,
  validateRunInputForm,
} from './runInput'

const inputs: StartInput[] = [
  { name: 'question', type: 'string', required: true, description: '问题' },
  { name: 'count', type: 'number', required: false, description: '' },
  { name: 'flag', type: 'boolean', required: false, default: true, description: '' },
  { name: 'meta', type: 'object', required: false, description: '' },
  { name: 'tags', type: 'array', required: false, description: '' },
]

describe('normalizeStartInputs', () => {
  it('从 config.inputs 提取合法项，过滤非法项并补默认值', () => {
    const raw = [
      { name: 'question', type: 'string', required: true, description: '问题' },
      { name: 'count', type: 'number' },
      { name: 'weird', type: 'unknown' },
      { type: 'string' },
      null,
      'x',
    ]
    expect(normalizeStartInputs(raw)).toEqual([
      { name: 'question', type: 'string', required: true, description: '问题' },
      { name: 'count', type: 'number', required: false, description: '' },
      { name: 'weird', type: 'string', required: false, description: '' },
    ])
    expect(normalizeStartInputs(null)).toEqual([])
    expect(normalizeStartInputs({})).toEqual([])
  })
})

describe('createRunInputFormValues', () => {
  it('按默认值预填各类型表单值', () => {
    const values = createRunInputFormValues([
      { name: 's', type: 'string', required: false, default: 'hi', description: '' },
      { name: 'n', type: 'number', required: false, default: 5, description: '' },
      { name: 'b', type: 'boolean', required: false, default: true, description: '' },
      { name: 'o', type: 'object', required: false, default: { a: 1 }, description: '' },
      { name: 'a', type: 'array', required: false, default: [1, 'x'], description: '' },
      { name: 's2', type: 'string', required: true, description: '' },
      { name: 'n2', type: 'number', required: true, description: '' },
      { name: 'b2', type: 'boolean', required: true, description: '' },
      { name: 'o2', type: 'object', required: true, description: '' },
    ])
    expect(values).toEqual({
      s: 'hi',
      n: '5',
      b: true,
      o: '{"a":1}',
      a: '[1,"x"]',
      s2: '',
      n2: '',
      b2: false,
      o2: '',
    })
  })
})

describe('validateRunInputForm', () => {
  it('全类型合法输入转换为正确类型的 input 对象', () => {
    const result = validateRunInputForm(inputs, {
      question: '怎么退款',
      count: '42',
      flag: true,
      meta: '{"a": 1}',
      tags: '["x", "y"]',
    })
    expect(result).toEqual({
      ok: true,
      input: { question: '怎么退款', count: 42, flag: true, meta: { a: 1 }, tags: ['x', 'y'] },
    })
    if (result.ok) {
      expect(typeof result.input.count).toBe('number')
    }
  })

  it('必填缺失报错', () => {
    const result = validateRunInputForm(inputs, {
      question: '   ',
      count: '',
      flag: false,
      meta: '',
      tags: '',
    })
    expect(result.ok).toBe(false)
    if (!result.ok) {
      expect(result.errors.question).toBe('必填')
    }
  })

  it('number 不接受非数字字符串，空的可选值不发送', () => {
    const bad = validateRunInputForm(inputs, {
      question: 'q',
      count: 'abc',
      flag: false,
      meta: '',
      tags: '',
    })
    expect(bad.ok).toBe(false)
    if (!bad.ok) expect(bad.errors.count).toBe('请输入合法的数字')

    const ok = validateRunInputForm(inputs, {
      question: 'q',
      count: '',
      flag: false,
      meta: '',
      tags: '',
    })
    expect(ok).toEqual({ ok: true, input: { question: 'q', flag: false } })
  })

  it('object / array 校验 JSON 合法性并检查类型', () => {
    const invalidJson = validateRunInputForm(inputs, {
      question: 'q',
      count: '',
      flag: false,
      meta: '{bad',
      tags: '',
    })
    expect(invalidJson.ok).toBe(false)
    if (!invalidJson.ok) expect(invalidJson.errors.meta).toBe('请输入合法的 JSON')

    const wrongObject = validateRunInputForm(inputs, {
      question: 'q',
      count: '',
      flag: false,
      meta: '[1,2]',
      tags: '',
    })
    expect(wrongObject.ok).toBe(false)
    if (!wrongObject.ok) expect(wrongObject.errors.meta).toContain('JSON 对象')

    const wrongArray = validateRunInputForm(inputs, {
      question: 'q',
      count: '',
      flag: false,
      meta: '',
      tags: '{"a":1}',
    })
    expect(wrongArray.ok).toBe(false)
    if (!wrongArray.ok) expect(wrongArray.errors.tags).toContain('JSON 数组')
  })

  it('必填的 object / number 为空时报必填', () => {
    const result = validateRunInputForm(
      [
        { name: 'meta', type: 'object', required: true, description: '' },
        { name: 'count', type: 'number', required: true, description: '' },
      ],
      { meta: '', count: '' },
    )
    expect(result.ok).toBe(false)
    if (!result.ok) {
      expect(result.errors.meta).toBe('必填')
      expect(result.errors.count).toBe('必填')
    }
  })
})
