import test from 'node:test'
import assert from 'node:assert/strict'
import { expandTemplate, templateValues } from '../frontend/pages/knowledge/template-values.js'
import { matches, replaceMatches, tableOfContents } from '../frontend/pages/knowledge/editor-text.js'

test('模板全部变量使用同一时刻，跨年、时区和午夜正确', () => {
  const now = new Date('2026-12-31T16:02:03Z')
  const args = { zone: 'Asia/Shanghai', title: '标题', book: '书', folder: '目录' }
  assert.equal(
    expandTemplate(
      '{{date}} {{time}} {{datetime}} {{year}} {{month}} {{day}} {{weekday}} {{title}} {{book}} {{folder}}',
      args,
      now,
    ),
    '2027-01-01 00:02:03 2027-01-01 00:02:03 2027 01 01 星期五 标题 书 目录',
  )
  assert.equal(templateValues({ zone: 'America/Los_Angeles' }, now).date, '2026-12-31')
})
test('模板不递归、不求值，未知变量及 Markdown 资源保留', () => {
  const raw = '{{Date.now()}} {{constructor}} {{missing}} [[文档]] ![图](assets/a.png) $&'
  assert.equal(expandTemplate('{{title}} ' + raw, { title: '{{book}} $&', book: '不展开' }), '{{book}} $& ' + raw)
  assert.throws(() => expandTemplate('{{title}}'.repeat(20000), { title: 'x'.repeat(200) }), /大小/)
})
test('查找使用字面量，偏移支持中文及表情，限制大结果', () => {
  assert.deepEqual(matches('📘a[a[', 'a['), [2, 4])
  assert.deepEqual(matches('aaa', 'aa'), [0])
  assert.deepEqual(matches('文本', ''), [])
  assert.equal(replaceMatches('aa', 'a', '$&', 2), '$&$&')
  assert.throws(() => replaceMatches('a'.repeat(4096), 'a', 'b'.repeat(1024), 4096), /大小/)
})
test('目录保留重复标题锚点和层级，转义链接标签', () => {
  assert.equal(
    tableOfContents([
      { level: 1, text: '介绍', anchor: '介绍' },
      { level: 3, text: '[介绍]', anchor: '介绍-1' },
      { level: 1, text: 'A', anchor: 'a' },
    ]),
    '- [介绍](#介绍)\n  - [\\[介绍\\]](#介绍-1)\n- [A](#a)',
  )
})
