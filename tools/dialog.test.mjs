import test from 'node:test'
import assert from 'node:assert/strict'
import { check, choose, dialog, field, pairing, textArea } from '../frontend/shared/forms.js'

test('公共表单将用户内容作为文本，不能产生额外表单元素', () => {
  const hostile = '"><img src=x onerror="alert(1)"></textarea><option>中文&'
  for (const html of [
    field(hostile, hostile, hostile),
    check(hostile, hostile, true),
    choose(hostile, hostile, hostile, [hostile]),
    textArea(hostile, hostile, hostile),
    dialog(hostile, '', hostile, hostile),
  ]) {
    assert.doesNotMatch(html, /<img|<option>/)
    assert.match(html, /&lt;img/)
  }
})

test('原生日期时间、端口选项及配对入口保留原有表单语义', () => {
  assert.match(
    field('date', '日期', '2026-12-29', 'date', 'required'),
    /type="date" name="date" value="2026-12-29" required/,
  )
  assert.match(field('time', '时间', '15:00', 'time'), /type="time".*value="15:00"/)
  assert.match(choose('port', '端口', '465', [465, 587]), /<option selected>465/)
  assert.match(pairing(), /id="pairing".*type="password".*autofocus.*type="submit"/s)
  assert.match(dialog('账单 · &lt;旧标题&gt;', ''), /账单 · &lt;旧标题&gt;/)
})
