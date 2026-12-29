import { dialog, field, check } from '../../shared/forms.js'
import { esc } from '../../shared/ui.js'
import { s } from '../../shared/state.js'
import { cn, diff } from '../../shared/dates.js'
import { show, modal, error } from '../../app/dialog.js'
import { pictures, change, saveCount } from './api.js'
import {
  actions,
  backgrounds,
  color,
  comparison,
  control,
  countingModes,
  detailHTML,
  options,
  repeats,
  types,
  weekdayText,
} from './cards.js'
import { describe, localDay, shiftDay, validDay } from './dates.js'
import { customDays, dayOffset, defaultMilestones, presetDays } from './milestones.js'
import { bindTimeGrid } from './time-grid-view.js'
import { bindKeyboard } from './keyboard.js'

const dateAttrs = 'min="1900-01-01" max="9998-12-31" required'
const dateField = (key, label, value) => field(key, label, value, 'date', dateAttrs)
const select = (key, label, items, value) =>
  `<label>${label}<select name="${key}">${options(items, value)}</select></label>`
const pair = (a, b) => `<div class="cd-pair">${a}${b}</div>`

// 写入期间用户可以离开或打开另一份表单。迟到的响应只刷新数据，不关闭新弹窗。
export async function persist(ctx, request, message, ...afterSave) {
  const source = modal.firstElementChild
  await request
  if (!source.isConnected || !modal.open) return ctx.saved(message)
  modal.close()
  await ctx.saved(message, ...afterSave)
}

// 与全局弹窗共享关闭、配对处理和错误提示。局部表单在冒泡到通用保存逻辑前消费事件。
export function popup(html, handlers = {}) {
  show('<div class="cd-dialog">' + html + '</div>', () => {
    modal.scrollTop = 0
    const root = modal.firstElementChild
    const form = root.querySelector('form')
    const { dispose } = pictures(root)
    const releaseKeyboard = bindKeyboard(modal)
    let busy = false
    async function run(action, button) {
      if (busy) return
      busy = true
      const submit = button?.type === 'submit'
      const text = button?.textContent
      if (button) button.disabled = true
      if (submit) button.textContent = '保存中…'
      try {
        await action()
      } catch (e) {
        if (!root.isConnected || !modal.open) return
        if (form || e.message === 'PAIR') error(e)
        else {
          let out = root.querySelector('output')
          if (!out) out = root.appendChild(document.createElement('output'))
          out.textContent = e.message
        }
        root.querySelector('output')?.scrollIntoView({ block: 'nearest' })
      } finally {
        if (button) button.disabled = false
        if (submit) button.textContent = text
        busy = false
      }
    }
    root.onclick = (ev) => {
      const btn = ev.target.closest('[data-cd]')
      if (btn) run(() => handlers.click(btn.dataset.cd, form), btn)
    }
    if (form) {
      form.oninput = (ev) => handlers.input?.(form, ev.target.name)
      form.onsubmit = (ev) => {
        ev.stopPropagation()
        ev.preventDefault()
        run(() => handlers.submit(form), ev.submitter)
      }
      form.addEventListener(
        'invalid',
        (ev) => {
          const details = ev.target.closest('details')
          if (details) details.open = true
        },
        true,
      )
      handlers.input?.(form, '')
    }
    const cleanup = handlers.mount?.(root)
    return () => {
      cleanup?.()
      releaseKeyboard()
      dispose()
    }
  })
}

// 概览、搜索和日历没有倒数日页的时钟，详情打开期间单独跟随设备日期。
function watchDay(root, update) {
  const day = localDay()
  const controller = new AbortController()
  const { signal } = controller
  let timer
  function check() {
    clearTimeout(timer)
    if (document.hidden || !modal.open || !root.isConnected) return
    const now = new Date()
    if (localDay(now) !== day) return update()
    const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1)
    timer = setTimeout(check, midnight - now + 30)
  }
  document.addEventListener('visibilitychange', check, { signal })
  window.addEventListener('focus', check, { signal })
  check()
  return () => {
    controller.abort()
    clearTimeout(timer)
  }
}

