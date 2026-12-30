import { checkbox, detail, listsHTML } from './views.js'
import { esc } from '../../shared/ui.js'
import { createSchedule } from './schedule-panel.js'
import { createRelations } from './relations.js'
import { blockText } from './time-block.js'

// 输入期间只更新状态、关联控件和时间戳，避免替换正在组合输入的 DOM。
export function createDetail(panel, { edit, flush, selected, signal, store, layer, toast }) {
  const planner = createSchedule(panel, { selected, signal, store, layer, toast })
  const relations = createRelations(panel, { selected, signal, store, layer, toast })
  const find = q => panel.querySelector(q)
  const field = name => find(`[name="${name}"]`)
  let timed = false, composing = false, id, lastSchedule, lastLists
  function resize() {
    const title = field('title')
    title.style.height = 'auto'
    title.style.height = title.scrollHeight + 'px'
  }
  function paint(t, state, lists, zone, reset = false) {
    if (reset || id !== t.id) {
      id = t.id
      timed = !!(t.startTime || t.dueTime)
      composing = false
      lastSchedule = ''
      panel.innerHTML = detail(t, lists)
    }
    if (lastLists !== lists || field('listId').dataset.current !== String(t.listId)) {
      const list = field('listId')
      list.innerHTML = listsHTML(lists)
      const archived = lists.find(l => l.id === t.listId && l.archivedAt)
      if (archived) {
        const option = new Option(archived.name+'（已归档）',archived.id)
        option.disabled = true
        list.add(option)
      }
      list.dataset.current = t.listId
    }
    lastLists = lists
    panel.dataset.p = t.priority
    const ai = find('[data-ai=split]')
    if (ai) ai.hidden = t.status==='done'||lists.some(l=>l.id===t.listId&&l.archivedAt)
    const badge = find('#task-save-state')
    badge.dataset.status = state.status
    badge.textContent = ({saved:'已保存', dirty:'待保存', saving:'保存中…', conflict:'版本冲突', error:'未保存'})[state.status]
    const error = find('.tk-save-error')
    error.hidden = !['conflict','error'].includes(state.status)
    error.querySelector('span').textContent = state.message
    find('#task-retry').hidden = state.status === 'conflict'
    const check = find('.tk-check')
    if ((t.status === 'done') !== (check.getAttribute('aria-checked') === 'true')) check.outerHTML = checkbox(t)
    for (const input of panel.querySelectorAll('[name]')) {
      if (input === document.activeElement && !reset && (input.matches('textarea') || input.type === 'number')) continue
      if (input.type === 'checkbox') input.checked = !!t[input.name]
      else if (input.value !== String(t[input.name] ?? '')) input.value = t[input.name] ?? ''
    }
    resize()
    const schedule = [t.startDate,t.startTime,t.dueDate,t.dueTime].join('/')
    if (lastSchedule !== schedule) timed = !!(t.startTime || t.dueTime)
    lastSchedule = schedule
    field('allDay').checked = !timed && !!(t.startDate || t.dueDate)
    for (const k of ['start','due']) {
      field(k+'Time').disabled = !timed && !!(t.startDate || t.dueDate)
    }
    field('remind').disabled = !(t.dueDate ? t.dueTime : t.startTime)
    const execution = find('[data-task-block]')
    execution.disabled = t.status === 'done'
    const prefix = t.timeBlocks?.length > 1 ? '第 1 段 · ' : ''
    execution.querySelector('span').textContent = t.timeBlock ? prefix + blockText(t.timeBlock) : execution.disabled ? '未安排' : '安排执行'
    find('.tk-help').textContent = field('allDay').checked ? '取消全天后可设置具体时间' :
      field('remind').disabled ? '设置具体时间后可开启渠道提醒' : '到期时使用已连接的通知渠道'
    planner.paint(t,reset)
    relations.paint(t,reset)
    const fmt = seconds => {
      if (seconds == null) return '未知'
      const date = new Date(seconds * 1000)
      try {
        return date.toLocaleString('zh-CN', { timeZone:zone === 'Local' ? undefined : zone, hour12:false })
      } catch { return date.toLocaleString('zh-CN') }
    }
    find('.tk-stamps').innerHTML = [['创建',t.createdAt], ['更新',t.updatedAt], ['完成',t.completedAt]]
      .filter(([label]) => label !== '完成' || t.status === 'done')
      .map(([label,time]) => `<div>${label}时间<span>${esc(fmt(time))}</span></div>`).join('')
  }
  function input(el) {
    const t = selected()
    if (!t || t.id !== id || !el.name || !el.isConnected) return
    const key = el.name
    let value = el.type === 'checkbox' ? el.checked : el.value
    if (key === 'estimateMinutes') {
      const invalid = !el.validity.valid || !Number.isSafeInteger(Number(value))
      find('#task-estimate-error').hidden = !invalid
      el.setAttribute('aria-invalid',String(invalid))
      if (invalid) return
    }
    if (['priority','listId','estimateMinutes'].includes(key)) value = Number(value)
    const patch = { [key]: value }
    if (key === 'allDay') {
      timed = !value
      if (!value) {
        field('startTime').disabled = field('dueTime').disabled = false
        find('.tk-help').textContent = '设置具体时间后可开启渠道提醒'
        return
      }
      if (!t.startDate && !t.dueDate) patch.dueDate = panel.dataset.today
      Object.assign(patch, {startTime:'', dueTime:'', remind:false})
    } else if (key.endsWith('Date') || key.endsWith('Time')) {
      const k = key.startsWith('start') ? 'start' : 'due'
      if (key.endsWith('Date') && !value) patch[k+'Time'] = ''
      if (key.endsWith('Time') && value) {
        timed = true
        if (!t[k+'Date']) patch[k+'Date'] = t.dueDate || t.startDate || panel.dataset.today
      }
      const next = { ...t, ...patch }
      patch.allDay = !!(next.dueDate || next.startDate) && !next.startTime && !next.dueTime
      if (!(next.dueDate ? next.dueTime : next.startTime)) patch.remind = false
    }
    if (Object.keys(patch).some(k => patch[k] !== t[k])) edit(id, patch)
  }
  panel.addEventListener('compositionstart', () => { composing = true }, { signal })
  panel.addEventListener('compositionend', e => { composing = false; input(e.target) }, { signal })
  panel.addEventListener('input', e => {
    if (!composing && !e.isComposing && e.target.matches('textarea, input[type=number]')) input(e.target)
  }, { signal })
  panel.addEventListener('change', e => { if (!composing) input(e.target) }, { signal })
  panel.addEventListener('focusout', e => {
    if (e.target.name !== 'estimateMinutes' || !e.target.isConnected || !selected()) return
    if (e.target.getAttribute('aria-invalid') === 'true') {
      e.target.value = selected().estimateMinutes
      e.target.removeAttribute('aria-invalid')
      find('#task-estimate-error').hidden = true
    }
  }, { signal })
  panel.addEventListener('keydown', e => {
    if (e.isComposing || composing || e.key !== 'Enter') return
    if (e.target.name === 'title' || (e.target.name === 'body' && (e.ctrlKey || e.metaKey))) {
      e.preventDefault()
      flush(id)
    }
  }, { signal })
  return { paint, resize, scope:planner.scope }
}
