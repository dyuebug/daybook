import { icon } from '../../shared/ui.js'
import { preference, message } from './store.js'
import { grip } from './gestures.js'
import { requestId } from './drafts.js'

function childRow(id) {
  const row = document.createElement('div')
  row.className = 'tk-child'
  row.dataset.id = id
  row.innerHTML = `<button type="button" class="tk-child-check" role="checkbox"><span>${icon('check',13)}</span></button>
    <textarea rows="1" class="tk-child-title" maxlength="120" placeholder="子任务标题" aria-label="子任务标题"></textarea>
    ${grip()}
    <button type="button" class="tk-child-delete" title="删除子任务">${icon('trash-2',15)}</button>`
  return row
}

// 不给子任务控件设置 name，详情编辑器会按 name 同步父任务字段。
export function createChildren(panel, {signal,add,edit,remove,menu,toast,instance}) {
  const drafts = new Map(), sending = new Set()
  let storageKey
  // 新增请求可能已入库但响应丢失。刷新后原样重发时沿用同一个请求号。
  function load() {
    if (storageKey || !instance()) return
    storageKey = 'daybook.childDrafts.' + instance()
    try {
      for (const [id, draft] of JSON.parse(sessionStorage.getItem(storageKey) || '[]')) {
        if (Number.isSafeInteger(id) && typeof draft?.title === 'string' && /^[a-f0-9]{32}$/.test(draft.token)) drafts.set(id,draft)
      }
    } catch { /* 浏览器禁用存储时保留内存草稿 */ }
  }
  function persist() {
    if (!storageKey) return
    try {
      if (drafts.size) sessionStorage.setItem(storageKey,JSON.stringify([...drafts]))
      else sessionStorage.removeItem(storageKey)
    } catch {
      if (drafts.size) toast('子任务标题仅保留在本页，请勿刷新')
    }
  }
  function forget(ids) {
    load()
    let changed = false
    for (const id of ids) if (drafts.delete(id)) changed = true
    if (changed) persist()
  }
  function pending(id) {
    load()
    return id ? drafts.has(id) : drafts.size > 0
  }
  function remember(id,title) {
    if (!title) return forget([id])
    const old = drafts.get(id)
    if (old?.title === title) return old
    const draft = {title,token:old?.title.trim() === title.trim() ? old.token : requestId()}
    drafts.set(id,draft)
    persist()
    return draft
  }
  let folded = preference('childrenFolded') === 'true'
  let section, parentId, list, form, input, toggle, progress

  function collapse() {
    toggle.setAttribute('aria-expanded',String(!folded))
    section.querySelector('#task-child-body').hidden = folded
  }
  function syncForm() {
    const busy = sending.has(parentId)
    input.readOnly = busy || form.hasAttribute('data-archived')
    form.querySelector('button').disabled = input.readOnly || !input.value.trim()
    form.setAttribute('aria-busy',String(busy))
  }
  async function submit() {
    const id = parentId, raw = input.value
    if (!raw.trim() || input.readOnly || sending.has(id) || input.dataset.composing) return
    const draft = remember(id,raw)
    sending.add(id)
    syncForm()
    try {
      await add(id,raw.trim(),draft.token)
      if (drafts.get(id) === draft) forget([id])
    } catch (err) {
      if (!signal.aborted) toast(message(err))
    } finally {
      sending.delete(id)
      // 在途请求不能清空新选中任务的输入，也不能夺回焦点。
      if (!signal.aborted && parentId === id && section.isConnected) {
        input.value = drafts.get(id)?.title || ''
        syncForm()
      }
    }
  }
  function onInput(e) {
    e.stopPropagation()
    const field = e.target
    if (field === input) {
      remember(parentId,field.value)
      syncForm()
    } else if (field.matches('.tk-child-title') && !e.isComposing && !field.dataset.composing) {
      const row = field.closest('.tk-child')
      if (row._title !== field.value) edit(+row.dataset.id,{title:field.value})
    }
  }
  function onKey(e) {
    if (e.isComposing || e.target.dataset.composing || e.keyCode === 229) {
      e.stopPropagation()
      return
    }
    if (!e.target.matches('textarea,input')) return
    if (e.key === 'Escape' && e.target === input && input.value && !input.readOnly) {
      e.preventDefault()
      e.stopPropagation()
      forget([parentId])
      input.value = ''
      syncForm()
    } else if (e.key === 'Enter') {
      e.preventDefault()
      e.stopPropagation()
      if (e.repeat) return
      if (e.target === input) submit()
      else e.target.blur()
    }
  }
  function onClick(e) {
    const button = e.target.closest('button')
    if (!button) return
    e.stopPropagation()
    if (button === toggle) {
      folded = !folded
      preference('childrenFolded',folded)
      return collapse()
    }
    const row = button.closest('.tk-child')
    if (!row) return
    const id = +row.dataset.id
    if (button.matches('.tk-child-check')) edit(id,{status:button.getAttribute('aria-checked') === 'true' ? 'todo':'done'})
    else if (button.matches('.tk-child-delete')) remove(id)
    else menu(button,id)
  }
  function mount(el,id) {
    section = el
    parentId = id
    section.innerHTML = `<button type="button" class="tk-child-toggle" aria-controls="task-child-body">
      ${icon('chevron-right',15)}子任务 <span></span>
      <progress aria-label="子任务完成进度"></progress></button>
      <div id="task-child-body">
        <div class="tk-children"></div>
        <form class="tk-child-add">
          <button aria-label="添加子任务" type="submit">${icon('plus',17)}</button>
          <input aria-label="新子任务标题" placeholder="添加子任务" maxlength="120" enterkeyhint="done" autocomplete="off">
        </form>
      </div>`
    list = section.querySelector('.tk-children')
    toggle = section.querySelector('.tk-child-toggle')
    progress = section.querySelector('progress')
    form = section.querySelector('form')
    input = form.querySelector('input')
    load()
    input.value = drafts.get(id)?.title || ''
    collapse()
    syncForm()
    section.onclick = onClick
    section.onkeydown = onKey
    section.oninput = onInput
    const body = list.parentElement
    body.addEventListener('compositionstart',e => {
      e.stopPropagation()
      e.target.dataset.composing = '1'
    })
    body.addEventListener('compositionend',e => {
      delete e.target.dataset.composing
      onInput(e)
    })
    form.onsubmit = e => {
      e.preventDefault()
      e.stopPropagation()
      input.focus()
      submit()
    }
  }

  function paint(parent, children, locked, archivedList) {
    const el = panel.querySelector('#task-children')
    if (!el) return
    el.hidden = !!(parent.parentId || parent.deletedAt || parent.archivedAt)
    if (el.hidden) return
    if (el !== section || parentId !== parent.id) mount(el,parent.id)
    form.toggleAttribute('data-archived',archivedList)
    input.placeholder = archivedList ? '恢复清单后可添加子任务' : '添加子任务'
    syncForm()
    const done = children.filter(t => t.status === 'done').length
    toggle.querySelector('span').textContent = done + '/' + children.length
    progress.max = children.length || 1
    progress.value = done
    progress.hidden = !children.length
    const existing = new Map([...list.children].map(row => [+row.dataset.id,row]))
    let next = list.firstElementChild
    for (const child of children) {
      const row = existing.get(child.id) || childRow(child.id)
      existing.delete(child.id)
      row.dataset.group = parent.id
      row.dataset.p = child.priority
      row.inert = locked(child.id)
      const title = row.querySelector('textarea')
      const check = row.querySelector('.tk-child-check')
      const complete = child.status === 'done'
      check.setAttribute('aria-checked',String(complete))
      check.setAttribute('aria-label',(complete ? '恢复子任务 ' : '完成子任务 ') + child.title)
      row.querySelector('.tk-child-delete').setAttribute('aria-label','删除子任务 ' + child.title)
      row._title = child.title
      if (title !== document.activeElement && title.value !== child.title) title.value = child.title
      if (row !== next) list.insertBefore(row,next)
      next = row.nextElementSibling
    }
    existing.forEach(row => row.remove())
  }
  function cancel() {
    forget([...drafts.keys()])
    if (input) {
      input.value = ''
      syncForm()
    }
  }
  return {paint, pending, forget, busy:() => sending.size > 0, cancel}
}
