import assert from 'node:assert/strict'
import test from 'node:test'
import { slashAIAllowed, slashChange, slashOptions, slashTrigger } from '../frontend/pages/knowledge/slash.js'

test('斜杠仅在独立行触发，兼容 UTF-16 偏移和下方已有内容', () => {
  const value = '标题🎯\n  /任务\n后文'
  const end = value.indexOf('\n后文')
  assert.deepEqual(slashTrigger(value, end), { start: value.indexOf('/'), end, filter: '任务' })
  for (const s of [
    'https://',
    '/home/a',
    '/test.txt',
    '/usr/',
    'a/b',
    'c:\\tmp/',
    '    /',
    '\t/',
    '//',
    '行内 /',
    '\\/',
    '/a b',
  ]) {
    assert.equal(slashTrigger(s, s.length), undefined, s)
  }
  assert.equal(slashTrigger('/标题后文', 3), undefined)
  assert.equal(slashOptions('usr', true).length, 0)
})

test('围栏代码、长围栏中的短围栏、块公式内不触发，闭合后允许触发', () => {
  for (const fence of ['\x60\x60\x60\x60js\n\x60\x60\x60\n', '  ~~~markdown\n', '$$\n']) {
    const value = fence + '/'
    assert.equal(slashTrigger(value, value.length), undefined)
  }
  const value = '~~~go\n/\n~~~~\n/h1'
  assert.equal(slashTrigger(value, value.length).filter, 'h1')
})

test('18 种命令可过滤，Markdown 插入保留光标与示例选区', () => {
  assert.equal(slashOptions('', true).length, 18)
  assert.equal(slashOptions('', false).length, 17)
  assert.equal(slashOptions('AI', false).length, 0)
  assert.equal(slashOptions('标题', false).length, 3)
  assert.equal(slashOptions('H2', false)[0][0], 'h2')
  assert.equal(slashOptions('tOdO', false)[0][0], 'task')
  const date = () => '2026-04-23'
  assert.equal(slashChange('rule', date, '上一段\n').text, '\n---\n\n')
  assert.equal(slashChange('rule', date, '上一段\n\n').text, '---\n\n')
  const expected = {
    h1: '# ',
    h2: '## ',
    h3: '### ',
    task: '- [ ] ',
    bullet: '- ',
    ordered: '1. ',
    quote: '> ',
    date: date(),
    link: '[[',
    rule: '---\n\n',
    image: '',
    file: '',
    ai: '',
    template: '',
  }
  for (const [id, text] of Object.entries(expected)) assert.equal(slashChange(id, date).text, text)
  for (const [key, selected] of [
    ['table', '列一'],
    ['code', ''],
    ['math', 'E = mc^2'],
    ['mermaid', 'flowchart TD\n  A[开始] --> B[结束]'],
  ]) {
    const { text, from, to } = slashChange(key, date)
    assert.equal(text.slice(from, to), selected)
  }
})

test('AI 菜单须满足当前知识库的实际模型许可', () => {
  const check = (mode, models, modelIds = [], enabled = true) =>
    slashAIAllowed({ enabled, models }, [{ bookId: 'b', mode, modelIds }], 'b')
  const local = [{ id: 'a', local: true }]
  const remote = [{ id: 'b', local: false }]
  assert.equal(check('local', local), true)
  assert.equal(check('local', local, [], false), false)
  assert.equal(check('deny', local), false)
  assert.equal(check('local', remote), false)
  assert.equal(check('selected', remote, ['wrong']), false)
  assert.equal(check('selected', remote, ['b']), true)
  assert.equal(slashAIAllowed({ enabled: true, models: local }, [{ bookId: 'other', mode: 'local' }], 'b'), false)
})
