import { esc, icon } from '../../shared/ui.js'
import { message } from './store.js'
import { catalogIcon } from './catalog-dialog.js'

// 详情编辑器会同步所有带 name 的控件，此处只使用 id，任务更新仍复用同一保存队列。
export function taskProperties(root,{signal,model:m,edit,commit,toast}) {
  let host, input, section, choices, chips, owner, previous, sending
  function current() {
    return m.items.get(owner)
  }
  function mount(el,id) {
    owner = id
    host = el
    previous = null
    host.innerHTML = `<div class="tk-property">
      <span>${icon('list-tree',16)}分组</span>
      <select aria-label="所属分组" id="task-section-picker"></select>
    </div>
    <div class="tk-property">
      <span>${icon('tag',16)}标签</span>
      <input id="task-tag-input" type="search" placeholder="搜索或新建标签" aria-label="搜索或新建标签" maxlength="120" autocomplete="off">
    </div>
    <div class="tk-tag-chips"></div>
    <div class="tk-tag-choices" hidden></div>`
    section = host.querySelector('select')
    input = host.querySelector('input')
    chips = host.querySelector('.tk-tag-chips')
    choices = host.querySelector('.tk-tag-choices')
    section.onchange = () => edit(id,{sectionId:+section.value})
    input.onfocus = input.oninput = show
    input.onkeydown = e => {
      e.stopPropagation()
      if (e.isComposing || e.keyCode===229) return
      if (e.key==='Escape') {
        e.preventDefault()
        choices.hidden = true
        input.blur()
      } else if (e.key==='Enter') {
        e.preventDefault()
        if (e.repeat || !input.value.trim()) return
        const matched = exact()
        if (matched) {
          if (!current().tagIds?.includes(matched.id)) toggle(matched.id)
        } else create()
      }
    }
    host.onfocusout = e => {
      if (e.relatedTarget && !host.contains(e.relatedTarget)) choices.hidden = true
    }
    host.onclick = e => {
      const button = e.target.closest('button')
      if (!button) return
      e.stopPropagation()
      if (button.id==='task-tag-create') create()
      else if (button.dataset.tagId) toggle(+button.dataset.tagId)
    }
  }
  document.addEventListener('pointerdown',e => {
    if (host && !host.contains(e.target)) choices.hidden = true
  },{signal})

  function exact() {
    const query = input.value.trim().toLowerCase()
    return m.tagList.find(tag => tag.name.toLowerCase()===query)
  }
  function toggle(id) {
    const tags = current()?.tagIds || []
    edit(owner,{tagIds:tags.includes(id) ? tags.filter(i=>i!==id) : [...tags,id]})
    input.value = ''
    input.focus({preventScroll:true})
    show()
  }
  async function create() {
    const name = input.value.trim(), task = owner, field = input
    if (!name || sending || exact()) return
    sending = true
    field.readOnly = true
    try {
      const result = await commit({action:'create',kind:'tag',name})
      if (!result) return
      const t = m.items.get(task)
      if (!t || t.deletedAt || t.archivedAt || m.selected!==task || field!==input) {
        return toast('已新建标签，请在原任务中选择')
      }
      if (!t.tagIds?.includes(result.id)) toggle(result.id)
      toast('标签已创建')
    } catch (error) {
      if (!signal.aborted) toast(message(error))
    } finally {
      sending = false
      field.readOnly = false
    }
  }
  function tagButton(tag,selected,chip=false) {
    const cmd = selected ? '移除' : '添加'
    return `<button type="button" data-tag-id="${tag.id}" aria-pressed="${selected}" aria-label="${cmd}标签 ${esc(tag.name)}">
      ${catalogIcon('tag',tag)}<span>${esc(tag.name)}</span>${selected?icon(chip?'x':'check',14):''}</button>`
  }
  function show() {
    const tags = new Set(current()?.tagIds || [])
    const name = input.value.trim()
    const q = name.toLowerCase()
    const matching = m.tagList.filter(t=>t.name.toLowerCase().includes(q))
    const add = name && !exact() ?
      `<button type="button" id="task-tag-create">${icon('plus',16)}<span>创建“${esc(name)}”</span></button>` : ''
    choices.innerHTML = add+matching.map(tag=>tagButton(tag,tags.has(tag.id))).join('')
    choices.hidden = !choices.childElementCount
  }
  function paint(t) {
    const el = root.querySelector('#task-properties')
    if (!el) return
    if (el!==host || owner!==t.id) mount(el,t.id)
    const changed = previous?.list!==t.listId || previous?.sections!==m.sections
    if (changed) {
      const valid = m.sections.filter(s=>s.listId===t.listId)
      section.replaceChildren(new Option('未分组','0'),...valid.map(s=>new Option(s.name,s.id)))
    }
    section.value = String(t.sectionId || 0)
    const ids = t.tagIds || []
    if (previous?.tags!==m.tagList || previous?.ids!==ids.join(',')) {
      const chosen = new Set(ids)
      chips.innerHTML = m.tagList.filter(tag=>chosen.has(tag.id)).map(tag=>tagButton(tag,true,true)).join('')
      if (!choices.hidden || input===document.activeElement) show()
    }
    previous = {list:t.listId,sections:m.sections,tags:m.tagList,ids:ids.join(',')}
  }
  return paint
}