export function openDetail(ctx, event, more = false) {
  const expanded =
    modal.open &&
    modal.querySelector('[data-event]')?.dataset.event === String(event.id) &&
    modal.querySelector('.cd-time-grid')?.open
  const scrollTop = expanded ? modal.scrollTop : 0
  const html = more
    ? `<h2>${esc(event.title)}</h2>`
    : detailHTML(event, ctx.categories, localDay(), ctx.milestonesEnabled, ctx.workCalendar)
  popup(
    dialog(
      more ? '更多操作' : '事件详情',
      `<div data-event="${event.id}">${html}${actions(event)}</div>` +
        control(more ? 'detail' : 'back', more ? '查看详情' : '返回', 'arrow-left', 'cd-back'),
    ),
    {
      mount(root) {
        if (more) return
        const disposeGrid = bindTimeGrid(root, event, expanded)
        const stop = s.page === 'count' ? null : watchDay(root, () => openDetail(ctx, event))
        return () => {
          stop?.()
          disposeGrid?.()
        }
      },
      async click(action) {
        if (action === 'back') return modal.close()
        if (action === 'detail') return openDetail(ctx, event)
        if (action === 'milestones') return editMilestones(ctx, event)
        if (action === 'edit' || action === 'copy') return openForm(ctx, event, action === 'copy')
        if (action === 'delete') return remove(ctx, event)
        if (action !== 'pin' && action !== 'archive') return
        const key = action === 'pin' ? 'pinned' : 'archived'
        await persist(
          ctx,
          saveCount({ ...event, [key]: !event[key] }),
          action === 'pin'
            ? event.pinned
              ? '已取消置顶'
              : '已置顶'
            : event.archived
              ? '已恢复事件'
              : '已归档，提醒已暂停',
        )
      },
    },
  )
  if (expanded) modal.scrollTop = scrollTop
}

async function remove(ctx, event) {
  if (!confirm('永久删除「' + event.title + '」及其背景图片？此操作无法撤销。')) return
  await persist(ctx, change('delete', { id: event.id }), '倒数日已删除')
}

const leadTimes = { 0: '当天', 1: '提前 1 天', 3: '提前 3 天', 7: '提前 7 天', custom: '自定义' }
const typeIcons = { birthday: '🎂', anniversary: '💐', exam: '✍️', travel: '✈️', goal: '🎯', holiday: '🏮' }

export function weekPicker(days) {
  return `<fieldset class="cd-week"><legend>每周工作日</legend>
    <div>${[...'一二三四五六日']
      .map(
        (name, i) => `<label><input type="checkbox" name="weekdays" value="${i + 1}"
       aria-label="周${name}" ${days.includes(i + 1) ? 'checked' : ''}><span>${name}</span></label>`,
      )
      .join('')}</div></fieldset>`
}
export function weekSelection(form) {
  return [...form.elements.weekdays].filter((box) => box.checked).map((box) => +box.value)
}
function countingFields(e, calendar) {
  if (!calendar) return ''
  return (
    select('countMode', '计算模式', countingModes, e.counting?.mode || 'natural') +
    `<div data-option="week">${weekPicker(e.counting?.weekdays?.length ? e.counting.weekdays : calendar.weekdays)}</div>
    <div data-option="working" class="cd-work-preview">
      <b aria-live="polite"></b>
      <small data-option="shared">每周工作日为${weekdayText(calendar.weekdays)}。</small>
      <small>手动休息和补班优先，未自动计入法定节假日。可在倒数日「⋯ → 工作日设置」维护。</small>
    </div>`
  )
}

