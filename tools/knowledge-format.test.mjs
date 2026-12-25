import test from 'node:test'
import assert from 'node:assert/strict'
import { formatSelection, bindFormat } from '../frontend/pages/knowledge/format.js'

function apply(command, value, start = 0, end = value.length) {
  const edit = formatSelection(command, value, start, end)
  const result = value.slice(0, edit.start) + edit.text + value.slice(edit.end)
  assert.ok(edit.from >= 0 && edit.to >= edit.from && edit.to <= result.length)
  return [result, result.slice(edit.from, edit.to), edit.from]
}

test('行内格式可叠加和取消，保持中文、表情与选区', () => {
  for (const [name, mark] of [
    ['bold', '**'],
    ['italic', '*'],
    ['strike', '~~'],
  ]) {
    const formatted = '前' + mark + '书📘' + mark + '后'
    assert.deepEqual(apply(name, '前书📘后', 1, 4), [formatted, '书📘', mark.length + 1])
    assert.deepEqual(apply(name, formatted, mark.length + 1, mark.length + 4), ['前书📘后', '书📘', 1])
  }
  assert.deepEqual(apply('italic', '**书**', 2, 3), ['***书***', '书', 3])
  assert.deepEqual(apply('bold', ''), ['**文字**', '文字', 2])
  assert.deepEqual(apply('link', '书'), ['[书](https://)', 'https://', 4])
  assert.equal(apply('link', '[1]')[0], '[\\[1\\]](https://)')
})

test('按行替换标题，支持六级、还原正文和首行空白', () => {
  for (let i = 1; i <= 6; i++) {
    const heading = '#'.repeat(i) + ' 第一节'
    assert.deepEqual(apply('h' + i, '## 第一节', 4, 4), [heading, '', i + 2])
    assert.deepEqual(apply('paragraph', heading), ['第一节', '第一节', 0])
  }
  assert.deepEqual(apply('h1', '\n下一行', 0, 0), ['# \n下一行', '', 2])
})

test('多行选区按行处理，截止行首不影响下一行', () => {
  const groups = {
    quote: '> 甲\n> 乙',
    bullet: '- 甲\n- 乙',
    ordered: '1. 甲\n2. 乙',
    task: '- [ ] 甲\n- [ ] 乙',
  }
  for (const [name, expected] of Object.entries(groups)) {
    assert.deepEqual(apply(name, '前\n甲\n乙\n丙', 2, 6), ['前\n' + expected + '\n丙', expected, 2])
    assert.equal(apply(name, expected)[0], '甲\n乙')
  }
  assert.equal(apply('ordered', groups.bullet)[0], groups.ordered)
  assert.equal(apply('bullet', groups.task)[0], groups.bullet)
  assert.equal(apply('task', '1. 甲\n  2. 乙')[0], '- [ ] 甲\n  - [ ] 乙')
})

test('中文组词期间忽略格式命令，兼容无原生插入能力的文本框', () => {
  const controller = new AbortController()
  const bar = new EventTarget()
  const source = new EventTarget()
  let composing = true,
    inputs = 0
  Object.assign(source, {
    value: '测试',
    selectionStart: 0,
    selectionEnd: 2,
    ownerDocument: {},
    focus() {},
    setRangeText(text) {
      this.value = text
    },
    setSelectionRange(start, end) {
      this.selectionStart = start
      this.selectionEnd = end
    },
  })
  source.addEventListener('input', () => inputs++)
  bar.closest = () => ({ dataset: { format: 'bold' } })
  const press = () =>
    source.dispatchEvent(Object.assign(new Event('keydown', { cancelable: true }), { key: 'b', ctrlKey: true }))
  bindFormat(bar, source, controller.signal, () => composing)
  assert.equal(press(), true)
  bar.dispatchEvent(new Event('click'))
  assert.equal(inputs, 0)
  composing = false
  assert.equal(press(), false)
  assert.equal(inputs, 1)
  assert.deepEqual([source.value, source.selectionStart, source.selectionEnd], ['**测试**', 2, 4])
  controller.abort()
  assert.equal(press(), true)
  assert.equal(inputs, 1)
})

test('Tab 和 Shift+Tab 支持光标、选区与已有制表符', () => {
  assert.deepEqual(apply('indent', '甲乙', 1, 1), ['甲  乙', '', 3])
  assert.deepEqual(apply('indent', '甲\n乙'), ['  甲\n  乙', '  甲\n  乙', 0])
  assert.deepEqual(apply('outdent', '  甲\n\t乙'), ['甲\n乙', '甲\n乙', 0])
  assert.deepEqual(apply('outdent', '  甲', 1, 1), ['甲', '', 0])
  assert.deepEqual(apply('outdent', '甲', 1, 1), ['甲', '', 1])
})

test('块级插入保留原文，代码围栏长于选中的反引号串', () => {
  const code = '```js\n1\n```'
  assert.deepEqual(apply('code', code), ['````\n' + code + '\n````\n', code, 5])
  assert.deepEqual(apply('code', '前后', 1, 1), ['前\n```\n\n```\n后', '', 6])
  assert.deepEqual(apply('rule', '正文'), ['正文\n\n---\n\n', '', 9])
  const [table, selection] = apply('table', '正文')
  assert.ok(table.startsWith('正文\n\n| 列一 | 列二 |\n| --- | --- |'))
  assert.equal(selection, '列一')
})
