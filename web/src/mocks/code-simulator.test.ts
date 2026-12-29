import { describe, expect, it } from 'vitest'

import type { WorkflowDefinitionJson } from '@/api/types'

import { buildRunPlan } from './run-simulator'

function makeDefinition(input: string, code: string): WorkflowDefinitionJson {
  return {
    schemaVersion: 1,
    nodes: [
      {
        id: 'start_1',
        type: 'start',
        name: '开始',
        config: {
          inputs: [{ name: 'data', type: 'object', required: true, description: '' }],
        },
      },
      {
        id: 'code_1',
        type: 'code',
        name: '格式化结果',
        config: { input, code },
      },
      {
        id: 'end_1',
        type: 'end',
        name: '结束',
        config: { outputs: [{ name: 'result', value: '{{ code_1.value }}' }] },
      },
    ],
    edges: [
      { id: 'e1', source: 'start_1', sourceHandle: 'out', target: 'code_1', targetHandle: 'in' },
      { id: 'e2', source: 'code_1', sourceHandle: 'out', target: 'end_1', targetHandle: 'in' },
    ],
  }
}

function runCode(input: string, code: string, data: unknown) {
  let nextId = 1
  const result = buildRunPlan({
    definition: makeDefinition(input, code),
    runId: 1,
    runMode: 'debug',
    triggerSource: 'web_debug',
    rawInput: { data },
    validatedInput: { data },
    chatModelIds: new Set<number>(),
    allocateNodeRunId: () => {
      const id = nextId
      nextId += 1
      return id
    },
  })
  const step = result.plan.find((item) => item.kind === 'node.finished' && item.nodeId === 'code_1')
  return { result, step }
}

describe('mock run simulator code 节点', () => {
  it('执行 ES5.1 函数体并使用深拷贝的 input，输出 {value}', () => {
    const data = { message: 'hello', items: [1, 2, 3] }
    const { result, step } = runCode(
      '{{ start_1.data }}',
      'var out = { total: input.items.length, msg: input.message.toUpperCase() };\nreturn out;',
      data,
    )

    expect(step?.status).toBe('succeeded')
    expect(step?.input).toEqual({
      input: data,
      code: expect.stringContaining('input.items.length'),
    })
    expect(step?.output).toEqual({ value: { total: 3, msg: 'HELLO' } })
    expect(result.finalStatus).toBe('succeeded')
    expect(result.finalOutput).toEqual({ result: { total: 3, msg: 'HELLO' } })
    expect(step?.logs).toBeUndefined()
  })

  it('脚本修改 input 不影响记录的节点输入（入参为深拷贝）', () => {
    const data = { items: [1, 2] }
    const { step } = runCode(
      '{{ start_1.data }}',
      'input.items.push(3); return { items: input.items };',
      data,
    )
    expect(step?.status).toBe('succeeded')
    expect((step?.input as { input: { items: number[] } }).input).toEqual({ items: [1, 2] })
    expect(step?.output).toEqual({ value: { items: [1, 2, 3] } })
  })

  it('字符串输入配合 JSON.parse 可完成转换', () => {
    const { step } = runCode(
      '{{ start_1.data }}',
      'var parsed = JSON.parse(input); return { sum: parsed.a + parsed.b };',
      '{"a":2,"b":5}',
    )
    expect(step?.status).toBe('succeeded')
    expect(step?.output).toEqual({ value: { sum: 7 } })
  })

  it('返回 undefined 视为 null', () => {
    const { step } = runCode('{{ start_1.data }}', 'var x = input; x;', { a: 1 })
    expect(step?.status).toBe('succeeded')
    expect(step?.output).toEqual({ value: null })
  })

  it('语法错误、运行期异常、非 JSON 返回值均失败 CODE_EXECUTION_FAILED', () => {
    const syntax = runCode('{{ start_1.data }}', 'return {', {})
    expect(syntax.step?.status).toBe('failed')
    expect(syntax.step?.errorCode).toBe('CODE_EXECUTION_FAILED')
    expect(syntax.step?.errorMessage).toContain('语法错误')
    expect(syntax.result.finalStatus).toBe('failed')
    expect(syntax.result.finalErrorCode).toBe('CODE_EXECUTION_FAILED')

    const runtime = runCode('{{ start_1.data }}', 'throw new Error("boom");', {})
    expect(runtime.step?.status).toBe('failed')
    expect(runtime.step?.errorCode).toBe('CODE_EXECUTION_FAILED')
    expect(runtime.step?.errorMessage).toContain('boom')

    const fnReturn = runCode('{{ start_1.data }}', 'return function () {};', {})
    expect(fnReturn.step?.status).toBe('failed')
    expect(fnReturn.step?.errorCode).toBe('CODE_EXECUTION_FAILED')

    const cyclic = runCode(
      '{{ start_1.data }}',
      'var a = {}; a.self = a; return a;',
      {},
    )
    expect(cyclic.step?.status).toBe('failed')
    expect(cyclic.step?.errorCode).toBe('CODE_EXECUTION_FAILED')
  })

  it('包含受限标识符（eval/Function/fetch/require/timers 等）的脚本被拒绝', () => {
    for (const code of [
      'return eval("1");',
      'return new Function("return 1")();',
      'return fetch("https://example.com");',
      'return require("fs");',
      'return setTimeout(function () {}, 0);',
      'return setInterval(function () {}, 0);',
      'return process.env;',
      'return window.location;',
    ]) {
      const { step } = runCode('{{ start_1.data }}', code, {})
      expect(step?.status).toBe('failed')
      expect(step?.errorCode).toBe('CODE_EXECUTION_FAILED')
      expect(step?.errorMessage).toContain('受限标识符')
    }
  })

  it('未定义的节点类型仍由运行模拟器按未知节点处理（不影响 code 识别）', () => {
    const { step } = runCode('{{ start_1.data }}', 'return 42;', null)
    expect(step?.status).toBe('succeeded')
    expect(step?.output).toEqual({ value: 42 })
  })
})