function settings(e, calendar) {
  const days = e.reminderDays || 0
  return `<details><summary>高级设置</summary>
    ${countingFields(e, calendar)}
    ${check('includeStartDay', '包含起始日', e.includeStartDay)}
    <small>默认不含较早一天，包含较晚一天。同日为 0 天。工作日只统计符合规则的日期，提醒仍按自然日提前。</small>
    ${pair(field('icon', '图标或 Emoji', e.icon, 'text', 'maxlength="24" placeholder="日历"'), field('color', '主题色', color(e.color), 'color'))}
    ${select('background', '卡片背景', backgrounds, e.background || 'landscape')}
    <div data-option="file">${field('file', e.hasImage ? '更换图片（留空保留）' : '选择图片', '', 'file', 'accept="image/png,image/jpeg"')}
      <small>JPG 或 PNG，最多 5 MiB、长边 4096 像素、1200 万像素。切换到其他背景并保存即可移除。</small></div>
    ${select('repeatType', '重复', repeats, e.repeatType || 'none')}
    <small data-option="lunar">按目标公历日对应的农历月日重复，仅支持 2024–2035 年。闰月从下一年起按同名普通月，短月取月末。</small>
    <div data-option="interval">${field('repeatInterval', '每隔多少天', e.repeatInterval || 2, 'number', 'required min="1" max="36500"')}</div>
    ${check('remind', '开启提醒', e.remind)}
    <div data-option="remind">
      ${pair(select('lead', '提醒日期', leadTimes, Object.hasOwn(leadTimes, days) ? days : 'custom'), field('time', '提醒时间', e.time || '09:00', 'time', 'required'))}
      <div data-option="custom">${field('reminderDays', '提前天数', days, 'number', 'required min="0" max="3650"')}</div>
      <small>页面按设备本地时间提醒。已连接的通知渠道按服务器当地时间发送，接收者可见标题。归档后暂停。</small>
    </div>
    ${field('startDate', '起始日期 · 时间格子', e.startDate, 'date', 'min="1900-01-01" max="9998-12-31"')}
    <small>选填起始日期后，可在详情展开时间格子。起始日计入，目标日到达时为 100%。</small>
    ${check('showProgress', '同时显示时间进度条', e.showProgress)}
    <label>备注<textarea rows="3" name="body">${esc(e.body)}</textarea></label>
  </details>`
}

