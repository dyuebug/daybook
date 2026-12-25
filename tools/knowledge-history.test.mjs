import test from 'node:test'
import assert from 'node:assert/strict'
import { compareLines } from '../frontend/pages/knowledge/history.js'

// 分别忽略增加和移除的行，必须可以逐字符还原原版本和当前版本。
function check(before, after) {
  const result = compareLines(before, after)
  const reconstruct = (skip) =>
    result.chunks
      .filter((c) => c.kind !== skip)
      .map((c) => c.text)
      .join('')
  assert.equal(reconstruct('add'), before)
  assert.equal(reconstruct('remove'), after)
  return result
}

test('历史对比保留重复行、中间未改行和 Markdown 原始字符', () => {
  const before = '# 标题\n行一\n重复\n重复\n<script>\n尾行'
  const after = '# 标题\n📘\n重复\n重复\n第二处\n尾行'
  const { chunks } = check(before, after)
  assert.deepEqual(
    chunks.map((c) => c.kind),
    ['same', 'remove', 'add', 'same', 'remove', 'add', 'same'],
  )
  assert.equal(chunks[3].text, '重复\n重复\n')
  assert.equal(chunks[4].text, '<script>\n')
})

test('历史对比处理空文档、空行、末尾换行和 CRLF', () => {
  const samples = ['', '\n', '\n\n', '\na\n', 'a', 'a\n', 'a\r\n', 'ab\n', 'aa\n\nb']
  for (const before of samples) {
    for (const after of samples) {
      if (before === after) assert.deepEqual(compareLines(before, after).chunks, [])
      else check(before, after)
    }
  }
})

test('长文局部编辑只计算变动区，大面积修改按块展示并保留完整内容', () => {
  const context = '相同段落\n'.repeat(22000)
  const local = check(context + '改前\n' + context, context + '改后\n' + context)
  assert.equal(local.grouped, false)
  assert.equal(local.chunks.length, 4)
  assert.equal(check('删除\n'.repeat(1100), '新增\n'.repeat(1100)).grouped, true)
  assert.equal(check('', context).grouped, true)
})
