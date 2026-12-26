import { dialog, field } from '../../shared/forms.js'
import { cn } from '../../shared/dates.js'
import { change } from './api.js'
import { control, options } from './cards.js'
import { validDay } from './dates.js'
import { persist, popup, weekPicker, weekSelection } from './dialogs.js'

const kinds = { restDays: '特殊休息日', workDays: '调休工作日' }

function exceptionList(entries) {
  if (!entries.size) return '<small>暂无特殊日期，按星期规则计算。</small>'
  return [...entries.keys()]
    .sort()
    .map((day) => {
      const type = entries.get(day)
      return `<div><time datetime="${day}">${cn(day)}</time>
      <span class="${type}">${type === 'workDays' ? '补班' : '休息'}</span>
      <button class="plain" type="button" data-cd="remove-exception:${day}" aria-label="移除 ${day}">移除</button></div>`
    })
    .join('')
}

export function workCalendarSettings(ctx) {
  const calendar = ctx.workCalendar
  // 编辑期间仅操作临时列表，取消不会改变已生效的日期规则。
  const entries = new Map()
  for (const kind of Object.keys(kinds)) {
    for (const day of calendar[kind]) entries.set(day, kind)
  }
  const html =
    weekPicker(calendar.weekdays) +
    `<small>用于「工作日」模式和详情对照。自定义星期的事件沿用各自的选择。</small>
      <h3>特殊日期</h3>
      <small>手动设置优先于所有星期规则。这里不会自动同步法定节假日和调休。</small>
      <div class="cd-exception-form">
        ${field('exceptionDate', '日期', '', 'date', 'min="1900-01-01" max="9998-12-31"')}
        <label>类型<select name="exceptionType">${options(kinds, 'restDays')}</select></label>
        ${control('add-exception', '添加', '', 'soft')}
      </div>
      <div class="cd-exceptions" aria-live="polite">${exceptionList(entries)}</div>
      <output aria-live="polite"></output>`
  function add(form) {
    const { exceptionDate, exceptionType } = form.elements
    const day = exceptionDate.value
    if (!validDay(day)) throw new Error('请选择有效日期')
    if (entries.has(day)) throw new Error('该日期已设置，如要更改请先移除原记录')
    entries.set(day, exceptionType.value)
    exceptionDate.value = ''
    form.querySelector('.cd-exceptions').innerHTML = exceptionList(entries)
    form.querySelector(`[data-cd="remove-exception:${day}"]`).scrollIntoView({ block: 'nearest' })
  }
  popup(dialog('工作日设置', html, 'cd-work-calendar'), {
    input(form) {
      form.querySelector('output').textContent = ''
    },
    click(action, form) {
      form.querySelector('output').textContent = ''
      if (action === 'add-exception') return add(form)
      const [cmd, day] = action.split(':')
      if (cmd !== 'remove-exception') return
      entries.delete(day)
      form.querySelector('.cd-exceptions').innerHTML = exceptionList(entries)
    },
    async submit(form) {
      const weekdays = weekSelection(form)
      if (!weekdays.length) throw new Error('请至少选择一个工作日')
      if (form.elements.exceptionDate.value) add(form)
      const rules = { weekdays, restDays: [], workDays: [] }
      for (const [day, type] of entries) rules[type].push(day)
      await persist(ctx, change('work-calendar', rules), '工作日设置已保存')
    },
  })
}