export function openForm(ctx, e = {}, copy = false) {
  const edit = !!e.id && !copy
  const categories = ctx.categories
    .map((c) => `<option value="${c.id}" ${c.id === e.categoryId ? 'selected' : ''}>${esc(c.name)}</option>`)
    .join('')
  const basic =
    field('title', '事件名称', e.title, 'text', 'required autofocus placeholder="想记住什么日子？"') +
    `<label class="form-field"><span class="cd-date-label">目标日期</span>
      <input type="date" name="date" value="${esc(e.date || ctx.day || localDay())}" ${dateAttrs}></label>` +
    pair(
      select('eventType', '事件类型', types, e.eventType || 'normal'),
      `<label>分类<select name="categoryId"><option value="0">未分类</option>${categories}</select></label>`,
    ) +
    '<small class="cd-type-hint"></small>' +
    check('pinned', '置顶', e.pinned)
  const del = edit ? control('delete', '删除', '', 'danger') : ''
  let touchedIcon = !!e.icon,
    touchedRepeat = !!edit || !!copy
  popup(
    dialog(
      edit ? '编辑倒数日' : copy ? '复制倒数日' : '新建倒数日',
      basic + settings(e, ctx.workCalendar),
      'cd-editor',
      '保存',
      del,
    ),
    {
      click: () => remove(ctx, e),
      input(form, name) {
        const f = form.elements
        if (name === 'weekdays' || name === 'countMode') form.querySelector('output')?.remove()
        if (name === 'icon') touchedIcon = true
        if (name === 'repeatType') touchedRepeat = true
        if (name === 'eventType') {
          const type = f.eventType.value
          if (!touchedIcon) f.icon.value = typeIcons[type] || ''
          if (!touchedRepeat)
            f.repeatType.value = ['birthday', 'anniversary'].includes(type) ? 'yearly' : 'none'
        }
        const type = f.eventType.value
        form.querySelector('.cd-date-label').textContent =
          type === 'birthday' ? '出生日期' : type === 'anniversary' ? '纪念起始日期' : '目标日期'
        form.querySelector('.cd-type-hint').textContent =
          f.repeatType.value === 'none'
            ? ''
            : (f.repeatType.value === 'interval' ? '按自定义间隔' : repeats[f.repeatType.value]) +
              '重复，可在高级设置中更改。'
        const mode = f.countMode?.value || 'natural'
        f.startDate.required = f.showProgress.checked
        const enabled = {
          week: mode === 'custom',
          working: mode !== 'natural',
          shared: mode === 'workday',
          file: f.background.value === 'image',
          lunar: f.repeatType.value === 'lunar',
          interval: f.repeatType.value === 'interval',
          remind: f.remind.checked,
          custom: f.remind.checked && f.lead.value === 'custom',
        }
        for (const row of form.querySelectorAll('[data-option]')) {
          row.hidden = !enabled[row.dataset.option]
          for (const input of row.querySelectorAll('input,select')) input.disabled = row.hidden
        }
        if (enabled.working) {
          const weekdays = weekSelection(form)
          const preview = describe(
            {
              date: f.date.value,
              repeatType: f.repeatType.value,
              repeatInterval: +f.repeatInterval.value,
              includeStartDay: f.includeStartDay.checked,
              counting: { mode, weekdays },
            },
            localDay(),
            ctx.workCalendar,
          )
          form.querySelector('.cd-work-preview b').textContent =
            enabled.week && !weekdays.length
              ? '请至少选择一个工作日'
              : comparison(preview) || '请检查日期和重复规则'
        }
      },
      async submit(form) {
        const f = form.elements
        const title = f.title.value.trim(),
          date = f.date.value
        if (!title || [...title].length > 120) throw new Error('请填写 1 至 120 字的名称')
        if (!validDay(date)) throw new Error('请检查目标日期')
        const startDate = f.startDate.value
        if ((startDate || f.showProgress.checked) && (!validDay(startDate) || startDate >= date))
          throw new Error('起始日期须早于目标日期')
        if (f.repeatType.value === 'lunar' && (date < '2024-01-01' || date > '2035-12-31'))
          throw new Error('农历重复仅支持 2024 至 2035 年的日期')
        const file = f.background.value === 'image' && f.file.files[0]
        if (f.background.value === 'image' && !file && !e.hasImage) throw new Error('请先选择背景图片')
        if (file && (!['image/jpeg', 'image/png'].includes(file.type) || file.size > 5 * 1024 * 1024))
          throw new Error('请选择 5 MiB 以内的 JPG 或 PNG 图片')
        const record = {
          ...e,
          id: edit ? e.id : 0,
          title,
          date,
          body: f.body.value,
          categoryId: +f.categoryId.value,
          eventType: f.eventType.value,
          pinned: f.pinned.checked,
          archived: !!edit && e.archived,
          icon: f.icon.value.trim(),
          color: f.color.value,
          background: f.background.value,
          repeatType: f.repeatType.value,
          repeatInterval: f.repeatType.value === 'interval' ? +f.repeatInterval.value : 0,
          remind: f.remind.checked,
          time: f.remind.checked ? f.time.value : e.time || '',
          reminderDays: !f.remind.checked
            ? e.reminderDays || 0
            : f.lead.value === 'custom'
              ? +f.reminderDays.value
              : +f.lead.value,
          includeStartDay: f.includeStartDay.checked,
          showProgress: f.showProgress.checked,
          startDate,
        }
        if (f.countMode) {
          const mode = f.countMode.value
          const weekdays = mode === 'custom' ? weekSelection(form) : e.counting?.weekdays
          if (mode === 'custom' && !weekdays.length) {
            form.querySelector('details').open = true
            throw new Error('请至少选择一个工作日')
          }
          if (mode !== 'natural' || e.counting) record.counting = { mode, weekdays }
        }
        if (copy) {
          record.created = record.updated = record.sortOrder = 0
          if (record.background === 'image' && !file) record.imageFrom = e.id
        }
        await persist(ctx, saveCount(record, file), copy ? '已复制倒数日' : '已保存倒数日', date)
      },
    },
  )
}

