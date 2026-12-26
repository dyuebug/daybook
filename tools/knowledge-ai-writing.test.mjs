import test from 'node:test'
import assert from 'node:assert/strict'
import { actions, presets, buildPrompt, tagCandidates, editPlan } from '../frontend/pages/knowledge/ai-writing.js'

test('全部写作操作、预设和附加要求都保留完整材料，不自行读取选区之外的内容', () => {
  assert.equal(new Set(actions.map((item) => item.id)).size, 19)
  assert.equal(new Set(presets.map((item) => item.name)).size, 6)
  const selection = '\n```js\n  alert("示例")\n```\n![图片](assets/example.png)\n  '
  const body = '私有前文' + selection + '私有后文'
  for (const action of actions) {
    const prompt = buildPrompt(action.id, body.slice(4, -4), '使用繁体中文')
    assert.ok(prompt.includes(action.instruction))
    assert.ok(prompt.includes('使用繁体中文'))
    assert.ok(prompt.endsWith(selection))
    assert.doesNotMatch(prompt, /私有/)
  }
  for (const preset of presets) {
    assert.ok(buildPrompt('custom', selection, preset.content).includes(preset.content))
  }
  assert.match(buildPrompt('tags', '正文'), /JSON 字符串数组/)
  const long = '过长材料'.repeat(50000)
  assert.ok(buildPrompt('summarize', long).endsWith(long))
  assert.throws(() => buildPrompt('custom', selection, '  '), /指令/)
  assert.throws(() => buildPrompt('unknown', selection), /操作/)
})

test('已有标签优先且保留原名，兼容 JSON、代码围栏与普通列表', () => {
  const names = ['Go', '机器学习', 'AI 助手', 'C++']
  const result = '```json\n["新标签","ＧＯ","机 器 学习","GO","ai-助手","C++","C#","C","c"]\n```'
  assert.deepEqual(tagCandidates(result, names), [...names, '新标签', 'C#', 'C'])
  assert.deepEqual(tagCandidates('{"tags":["go", "AI_助手"]}', names), ['Go', 'AI 助手'])
  assert.deepEqual(tagCandidates('- Go\n- JS\n#笔记、学习，编程;js'), ['Go', 'JS', '笔记', '学习', '编程'])
  assert.deepEqual(tagCandidates('["截断",'), [])
  assert.deepEqual(tagCandidates('{"other": "忽略"}'), [])
})

test('候选过滤超长、控制符和非字符串，最多 20 项且优先保留已有标签', () => {
  const limit = '📘'.repeat(64)
  const output = JSON.stringify([false, 1, null, {}, '  ', 'a\nb', limit + 'a', limit])
  assert.deepEqual(tagCandidates(output), [limit])
  const tags = Array.from({ length: 40 }, (_, i) => '标签' + i)
  assert.deepEqual(tagCandidates(JSON.stringify(tags), ['标签39']), ['标签39', ...tags.slice(0, 19)])
})

function apply(kind, body, start, end, result = '新文') {
  const plan = editPlan(kind, body, start, end, result)
  return body.slice(0, plan.start) + plan.text + body.slice(plan.end)
}

test('按 UTF-16 选区替换或插入，不更改周边空白、Markdown 或附件链接', () => {
  const body = '前书📘后\n[附件](assets/a.pdf)'
  assert.equal(apply('replace', body, 1, 4, '  **书**\r\n'), '前  **书**\n后\n[附件](assets/a.pdf)')
  assert.equal(apply('insert', body, 1, 4), '前书📘新文后\n[附件](assets/a.pdf)')
  assert.equal(apply('insert', body, 1, 1), '前新文书📘后\n[附件](assets/a.pdf)')
  assert.equal(apply('below', body, 1, 4), '前书📘后\n\n新文\n\n[附件](assets/a.pdf)')
  assert.equal(apply('below', body, 0, 6), '前书📘后\n\n新文\n\n[附件](assets/a.pdf)')
})

test('追加和下方插入复用已有空行，不重复分段', () => {
  for (const body of ['正文', '正文\n', '正文\n\n']) {
    assert.equal(apply('append', body, 0, 0), '正文\n\n新文')
  }
  assert.equal(apply('append', '', 0, 0), '新文')
  assert.equal(apply('below', '甲\n乙\n\n丙', 0, 3, '\n新文\n'), '甲\n乙\n\n新文\n\n丙')
  assert.equal(apply('below', '甲\n乙', 2, 3), '甲\n乙\n\n新文')
  assert.equal(apply('append', '甲\n乙', 0, 0, '\n  代码  \n\n'), '甲\n乙\n\n  代码  ')
  assert.equal(apply('below', '甲\n乙\n丙', 2, 3), '甲\n乙\n\n新文\n\n丙')
})

test('无效选区、空结果或未知操作不能替换正文', () => {
  for (const [a, b] of [[-1, 0], [2, 1], [0, 3], [1.1, 2], [0, NaN], [1, 1]]) {
    assert.throws(() => editPlan('replace', '原文', a, b, '新文'))
  }
  assert.throws(() => editPlan('below', '原文', 0, 0, '新文'))
  assert.throws(() => editPlan('replace', '原文', 0, 2, ' \t\r\n'))
  assert.throws(() => editPlan('other', '原文', 0, 2, '新文'))
})
