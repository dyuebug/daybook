import test from 'node:test'
import assert from 'node:assert/strict'
import { uploadQueue, sendAttachment } from '../frontend/pages/knowledge/uploads.js'

const tick = () => new Promise((resolve) => setImmediate(resolve))

function setup(value = '前后', at = 1) {
  const controller = new AbortController()
  const source = Object.assign(new EventTarget(), {
    value,
    selectionStart: at,
    selectionEnd: at,
    ownerDocument: {},
    setSelectionRange(start, end) {
      this.selectionStart = start
      this.selectionEnd = end
    },
    setRangeText(text, start, end) {
      this.value = this.value.slice(0, start) + text + this.value.slice(end)
    },
  })
  let changes = 0
  source.addEventListener('input', () => changes++)
  function input(value, caret) {
    source.value = value
    source.setSelectionRange(caret, caret)
    source.dispatchEvent(new Event('input'))
  }
  const requests = []
  function send(file, signal) {
    return new Promise((resolve, reject) => requests.push({ file, signal, resolve, reject }))
  }
  const rows = new Map()
  const notify = (item, message) => (message ? rows.set(item, message) : rows.delete(item))
  const queue = uploadQueue(source, send, notify, controller.signal, () => source.composing)
  return { source, queue, input, requests, rows, controller, changes: () => changes }
}

test('串行上传，保留中文与表情、选区和上传期间的输入，仅成功后触发自动保存', async () => {
  const { source, queue, input, requests, changes } = setup()
  queue.add(['图片.png', '附件.md'])
  assert.equal(requests.length, 1)
  assert.equal(changes(), 0)
  input('📖前后', 2)
  input('📖前继续输入后', 7)
  requests[0].resolve('![图片](a)')
  await tick()
  assert.equal(requests[1].file, '附件.md')
  assert.equal(source.value, '📖前\n![图片](a)\n继续输入后')
  assert.equal(source.selectionEnd, source.value.length - 1)
  source.setSelectionRange(0, 2)
  requests[1].resolve('[附件](b)')
  await tick()
  assert.equal(source.value, '📖前\n![图片](a)\n[附件](b)\n继续输入后')
  assert.deepEqual([source.selectionStart, source.selectionEnd], [0, 2])
  assert.equal(changes(), 4)
  assert.equal(queue.pending(), false)
})

test('首项失败不阻止下一项，重试后恢复原顺序', async () => {
  const { source, queue, requests, rows } = setup()
  queue.add(['甲', '乙'])
  requests[0].reject(new TypeError('network'))
  await tick()
  const [item] = rows.keys()
  assert.match(rows.get(item), /上传失败/)
  requests[1].resolve('乙')
  await tick()
  assert.equal(source.value, '前\n乙\n后')
  queue.retry(item)
  assert.equal(requests[2].file, '甲')
  requests[2].resolve('甲')
  await tick()
  assert.equal(source.value, '前\n甲\n乙\n后')
  assert.equal(rows.size, 0)
})

test('手动取消、关闭文档后即使请求返回也不得写入，排队项不再发送', async () => {
  const { source, queue, requests, rows, controller, changes } = setup()
  queue.add(['甲', '乙', '丙'])
  queue.cancel(rows.keys().next().value)
  assert.ok(requests[0].signal.aborted)
  requests[0].resolve('甲')
  await tick()
  controller.abort()
  assert.ok(requests[1].signal.aborted)
  requests[1].resolve('乙')
  await tick()
  assert.equal(requests.length, 2)
  assert.equal(source.value, '前后')
  assert.equal(rows.size, 0)
  assert.equal(changes(), 0)
})

test('中文组词中等待确认，重复字符前插入和删除时跟踪实际光标', async () => {
  const { source, queue, requests, input, changes } = setup('哈哈哈哈', 2)
  queue.add(['图'])
  source.composing = true
  input('哈哈哈哈哈', 1)
  input('哈哈哈哈', 3)
  requests[0].resolve('图')
  await tick()
  assert.equal(source.value, '哈哈哈哈')
  source.composing = false
  queue.flush()
  assert.equal(source.value, '哈哈哈\n图\n哈')
  assert.equal(changes(), 3)
})

test('空文件、超限文件不发送，32 MiB 仍可交给服务器验证', async () => {
  const { queue, requests, rows } = setup()
  const limit = 32 * 1024 * 1024
  queue.add([{ size: 0 }, { size: limit + 1 }, { size: limit }])
  assert.equal(requests.length, 1)
  assert.equal(requests[0].file.size, limit)
  requests[0].resolve('成功')
  await tick()
  assert.equal(rows.size, 2)
  for (const message of rows.values()) assert.match(message, /32 MiB/)
  queue.clear()
  assert.equal(queue.pending(), false)
})

test('复用会话请求，上传原始文件及文档身份，Markdown 只写相对路径', async (t) => {
  const file = new File(['文本'], '中文[1].md', { type: 'text/markdown' })
  const path = 'assets/' + 'ab'.repeat(16) + '.md'
  const doc = { id: 'doc', instanceId: 'instance', userId: 'user' }
  const { signal } = new AbortController()
  t.mock.method(globalThis, 'fetch', async (url, options) => {
    assert.equal(url, '/api/knowledge/attachments/upload')
    assert.equal(options.method, 'POST')
    assert.equal(options.headers['X-Daybook'], '1')
    assert.equal(options.headers['Content-Type'], undefined)
    assert.equal(options.signal, signal)
    assert.equal(options.body.get('documentId'), doc.id)
    assert.equal(options.body.get('instanceId'), doc.instanceId)
    assert.equal(options.body.get('userId'), doc.userId)
    assert.equal(await options.body.get('file').text(), '文本')
    return Response.json({ name: file.name, path, mime: file.type })
  })
  assert.equal(await sendAttachment(doc, file, signal), '[中文\\[1\\].md](' + path + ')')
})
