import test from 'node:test'
import assert from 'node:assert/strict'
import { api, unpair } from '../frontend/shared/api.js'

function run(t, events, onDelta = () => {}, contentType = 'text/event-stream') {
  const body = new ReadableStream({
    start(controller) {
      for (const byte of new TextEncoder().encode(events)) controller.enqueue(Uint8Array.of(byte))
      controller.close()
    },
  })
  t.mock.method(globalThis, 'fetch', async (path, options) => {
    assert.equal(path, '/api/knowledge/ai/generate')
    assert.equal(options.headers['X-Daybook'], '1')
    return new Response(body, { headers: { 'Content-Type': contentType } })
  })
  return api('knowledge/ai/generate', { stream: true }, undefined, undefined, onDelta)
}

const delta = 'event: delta\r\ndata: {"text":"中文🍃"}\r\n\r\n'
const done = 'event: done\ndata: {"usage":{"totalTokens":17}}\n\n'

test('模型事件按单字节到达也能保留中文、表情和用量', async t => {
  const chunks = []
  assert.deepEqual(await run(t, delta + delta + done, chunk => chunks.push(chunk)), {
    text: '中文🍃中文🍃', usage: { totalTokens: 17 },
  })
  assert.deepEqual(chunks, ['中文🍃', '中文🍃'])
})

test('流中断不得把半截结果当作成功', async t => {
  await assert.rejects(run(t, delta), /完成标记/)
})

test('模型错误事件中止已开始的生成', async t => {
  await assert.rejects(run(t, delta + 'event: error\ndata: {"error":"限流"}\n\n'), /限流/)
})

test('流式请求收到 JSON 而非结束事件时拒绝应用', async t => {
  await assert.rejects(run(t, '{"text":"意外结果"}', undefined, 'application/json'), /流式响应/)
})

test('流式生成期间退出会话拒绝后续结果', async t => {
  await assert.rejects(run(t, delta + done, () => unpair(false)), /登录状态/)
})
