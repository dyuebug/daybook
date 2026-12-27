import { add } from '../../shared/dates.js'
import { dateLabel, updateDestination } from './views.js'
import { message } from './store.js'
import { requestId } from './drafts.js'

export function createQuick(form, { store, created, close, signal }) {
  const { model:m } = store
  const { title, dueDate, priority, listId } = form.elements
  const out = form.querySelector('output')
  const submit = form.querySelector('[type=submit]')
  let busy = false, composing = false, context, lastLists, attempt
  const key = () => 'daybook.taskQuick.' + m.instance
  const input = () => ({title:title.value.trim(), dueDate:dueDate.value, priority:+priority.value, listId:+listId.value})
  function persist() {
    if (!m.instance) return
    try {
      if (title.value.trim()) sessionStorage.setItem(key(),JSON.stringify({...input(),title:title.value,attempt}))
      else sessionStorage.removeItem(key())
    } catch { /* 禁用存储时依靠离开提示 */ }
  }
  function restore() {
    try {
      const item = JSON.parse(sessionStorage.getItem(key()))
      if (typeof item?.title !== 'string') return
      title.value = item.title
      dueDate.value = item.dueDate
      priority.value = item.priority
      updateDestination(listId,m.lists,item.listId)
      attempt = item.attempt
      picks()
    } catch { /* 无法读取时保留当前输入 */ }
  }
  const error = text => {
    out.hidden = !text
    out.textContent = text
  }
  function picks() {
    for (const el of [dueDate,priority,listId]) {
      el.previousElementSibling.textContent = el === dueDate ?
        dateLabel(dueDate.value,m.today) || '日期' : el.selectedOptions[0]?.textContent || '清单'
    }
    priority.parentElement.dataset.p = priority.value
  }
  function defaults() {
    context = m.view + '/' + m.today
    dueDate.value = m.view === 'today' ? m.today : m.view === 'tomorrow' ? add(m.today,1) : ''
    priority.value = m.view === 'high' ? '3' : '0'
    listId.value = m.view.startsWith('list:') ? m.view.slice(5) : '1'
    picks()
  }
  function sync() {
    if (!m.today) return
    if (lastLists !== m.lists) {
      const old = listId.value
      const keepSelection = title.value || m.lists.some(l => l.id === +old && !l.archivedAt)
      updateDestination(listId,m.lists,keepSelection ? old : '1')
      lastLists = m.lists
    }
    if (!context) {
      defaults()
      restore()
    } else if (context !== m.view + '/' + m.today && !title.value) defaults()
    else picks()
  }
  function cancel() {
    if (!busy) {
      title.value = ''
      attempt = null
      persist()
      error('')
      defaults()
    }
    title.blur()
    close()
  }
  form.addEventListener('change',e => {
    if (e.target === listId) error('')
    picks()
    persist()
  },{signal})
  form.addEventListener('input',persist,{signal})
  form.addEventListener('compositionstart', () => {composing=true}, {signal})
  form.addEventListener('compositionend', () => {composing=false}, {signal})
  form.addEventListener('keydown', e => {
    if (e.key === 'Enter' && (e.repeat || e.isComposing || composing || e.keyCode === 229)) e.preventDefault()
  }, {signal})
  form.addEventListener('submit', async e => {
    e.preventDefault()
    e.stopPropagation()
    if (busy || composing || !m.instance) return
    if (!title.value.trim()) return error('请输入任务标题')
    if (!listId.value || listId.selectedOptions[0].disabled) return error('原清单不可用，请重新选择所属清单')
    const fields = input()
    const fingerprint = JSON.stringify(fields)
    if (attempt?.fingerprint !== fingerprint) attempt = {fingerprint, token:requestId()}
    persist()
    busy = submit.disabled = true
    title.readOnly = dueDate.disabled = priority.disabled = listId.disabled = true
    error('')
    try {
      const t = await store.create({...fields,requestId:attempt.token})
      if (signal.aborted) return
      title.value = ''
      attempt = null
      persist()
      created(t)
      defaults()
    } catch(e) {
      if (!signal.aborted) error(message(e)+'，请重试')
    } finally {
      busy = submit.disabled = false
      title.readOnly = dueDate.disabled = priority.disabled = listId.disabled = false
      if (form.offsetWidth && (form.contains(document.activeElement) || document.activeElement === document.body)) title.focus()
    }
  },{signal})
  return {sync, cancel, focus:() => title.focus(), pending:() => busy || !!title.value.trim(), busy:() => busy}
}