export function milestoneSettings(ctx) {
  const html =
    check('enabled', '启用特殊里程碑', ctx.milestonesEnabled) +
    '<small>在事件详情中查看最近达成和下一次里程碑。每个事件可以单独选择天数和开启提醒。</small>' +
    '<p>关闭后，所有设备的里程碑展示和提醒都会暂停。再次开启会恢复各事件的选择，普通提醒不受影响。</p>'
  popup(dialog('特殊里程碑', html, 'cd-milestone-settings'), {
    async submit(form) {
      const enabled = form.elements.enabled.checked
      await persist(ctx, change('milestones', { enabled }), enabled ? '已开启特殊里程碑' : '已暂停特殊里程碑')
    },
  })
}

const modes = { elapsed: '已满 N 天', ordinal: '第 N 天' }
function editMilestones(ctx, event) {
  const config = event.milestones || defaultMilestones
  const selected = config.days || []
  const custom = selected.filter((n) => !presetDays.includes(n)).join('，')
  const choices = presetDays
    .map(
      (n) =>
        `<label><input type="checkbox" name="days" value="${n}" ${selected.includes(n) ? 'checked' : ''}><span>${n} 天</span></label>`,
    )
    .join('')
  const html =
    check('enabled', '为此事件启用里程碑', config.enabled) +
    `<fieldset class="cd-rules">
      ${select('mode', '天数计算方式', modes, config.mode)}
      <small class="cd-example"></small>
      <div class="cd-choice-head">纪念天数 ${control('choose-days', '清空预设', '', 'cd-tool')}</div>
      <div class="cd-choices">${choices}</div>
      ${field('custom', '自定义天数', custom, 'text', 'placeholder="如 88，666，888" maxlength="1400"')}
      <small>用逗号或空格分隔，含预设最多 128 项。</small>
      ${check('annual', '每个整周年（公历）', config.annual)}
      ${check('remind', '单独开启里程碑提醒', config.remind)}
      <div class="cd-special-time">
        ${field('time', '达成当天提醒时间', config.time || '09:00', 'time', 'required')}
        <small>独立于普通提醒，通过已配置的渠道发送。归档期间暂停。</small>
      </div>
    </fieldset>`
  function update(form) {
    const f = form.elements
    const rules = form.querySelector('.cd-rules')
    rules.hidden = rules.disabled = !f.enabled.checked
    form.querySelector('.cd-special-time').hidden = f.time.disabled = !f.remind.checked
    const first = [...f.days].find((input) => input.checked)
    const btn = form.querySelector('[data-cd=choose-days]')
    btn.textContent = btn.title = first ? '清空预设' : '全选预设'
    btn.setAttribute('aria-label', btn.title)
    const ordinal = f.mode.value === 'ordinal'
    const customDay = Number(f.custom.value.trim().split(/[\s,，、;；]/, 1)[0])
    const n = first
      ? +first.value
      : Number.isInteger(customDay) && customDay > 0 && customDay <= 3000000
        ? customDay
        : 100
    const sample = shiftDay(event.date, dayOffset(n, f.mode.value))
    form.querySelector('.cd-example').textContent =
      (ordinal ? '原始日算第 1 天，向后推 N−1 天。' : '原始日算 0 天，向后推 N 天。') +
      (sample ? `以 ${event.date} 为例，${ordinal ? '第' : '已满'} ${n} 天是 ${sample}。` : '')
  }
  popup(dialog('特殊里程碑', html, 'cd-milestones'), {
    input: update,
    click(action, form) {
      if (action !== 'choose-days') return
      const choices = [...form.elements.days]
      const checked = !choices.some((input) => input.checked)
      for (const choice of choices) choice.checked = checked
      update(form)
    },
    async submit(form) {
      const f = form.elements
      const milestones = { ...config, enabled: f.enabled.checked }
      if (milestones.enabled) {
        const preset = [...f.days].filter((input) => input.checked).map((input) => +input.value)
        const days = [...new Set([...preset, ...customDays(f.custom.value)])].sort((a, b) => a - b)
        if (!days.length && !f.annual.checked) throw new Error('请至少选择一个天数或整周年')
        if (days.length > 128) throw new Error('含预设最多选择 128 个天数')
        const mode = f.mode.value
        if (days.some((n) => !shiftDay(event.date, dayOffset(n, mode))))
          throw new Error('所选天数超出日期范围，请调整至 9998 年以内')
        Object.assign(milestones, {
          days,
          mode,
          annual: f.annual.checked,
          remind: f.remind.checked,
          time: f.time.value || '09:00',
        })
      }
      await persist(
        ctx,
        change('milestones/save', { id: event.id, milestones }),
        '里程碑设置已保存',
        null,
        false,
        event.id,
      )
    },
  })
}

