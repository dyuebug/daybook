import { esc, icon } from '../../shared/ui.js'
import { createStore, preference, message } from './store.js'
import { workspace, row, navButton, menu, empty } from './views.js'
import { createQuick } from './quick.js'
import { createDetail } from './detail.js'
import { layers } from './layers.js'

const sorters = {
  new: (a,b) => b.id-a.id,
  manual: (a,b) => a.sortOrder-b.sortOrder,
  due: (a,b) => ((a.dueDate || 'z')+(a.dueTime || 'z')).localeCompare((b.dueDate || 'z')+(b.dueTime || 'z')),
  priority: (a,b) => b.priority-a.priority,
}
const setHTML = (el, html) => {
  if (el._html === html) return
  el.innerHTML = html
  el._html = html
}

export function mountTasks(view) {
  const controller = new AbortController()
  const {signal} = controller
  const listen = (el, event, fn) => el.addEventListener(event, fn, {signal})
  document.body.classList.add('tk-page')
  for (const btn of document.querySelectorAll('#side button,#side .brand')) {
    btn.title = btn.textContent.trim()
    btn.setAttribute('aria-label',btn.title)
  }
  view.innerHTML = workspace
  const root = view.querySelector('#tasks')
  const find = q => root.querySelector(q)
  const panel = find('#task-detail'), popup = find('#task-menu'), sort = find('#task-sort')
  const listForm = find('#task-list-create')
  const store = createStore(draw,signal,() => panel.contains(document.activeElement) &&
    document.activeElement.matches('input,textarea,select'))
  const {model:m} = store
  let showDone = preference('completed') === 'true'
  let toastTimer, undo, menuId, menuOwner, listBusy = false, lastLists
  const layer = layers(root, signal, name => {
    if (name === 'menu') {
      closeMenu()
      menuOwner?.focus({preventScroll:true})
    }
    if (name === 'detail') clearDetail()
    navMode()
  })
  const selected = () => m.items.get(m.selected)
  const flush = id => {
    if (m.drafts.state(id).status === 'dirty') m.drafts.flush(id).catch(() => {})
  }
  const editor = createDetail(panel, {edit,flush,selected,signal})
  const quick = createQuick(find('#task-quick'), {
    store, signal, close:() => layer.dismiss(),
    created(t) {
      const visible = m.views.find(v => v[0] === m.view)?.[3](t)
      if (!visible || m.keyword) switchView('all')
      find('.tk-scroll').scrollTop = 0
      toast('已添加任务')
    },
  })
  root.classList.toggle('tk-fold', preference('collapsed') === 'true')
  function navMode() {
    const expanded = layer.navMode.matches ? layer.active() === 'nav' : !root.classList.contains('tk-fold')
    find('#task-nav-toggle').setAttribute('aria-expanded',String(expanded))
  }
  navMode()
  listen(layer.navMode,'change',navMode)
  if (!Object.hasOwn(sorters,m.sort)) m.sort = 'new'
  sort.value = m.sort
  const toastEl = find('#task-toast')
  function toast(text, action) {
    clearTimeout(toastTimer)
    undo = action
    toastEl.hidden = false
    toastEl.innerHTML = esc(text) + (action ? '<button id="task-undo">撤销</button>' : '')
    toastTimer = setTimeout(() => { toastEl.hidden = true; undo = null },action ? 6500 : 2600)
  }
  function drawDetail(reset = false) {
    const t = selected()
    if (!t || t.deletedAt) return
    panel.hidden = false
    panel.inert = store.locked(t.id) || panel.hasAttribute('data-tk-inert')
    panel.dataset.today = m.today
    editor.paint(t,m.drafts.state(t.id),m.lists,m.zone,reset)
  }
  function clearDetail() {
    const id = m.selected
    m.selected = 0
    panel.hidden = true
    if (id) flush(id)
    find('.tk-selected')?.classList.remove('tk-selected')
    find(`.tk-row[data-id="${id}"] .tk-open`)?.focus({preventScroll:true})
    notice()
  }
  function closeDetail() {
    if (layer.active() === 'detail') layer.dismiss()
    else clearDetail()
  }
  function openDetail(id) {
    if (!m.items.has(id) || m.items.get(id).deletedAt) return
    if (m.selected && m.selected !== id) flush(m.selected)
    find('.tk-selected')?.classList.remove('tk-selected')
    m.selected = id
    find(`.tk-row[data-id="${id}"]`)?.classList.add('tk-selected')
    drawDetail(true)
    layer.open('detail')
    notice()
  }

  function notice() {
    const error = [...m.items.keys()].find(id => id !== m.selected && ['error','conflict'].includes(m.drafts?.state(id).status))
    const html = m.error ? `${esc(m.error)}<button id="task-reload">重试</button>` :
      error ? `有任务尚未保存<button data-review="${error}">查看草稿</button>` :
      m.missing.size && m.view !== 'trash' ? '有草稿对应的任务已不在列表中<button data-view="trash">查看回收站</button>' :
      m.missing.size ? '恢复带草稿的任务后即可查看本地修改' :
      m.loading && !m.today ? '正在读取任务…' : ''
    const el = find('#task-notice')
    setHTML(el,html)
    el.hidden = !html
  }

  function draw(changedId) {
    if (signal.aborted) return
    notice()
    const ready = !!m.drafts
    find('#task-quick').inert = !ready
    for (const sel of ['#task-add','#task-new-list']) find(sel).disabled = !ready
    if (!ready) return
    if (m.selected && (!selected() || selected().deletedAt)) closeDetail()
    const current = m.views.find(v => v[0] === m.view)
    const trash = m.view === 'trash'
    const items = [...m.items.values()].map(store.tick)
    const visible = items.filter(t => !t.deletedAt)
    const counts = new Map()
    for (const t of visible) {
      if (t.status !== 'done') counts.set(t.listId,(counts.get(t.listId) || 0)+1)
    }
    const filtered = (trash ? items : visible).filter(t => current[3](t) &&
      (!m.keyword || (t.title+'\n'+t.body).toLowerCase().includes(m.keyword)))
    filtered.sort((a,b) => sorters[m.sort](a,b) || b.id-a.id)
    function nav(v) {
      const count = v[0].startsWith('list:') ? counts.get(+v[0].slice(5)) :
        v[0] === 'trash' ? 0 : visible.filter(t => v[3](t) && (v[0] === 'done' || t.status !== 'done')).length
      return navButton(v,count,m.view)
    }
    setHTML(find('#task-views'),m.views.slice(0,6).map(nav).join(''))
    setHTML(find('#task-lists'),m.views.slice(6,-2).map(nav).join('') || '<small>暂无自定义清单</small>')
    setHTML(find('#task-archive'),m.views.slice(-2).map(nav).join(''))
    find('#task-heading').textContent = current[1]
    find('#task-total').textContent = trash || m.view === 'done' ? filtered.length : filtered.filter(t => t.status !== 'done').length
    find('.tk-sort span').textContent = sort.selectedOptions[0].textContent
    root.classList.toggle('tk-readonly',trash || m.view === 'done')
    quick.sync()
    const separate = !trash && m.view !== 'done'
    const active = separate ? filtered.filter(t => t.status !== 'done') : filtered
    const done = separate ? filtered.filter(t => t.status === 'done') : []
    const count = done.length
    const toggle = find('#task-done-toggle')
    toggle.hidden = count === 0
    toggle.setAttribute('aria-expanded',String(showDone))
    setHTML(toggle,icon(showDone ? 'chevron-down' : 'chevron-right',16)+'已完成 · '+count)
    // 只替换变化的行，保留滚动容器、快速输入和详情。
    reconcile(find('#task-rows'),active,!filtered.length && !m.loading && !m.error ?
      empty(m.keyword ? '没有匹配的任务' : trash ? '回收站是空的' : m.view === 'done' ? '还没有完成的任务' : m.view === 'late' ? '没有逾期任务' : '这里还没有任务') : '')
    reconcile(find('#task-done'),showDone ? done : [],'')
    if (!changedId || changedId === m.selected) drawDetail()
    lastLists = m.lists
  }

  function reconcile(container, tasks, placeholder) {
    if (!tasks.length) {
      if (container._empty !== placeholder) container.innerHTML = placeholder
      container._empty = placeholder
      return
    }
    if (container._empty) container.replaceChildren()
    container._empty = undefined
    container.querySelector('.tk-load')?.remove()
    const existing = new Map([...container.children].map(el => [+el.dataset.id,el]))
    let before = container.firstElementChild
    for (const task of tasks.slice(0,limit)) {
      let el = existing.get(task.id)
      existing.delete(task.id)
      if (!el || el._task !== task || lastLists !== m.lists) {
        const html = row(task,m)
        const template = document.createElement('template')
        template.innerHTML = html
        const next = template.content.firstElementChild
        next._task = task
        const focus = el?.contains(document.activeElement) ? document.activeElement.classList[0] : ''
        if (el === before) before = next
        if (el) el.replaceWith(next)
        el = next
        if (focus) el.querySelector('.'+focus)?.focus({preventScroll:true})
      }
      el.inert = store.locked(task.id)
      if (el !== before) container.insertBefore(el,before)
      before = el.nextElementSibling
    }
    existing.forEach(el => el.remove())
    if (tasks.length > limit) container.insertAdjacentHTML('beforeend',`<button class="tk-load">再显示 ${Math.min(100,tasks.length-limit)} 条</button>`)
  }
  let limit = 100
  function switchView(view) {
    if (layer.active() === 'nav') layer.dismiss()
    if (m.selected) closeDetail()
    const reload = (m.view === 'trash') !== (view === 'trash')
    m.view = view
    limit = 100
    m.keyword = find('#task-keyword').value = ''
    find('.tk-filter').hidden = true
    find('.tk-scroll').scrollTop = 0
    if (reload) store.refresh()
    else draw()
  }
  function edit(id,patch) {
    if (store.locked(id)) return
    const old = m.items.get(id)
    m.drafts.edit(id,patch)
    if (patch.status && patch.status !== old.status) {
      m.drafts.flush(id).then(saved => {
        if (signal.aborted || saved.status !== patch.status) return
        if (patch.status === 'done') {
          toast('任务已完成',() => {
            if (m.items.get(id)?.status === 'done') edit(id,{status:old.status})
          })
          if (!matchMedia('(prefers-reduced-motion: reduce)').matches) {
            toastEl.animate?.([{opacity:0,translate:'0 6px'},{opacity:1,translate:'0 0'}], {duration:160})
          }
        }
      }).catch(() => {})
    }
  }

  function closeMenu() {
    popup.hidden = true
    menuId = 0
    layer.menuOpen(false)
  }
  function openMenu(btn,id) {
    if (menuId === id) return closeMenu()
    menuId = id
    menuOwner = btn
    const rect = btn.getBoundingClientRect()
    popup.innerHTML = menu()
    popup.hidden = false
    layer.menuOpen(true)
    popup.style.left = Math.max(8, Math.min(innerWidth-popup.offsetWidth-8,rect.right-popup.offsetWidth))+'px'
    popup.style.top = (rect.bottom+popup.offsetHeight+8 < innerHeight ? rect.bottom+4 : Math.max(4,rect.top-popup.offsetHeight-4))+'px'
    popup.querySelector('button').focus({preventScroll:true})
  }
  async function operate(id,op) {
    const result = await store.operate(id,op)
    if (!result || signal.aborted) return
    if (op === 'copy') toast('已复制任务')
    if (op === 'delete') toast('已移入回收站',() => operate(id,'restore'))
    if (op === 'restore') toast('已恢复任务')
  }
  function create() {
    if (!m.drafts) return
    if (['done','trash'].includes(m.view)) switchView('all')
    layer.open('quick')
    quick.focus()
  }
  function search(open) {
    find('.tk-filter').hidden = !open
    const input = find('#task-keyword')
    if (open) input.focus()
    else {
      m.keyword = input.value = ''
      draw()
    }
  }
  async function click(btn) {
    const id = Number(btn.closest('.tk-row')?.dataset.id) || m.selected
    if (btn.dataset.view) return switchView(btn.dataset.view)
    if (btn.dataset.review) return openDetail(+btn.dataset.review)
    if (btn.dataset.action) {
      const actionId = menuId
      closeMenu()
      return btn.dataset.action === 'edit' ? openDetail(actionId) : operate(actionId,btn.dataset.action)
    }
    if (btn.matches('.tk-more')) return openMenu(btn,id)
    if (btn.matches('.tk-open')) return openDetail(id)
    if (btn.matches('.tk-check')) return edit(id,{status:m.items.get(id).status === 'done' ? 'todo':'done'})
    if (btn.matches('.tk-restore')) return operate(id,'restore')
    if (btn.matches('.tk-load')) { limit += 100; return draw() }
    switch (btn.id) {
      case 'task-nav-toggle':
        if (layer.navMode.matches) layer.open('nav')
        else {
          root.classList.toggle('tk-fold')
          preference('collapsed',root.classList.contains('tk-fold'))
        }
        return navMode()
      case 'task-nav-close': return layer.dismiss()
      case 'task-new-list':
        listForm.hidden = false
        return listForm.elements.name.focus()
      case 'task-list-cancel':
        listForm.hidden = true
        return listForm.reset()
      case 'task-add': return create()
      case 'task-quick-close': return layer.dismiss()
      case 'task-close': return closeDetail()
      case 'task-done-toggle':
        showDone = !showDone
        preference('completed',showDone)
        return draw()
      case 'task-retry': return m.drafts.retry(id)
      case 'task-discard':
        if (confirm('放弃本地未保存的修改，载入服务器上的最新内容？')) return store.discard(id)
        break
      case 'task-reload': return store.refresh()
      case 'task-search': return search(find('.tk-filter').hidden)
      case 'task-search-close': return search(false)
      case 'task-undo': {
        const action = undo
        toastEl.hidden = true
        undo = null
        return action?.()
      }
    }
  }
  listen(root,'click',e => {
    const btn = e.target.closest('button')
    if (btn) click(btn).catch(err => toast(message(err)))
  })
  listen(document,'pointerdown',e => { if (!popup.contains(e.target) && !e.target.closest('.tk-more')) closeMenu() })
  listen(find('.tk-scroll'),'scroll',closeMenu)
  listen(panel,'scroll',closeMenu)
  listen(layer.mobile,'change',closeMenu)
  listen(sort,'change',() => {
    m.sort = sort.value
    preference('sort',m.sort)
    draw()
  })
  listen(find('#task-keyword'),'input',e => {
    m.keyword = e.target.value.trim().toLowerCase()
    limit = 100
    draw()
  })
  listen(listForm,'submit',async e => {
    e.preventDefault()
    e.stopPropagation()
    if (listBusy || !listForm.elements.name.value.trim()) return
    listBusy = true
    listForm.inert = true
    try {
      const list = await store.newList(listForm.elements.name.value.trim())
      if (signal.aborted) return
      listForm.reset()
      listForm.hidden = true
      switchView('list:'+list.id)
    } catch(err) { toast(message(err)) }
    finally { listBusy = false; listForm.inert = false }
  })
  listen(root,'keydown',e => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k' && e.target.matches('input,textarea,select')) {
      e.preventDefault()
      e.stopPropagation()
    }
  })
  listen(document,'keydown',e => {
    if (e.isComposing || e.keyCode === 229 || document.querySelector('#modal[open]') || document.body.classList.contains('open')) return
    if (e.key === 'Escape') {
      if (!popup.hidden) { closeMenu(); menuOwner?.focus() }
      else if (listForm.contains(e.target)) listForm.hidden = true
      else if (find('#task-quick').contains(e.target)) quick.cancel()
      else if (layer.active()) layer.dismiss()
      else if (!find('.tk-filter').hidden) search(false)
      else if (m.selected) closeDetail()
      return
    }
    if (e.ctrlKey || e.altKey || e.metaKey || e.target.matches('input,textarea,select,[contenteditable]') || layer.active()) return
    if (e.key === 'n' || e.key === '/') {
      e.preventDefault()
      if (e.key === 'n') create()
      else search(true)
    }
  })
  listen(window,'beforeunload',e => {
    if (quick.pending() || store.busy() || listBusy) { e.preventDefault(); e.returnValue = true }
  })
  const timer = setInterval(() => { if (!document.hidden && m.today) draw() },30000)
  return {
    refresh:store.refresh,
    async leave() {
      if (store.busy() || quick.busy() || listBusy) { toast('正在写入，请稍后再离开'); return false }
      if (m.drafts?.pending()) {
        try { await m.drafts.flushAll() }
        catch { toast('仍有未保存的修改，请重试或载入最新内容'); return false }
      }
      // 等待保存时，用户仍可能开始新输入或写入，必须以此刻的内容为准。
      if (m.drafts?.pending() || store.busy() || quick.busy() || listBusy) return false
      if (quick.pending() && !confirm('放弃尚未添加的任务标题并离开？')) return false
      if (quick.pending()) quick.cancel()
      return true
    },
    destroy() {
      controller.abort()
      clearTimeout(toastTimer)
      clearInterval(timer)
      document.body.classList.remove('tk-page')
      view.replaceChildren()
    },
  }
}
