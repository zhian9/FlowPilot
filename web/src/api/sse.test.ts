import { describe, expect, it } from 'vitest'

import { parseSseStream, type SseMessage } from './sse'

function streamFromChunks(chunks: (string | Uint8Array)[]): ReadableStream<Uint8Array> {
  const encoder = new TextEncoder()
  return new ReadableStream<Uint8Array>({
    start(controller) {
      for (const chunk of chunks) {
        controller.enqueue(typeof chunk === 'string' ? encoder.encode(chunk) : chunk)
      }
      controller.close()
    },
  })
}

async function collect(chunks: (string | Uint8Array)[]): Promise<SseMessage[]> {
  const messages: SseMessage[] = []
  for await (const message of parseSseStream(streamFromChunks(chunks))) {
    messages.push(message)
  }
  return messages
}

describe('parseSseStream', () => {
  it('解析 id / event / data 三行格式的事件', async () => {
    const messages = await collect([
      'id: 17\nevent: node.finished\ndata: {"runId":1024,"nodeId":"llm_1"}\n\n',
    ])
    expect(messages).toEqual([
      { id: '17', event: 'node.finished', data: '{"runId":1024,"nodeId":"llm_1"}' },
    ])
  })

  it('忽略心跳注释行，注释块不产生事件', async () => {
    const messages = await collect([
      ': ping\n\n',
      'id: 2\nevent: run.log\n: keep-alive\ndata: {"id":2}\n\n',
      ': ping\n\n',
    ])
    expect(messages).toEqual([{ id: '2', event: 'run.log', data: '{"id":2}' }])
  })

  it('支持跨 chunk 截断（含 \\r\\n 被拆分到两个 chunk）', async () => {
    const messages = await collect([
      'id: 1\r',
      '\nevent: node.finished\r\nda',
      'ta: {"x":',
      '2}\r\n\r',
      '\n',
      'id: 2\r\nevent: run.finished\r\ndata: {"status":"succeeded"}\r\n\r\n',
    ])
    expect(messages).toEqual([
      { id: '1', event: 'node.finished', data: '{"x":2}' },
      { id: '2', event: 'run.finished', data: '{"status":"succeeded"}' },
    ])
  })

  it('一个 chunk 内多个事件 + 多行 data 以换行连接', async () => {
    const messages = await collect([
      'event: run.snapshot\ndata: {"id":1}\n\nevent: run.log\ndata: line1\ndata: line2\n\n',
    ])
    expect(messages).toEqual([
      { id: null, event: 'run.snapshot', data: '{"id":1}' },
      { id: null, event: 'run.log', data: 'line1\nline2' },
    ])
  })

  it('流结束时解析最后一个没有空行结尾的事件', async () => {
    const messages = await collect(['event: run.finished\ndata: {"ok":true}'])
    expect(messages).toEqual([{ id: null, event: 'run.finished', data: '{"ok":true}' }])
  })

  it('正确处理被 chunk 截断的 UTF-8 多字节字符', async () => {
    const encoder = new TextEncoder()
    const bytes = encoder.encode('event: run.log\ndata: {"message":"节点执行完成"}\n\n')
    // 在中文 UTF-8 字节中间切分
    const chunks: Uint8Array[] = [bytes.slice(0, 32), bytes.slice(32, 35), bytes.slice(35)]
    const messages = await collect(chunks)
    expect(messages).toEqual([
      { id: null, event: 'run.log', data: '{"message":"节点执行完成"}' },
    ])
  })

  it('只有 data 时也产出事件；无 data 的块忽略', async () => {
    const messages = await collect(['event: ping\n\nid: 3\ndata: hello\n\n'])
    expect(messages).toEqual([{ id: '3', event: null, data: 'hello' }])
  })
})