export function manage(ctx, editing = {}) {
  const rows = ctx.categories
    .map(
      (c, i) => `<div class="cd-category">
    <i style="background:${color(c.color)}"></i><b>${esc(c.name)}</b>
    ${i ? control('up:' + i, '上移', 'chevron-up', 'plain', true) : ''}
    ${i + 1 < ctx.categories.length ? control('down:' + i, '下移', 'chevron-down', 'plain', true) : ''}
    ${control('edit:' + i, '修改', 'square-pen', 'plain', true)}${control('delete:' + i, '删除', 'trash-2', 'plain', true)}
  </div>`,
    )
    .join('')
  const fields = pair(
    field('category', editing.id ? '修改名称' : '新分类', editing.name, 'text', 'required maxlength="32"'),
    field('color', '颜色', color(editing.color), 'color'),
  )
  popup(
    dialog(
      '分类管理',
      fields + '<output aria-live="polite"></output>',
      'cd-category',
      editing.id ? '保存' : '添加',
    ) + rows,
    {
      async submit(form) {
        const f = form.elements
        const request = change('categories/save', {
          id: editing.id || 0,
          name: f.category.value.trim(),
          color: f.color.value,
        })
        await persist(ctx, request, '分类已保存', null, true)
      },
      async click(action) {
        const [cmd, index] = action.split(':')
        const category = ctx.categories[index]
        if (cmd === 'edit') return manage(ctx, category)
        if (cmd === 'delete') {
          if (!confirm('删除「' + category.name + '」？相关事件会保留并移至未分类。')) return
          return persist(ctx, change('categories/delete', { id: category.id }), '已删除分类', null, true)
        }
        const ids = ctx.categories.map((c) => c.id)
        const other = +index + (cmd === 'up' ? -1 : 1)
        ;[ids[index], ids[other]] = [ids[other], ids[index]]
        await persist(ctx, change('categories/reorder', { ids }), '分类顺序已更新', null, true)
      },
    },
  )
}

export function calculate(ctx) {
  const today = localDay()
  const calculations = { diff: '两个日期相隔', after: '向后推算', before: '向前推算', ...modes }
  const html =
    select('mode', '计算方式', calculations, 'diff') +
    dateField('from', '起始日期', today) +
    dateField('to', '结束日期', today) +
    field('days', '天数', 100, 'number', 'min="1" max="3000000" required') +
    '<div class="cd-presets">' +
    [100, 1000, 10000].map((n) => control(String(n), '第 ' + n + ' 天', '', 'soft')).join('') +
    '</div><output></output>'
  let result
  function update(form) {
    const { mode, from, to, days } = form.elements
    const between = mode.value === 'diff'
    to.disabled = to.parentElement.hidden = !between
    days.disabled = days.parentElement.hidden = between
    form.querySelector('.cd-presets').hidden = mode.value !== 'ordinal'
    const offset = mode.value === 'before' ? -days.value : dayOffset(+days.value, mode.value)
    result = between ? to.value : shiftDay(from.value, offset)
    const valid = validDay(result) && validDay(from.value) && (between || days.validity.valid)
    form.querySelector('output').textContent = valid
      ? (between ? '相隔 ' + Math.abs(diff(result, from.value)) + ' 天 · ' : '') + cn(result)
      : '请检查日期或天数'
    form.querySelector('.primary').disabled = !valid
  }
  popup(dialog('日期计算器', html, 'cd-calc', '新建倒数日'), {
    input: update,
    click(n, form) {
      form.elements.days.value = n
      update(form)
    },
    submit() {
      if (validDay(result)) openForm(ctx, { date: result })
    },
  })
}
