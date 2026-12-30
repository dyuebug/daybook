import { esc, icon } from '../../shared/ui.js'
import { createStore, preference, message, scopeOf, viewScope, groupOf } from './store.js'
import { workspace, row, navButton, menu, empty, snapshot } from './views.js'
import { createQuick } from './quick.js'
import { canLeaveAI } from './pending.js'
import { duration } from './focus-time.js'
import { executionDetails } from './execution.js'
import { createDetail } from './detail.js'
import { actions } from './actions.js'
import { createChildren } from './children.js'
import { bindGestures } from './gestures.js'
import { layers } from './layers.js'
import { bindNotices } from './notices.js'
import { createCalendar } from './calendar.js'
import { createBoard } from './board.js'

import { createCatalog } from './catalog.js'
import { createFilters } from './filters.js'
import { countsFor, predicate, groupsFor, ordering } from './query.js'

const setHTML = (el, html) => {
  if (el._html === html) return
  el.innerHTML = html
  el._html = html
}

export function mountTasks(view, inbox = false, onInboxChange) {
  const controller = new AbortController()
  const {signal} = controller
  const listen = (el, event, fn) => el.addEventListener(event, fn, {signal})
  document.body.classList.add('tk-page')
  view.innerHTML = workspace
  const root = view.querySelector('#tasks')
  const find = q => root.querySelector(q)
  const panel = find('#task-detail'), popup = find('#task-menu'), sort = find('#task-sort')
  const listForm = find('#task-list-create')
  const listPending = () => !!listForm.elements.name.value.trim()
  const store = createStore(draw,signal,() => panel.contains(document.activeElement) &&
    document.activeElement.matches('input,textarea,select') &&
    (+document.activeElement.closest('.tk-child')?.dataset.id || true))
  const {model:m} = store
  // 手机清单先退出自己的临时历史项，再更新底层地址，避免 back 引发工作区重挂。
  // 筛选器也可能把清单范围缩小到收集箱，仅显式选择才进入独立地址。
  let inboxSelected = inbox
  function syncInbox() {
    if (m.view !== 'inbox') inboxSelected = false
    const state = history.state
    if (state?.taskLayer || state?.taskFilter || state?.taskMenu || inbox === inboxSelected) return
    inbox = inboxSelected
    onInboxChange?.(inbox)
  }
  // 收集箱只切换清单，保留持久化的列表、看板、日历或四象限布局。
  if (inbox) m.view = 'inbox'
  listen(window, 'popstate', syncInbox)
  let showDone = preference('completed') === 'true'
  let toastTimer, undo, menuId, menuOwner, menuScroll, listBusy = false, lastLists
  const layer = layers(root, signal, name => {
    if (name === 'menu') {
      closeMenu()
      menuOwner?.focus({preventScroll:true})
    }
    if (name === 'detail') clearDetail()
    navMode()
  })
  const selected = () => m.items.get(m.selected)
  const archivedList = t => m.lists.some(l => l.id === t.listId && l.archivedAt)
  const flush = id => {
    if (m.drafts.state(id).status === 'dirty') m.drafts.flush(id).catch(() => {})
  }
  const execution = executionDetails(root,panel,{store,signal,layer,toast})
  const editor = createDetail(panel, {edit,flush,selected,signal,store,layer,toast})
  const children = createChildren(panel,{
    signal,edit,toast,menu:openMenu,
    remove:id => operate(id,'delete').catch(e => toast(message(e))),
    instance:() => m.instance,
    async add(parentId,title,requestId) {
      await m.drafts.flush(parentId)
      await store.create({parentId,title,requestId})
    },
  })
  const ops = actions(root,{store,signal,draw,toast,closeDetail,childDrafts:children})
  const swipes = {}
  for (const field of root.querySelectorAll('[data-swipe]')) {
    const direction = field.dataset.swipe
    swipes[direction] = field
    field.value = preference('swipe.'+direction) || 'off'
    if (!field.value) field.value = 'off'
    listen(field,'change',() => {
      preference('swipe.'+direction,field.value)
      syncSwipes()
    })
  }
  function syncSwipes() {
    root.classList.toggle('tk-can-swipe',Object.values(swipes).some(field => field.value !== 'off'))
  }
  syncSwipes()
  bindGestures(root,{signal,move:ops.move,select:ops.select,swipe(row,direction) {
    const id = Number(row.dataset.id)
    if (m.selecting || m.layout !== 'list' || layer.active() || !ops.matches(id)) return
    switch (swipes[direction].value) {
      case 'menu': return openMenu(row.querySelector('.tk-more'),id)
      case 'detail': return openDetail(id)
      case 'select': return ops.select(id)
    }
  }})
  const filters = createFilters(root,{store,signal,switchView,toast,layer})
  const catalog = createCatalog(root,{store,signal,toast,switchView,edit,draw,filter:filters.open})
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
  const calendar = createCalendar(root,{store,signal,layer,toast,openDetail,changeScope})
  const board = createBoard(root,{store,signal,layer,toast,openDetail,ops,draw})
  const notices = bindNotices(root,{store,signal,layer,toast,openTask:async (id,archived) => {
    if (layer.active()) layer.dismiss()
    if (archived) {
      switchView('archived')
      await store.refresh()
      if (signal.aborted || m.view !== 'archived' || m.selected || layer.active()) return
      const task = m.items.get(id)
      if (!m.error && task && scopeOf(task)==='archived') openDetail(id)
      else toast('归档记录已变化，请刷新后重试')
      return
    }
    const reload = viewScope(m.view) !== 'active'
    switchView('all')
    // 提醒来自实时查询，列表可能尚未同步另一窗口的编辑或删除。
    const task = reload ? await store.refresh().then(() => !m.error && m.items.get(id)) : await store.syncItem(id)
    if (signal.aborted || m.view !== 'all' || m.selected || layer.active() || m.searching) return
    if (task && scopeOf(task) === 'active') openDetail(id)
    else toast('无法打开任务，请刷新后重试')
  }})
  listen(layer.navMode,'change',navMode)
  let searchTimer, midnight, previousDay
  const collapsed = new Set()
  function scheduleDay() {
    if (previousDay === m.nextDayUnix || !m.nextDayUnix) return
    previousDay = m.nextDayUnix
    clearTimeout(midnight)
    midnight = setTimeout(() => store.refresh(),Math.max(500,store.nextDay()+150))
  }
  sort.value = m.sort
  const toastEl = find('#task-toast')
  function toast(text, action) {
    clearTimeout(toastTimer)
    undo = action
    toastEl.hidden = false
    toastEl.innerHTML = esc(text) + (action ? '<button id="task-undo">撤销</button>' : '')
    toastTimer = setTimeout(() => { toastEl.hidden = true; undo = null },action ? 6500 : 2600)
  }
  let focusRead, focusTimer
  function cancelFocusRead() {
    clearTimeout(focusTimer)
    focusRead?.abort()
    focusRead = null
  }
  async function readFocus() {
    const id = m.selected, label = panel.querySelector('#task-focus span')
    if (!id || !label) return
    cancelFocusRead()
    const ctl = focusRead = new AbortController()
    try {
      const data = await store.request('/focus?instance='+encodeURIComponent(m.instance)+'&taskId='+id,undefined,ctl.signal)
      if (ctl !== focusRead || !label.isConnected || id !== m.selected) return
      if (data.instance !== m.instance || data.taskId !== id) throw new Error('任务已变化')
      const seconds = data.totalSeconds
      label.dataset.seconds = seconds
      execution.paint(selected())
      label.textContent = duration(seconds)
    } catch {
      if (ctl === focusRead && label.isConnected && id === m.selected) {
        delete label.dataset.seconds
        label.textContent = '暂不可用'
        execution.paint(selected())
      }
    } finally {
      if (ctl === focusRead) focusRead = null
    }
  }
  function scheduleFocus() {
    if (!m.selected || document.hidden) return
    clearTimeout(focusTimer)
    focusTimer = setTimeout(readFocus,150)
  }
  listen(window,'storage',e => { if (e.key === 'tasks.focusVersion.'+m.instance) scheduleFocus() })
  listen(document,'visibilitychange',scheduleFocus)
  listen(window,'online',scheduleFocus)
  signal.addEventListener('abort',cancelFocusRead,{once:true})
  function drawDetail(reset = false) {
    const t = selected()
    if (!t) return
    panel.hidden = false
    panel.inert = store.locked(t.id) || panel.hasAttribute('data-tk-inert')
    panel.dataset.today = m.today
    if (scopeOf(t) !== 'active') {
      if (reset || panel._snapshot !== t || lastLists !== m.lists) panel.innerHTML = snapshot(t,m)
      panel._snapshot = t
      return
    }
    const state = m.drafts.state(t.id)
    const locked = store.locked(t.id)
    const saving = locked && state.status === 'saved'
    editor.paint(t,saving ? {status:'saving',message:'保存中…'} : state,m.lists,m.zone,reset || !!panel._snapshot)
    const focus = panel.querySelector('#task-focus')
    if (focus && (reset || focus.dataset.loaded !== String(t.id))) {
      focus.dataset.loaded = t.id
      focus.dataset.act = 'go:focus/'+t.id
      delete focus.querySelector('span').dataset.seconds
      focus.querySelector('span').textContent = '读取中…'
      readFocus()
    }
    execution.paint(t)
    panel.querySelector('.tk-fields').disabled = locked
    panel._snapshot = null
    children.paint(t,ops.children(t.id),store.locked,archivedList(t))
    catalog.detail(t)
  }
  function clearDetail() {
    cancelFocusRead()
    const id = m.selected
    m.selected = 0
    panel.hidden = true
    if (id) flush(id)
    find('.tk-selected')?.classList.remove('tk-selected')
    find('.tb-picked')?.classList.remove('tb-picked')
    find(`.tb-card[data-id="${id}"] [data-tb-act=open]`)?.focus({preventScroll:true})
    find(`.tk-row[data-id="${id}"] .tk-open`)?.focus({preventScroll:true})
    notice()
  }
  function closeDetail() {
    if (layer.active() === 'detail') layer.dismiss()
    else clearDetail()
  }
  function openDetail(id) {
    if (!m.items.has(id)) return
    if (m.selected && m.selected !== id) flush(m.selected)
    find('.tk-selected')?.classList.remove('tk-selected')
    m.selected = id
    find('.tb-picked')?.classList.remove('tb-picked')
    find(`.tb-card[data-id="${id}"]`)?.classList.add('tb-picked')
    find(`.tk-row[data-id="${id}"]`)?.classList.add('tk-selected')
    drawDetail(true)
    layer.open('detail')
    notice()
  }

  function notice() {
    const error = viewScope(m.view) === 'active' && [...m.items.keys()].find(id => id !== m.selected && ['error','conflict'].includes(m.drafts?.state(id).status))
    const html = m.error ? `${esc(m.error)}<button id="task-reload">重试</button>` :
      error ? `有任务尚未保存<button data-review="${error}">查看草稿</button>` :
      m.missing.size ? '恢复带草稿的任务后可查看本地修改' +
        (m.view === 'trash' ? '' : '<button data-view="trash">查看回收站</button>') +
        (m.view === 'archived' ? '' : '<button data-view="archived">查看已归档</button>') :
      m.loading && !m.today ? '正在读取任务…' : ''
    const el = find('#task-notice')
    setHTML(el,html)
    el.hidden = !html
  }

  function draw(changedId) {
    if (signal.aborted) return
    notice()
    const ready = !!m.drafts
    if (ready) notices.ready()
    find('#task-quick').inert = !ready
    for (const el of root.querySelectorAll('#task-add,#task-new-list,#task-calendar,[data-layout],[data-ai=tools]')) {
      el.disabled = !ready
      if (el.dataset.layout) el.setAttribute('aria-pressed',String(m.layout === el.dataset.layout))
    }
    if (!ready) return
    const scope = viewScope(m.view)
    if (m.selected && (!selected() || scopeOf(selected()) !== scope)) closeDetail()
    syncInbox()
    const current = m.views.find(v => v[0] === m.view)
    const trash = scope === 'trash', history = scope !== 'active'
    find('.tb-switch').hidden = history || !!m.selecting
    const items = [...m.items.values()].map(store.tick)
    const visible = items.filter(t => scopeOf(t) === 'active')
    // 子任务写入不改变父任务的版本，直接按当前活动数据聚合。
    const progress = new Map()
    for (const t of visible) {
      if (!t.parentId) continue
      const count = progress.get(t.parentId) || {total:0,done:0}
      count.total++
      if (t.status === 'done') count.done++
      progress.set(t.parentId,count)
    }
    for (const t of visible) {
      const count = progress.get(t.id)
      t.childCount = count?.total || 0
      t.childDone = count?.done || 0
    }
    scheduleDay()
    const counts = countsFor(visible,m)
    const saved = m.filters.find(f => 'filter:'+f.id === m.view)
    const custom = !!saved || m.view === 'advanced'
    const criteria = saved?.criteria || m.criteria
    const match = m.searching ? predicate({q:m.keyword,includeDone:m.includeDone || history ? '1':'0'},m) :
      custom ? predicate(criteria,m) : current[3]
    m.matchText = m.searching ? m.keyword : custom ? criteria.q?.trim() : ''
    const filtered = (history ? items : visible).filter(t => scopeOf(t) === scope && match(t))
    if (m.layout === 'list') filtered.sort(ordering(m))
    const nav = v => navButton(v,counts.get(v[0]),m.view)
    setHTML(find('#task-views'),m.views.filter(([id]) => !id.includes(':') && !['calendar','advanced','done','archived','trash'].includes(id)).map(nav).join(''))
    catalog.paint(counts)
    setHTML(find('#task-archive'),m.views.slice(-3).map(nav).join(''))
    const separate = !history && m.view !== 'done' && !m.searching && !custom
    const active = separate ? filtered.filter(t => t.status !== 'done') : filtered
    const done = separate ? filtered.filter(t => t.status === 'done') : []
    find('#task-heading').textContent = m.searching && !history ? '搜索任务' : current[1]
    find('#task-total').textContent = active.length
    find('#task-total').title = separate ? '未完成数量，已完成单独统计' : '匹配任务数'
    const chips = find('#task-criteria')
    chips.hidden = !custom || m.searching
    if (!chips.hidden) setHTML(chips,'<button id="task-refine">'+icon('pencil-line',15)+'调整条件 · '+Object.keys(criteria).length+'</button><button data-view="all">清除筛选</button>')
    find('.tk-sort span').textContent = sort.selectedOptions[0].textContent
    const direction = find('#task-direction')
    direction.hidden = find('.tk-sort').hidden = m.view === 'done'
    direction.title = m.direction === 'asc' ? '当前升序，切换降序' : '当前降序，切换升序'
    direction.setAttribute('aria-label',direction.title)
    setHTML(direction,icon(m.direction === 'asc' ? 'chevron-up':'chevron-down',18))
    root.classList.toggle('tk-readonly',history || m.selecting || m.view === 'done' || m.searching || custom)
    ops.paint(filtered)
    quick.sync()
    const context = {
      match, key:JSON.stringify([m.view,m.searching,m.keyword,m.includeDone,custom && criteria,m.today]),
      label:m.searching || m.view === 'all' ? '' : current[1],
      listId:m.view === 'inbox' ? 1 : m.view.startsWith('list:') ? +m.view.slice(5) : custom ? +criteria.listId || 0 : 0,
      tagId:m.view.startsWith('tag:') ? +m.view.slice(4) : custom ? +criteria.tagId || 0 : 0,
      completed:m.view === 'done' || custom && criteria.status === 'done',
      simple:!m.searching && (['all','inbox'].includes(m.view) || /^(list|tag):/.test(m.view) || custom),
    }
    calendar.paint(visible,context)
    board.paint(filtered,context)
    if (m.layout !== 'list') {
      drawDetail()
      lastLists = m.lists
      return
    }
    const count = done.length
    const toggle = find('#task-done-toggle')
    toggle.hidden = count === 0
    toggle.setAttribute('aria-expanded',String(showDone))
    setHTML(toggle,icon(showDone ? 'chevron-down' : 'chevron-right',16)+'已完成 · '+count)
    // 只替换变化的行，保留滚动容器、快速输入和详情。
    const placeholder = !filtered.length && !m.loading && !m.error ?
      empty(m.searching || custom ? '没有匹配的任务' : trash ? '回收站是空的' : history ? '暂无归档任务' : m.view === 'done' ? '还没有完成的任务' : m.view === 'late' ? '没有逾期任务' : '这里还没有任务') : ''
    renderGroups(active,placeholder)
    reconcile(find('#task-done'),showDone ? done : [],'')
    if (!changedId || changedId === m.selected || m.items.get(changedId)?.parentId === m.selected) drawDetail()
    lastLists = m.lists
  }

  function renderGroups(tasks,placeholder) {
    const container = find('#task-rows')
    const groups = m.searching ? null : groupsFor(m,tasks)
    if (container._grouped !== !!groups) {
      container.replaceChildren()
      container._empty = undefined
      container._grouped = !!groups
    }
    if (!groups?.length) return reconcile(container,tasks,placeholder)
    if (container._empty) { container.replaceChildren(); container._empty = undefined }
    // 完成日期可能横跨多年。限制已展开的总行数，保留完整的每日计数和全选范围。
    container.querySelector(':scope > .tk-load')?.remove()
    let remaining = limit
    const old = new Map([...container.children].map(el => [el.dataset.bucket,el]))
    let before = container.firstElementChild
    for (const g of groups) {
      if (m.view === 'done' && remaining <= 0) break
      const key = m.view+':'+g.key
      let el = old.get(key)
      old.delete(key)
      if (!el) {
        el = document.createElement('section')
        el.dataset.bucket = key
        el.innerHTML = '<div class="tq-group"></div><div></div>'
      }
      const [heading,body] = el.children
      const pref = 'group.'+m.instance+'.'+key
      const folded = g.sectionId != null ? (preference(pref) === 'true' || collapsed.has(key)) : collapsed.has(key)
      const edit = g.sectionId ? '<button class="tk-icon" data-section="'+g.sectionId+'" aria-label="编辑分组">'+icon('ellipsis',16)+'</button>' : ''
      setHTML(heading,'<button data-bucket-toggle aria-expanded="'+!folded+'">'+icon(folded?'chevron-right':'chevron-down',15)+'<span>'+esc(g.name)+'</span><small>'+g.items.length+'</small></button>'+edit)
      body.hidden = folded
      const rows = folded ? [] : g.items
      if (m.view === 'done') {
        reconcile(body,rows.slice(0,remaining),'')
        remaining -= Math.max(1,rows.length)
      } else reconcile(body,rows,'')
      if (el !== before) container.insertBefore(el,before)
      before = el.nextElementSibling
    }
    old.forEach(el => el.remove())
    if (m.view === 'done' && (remaining < 0 || container.childElementCount < groups.length)) {
      container.insertAdjacentHTML('beforeend','<button class="tk-load">显示更多已完成任务</button>')
    }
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
      const mode = [m.view,m.selecting,m.sort,m.matchText,task.childCount,task.childDone].join('/')
      if (!el || el._task !== task || lastLists !== m.lists || el._mode !== mode) {
        const html = row(task,m)
        const template = document.createElement('template')
        template.innerHTML = html
        const next = template.content.firstElementChild
        next._task = task
        next._mode = mode
        next.dataset.group = groupOf(task,m)
        const focus = el?.contains(document.activeElement) ? document.activeElement.classList[0] : ''
        if (el === before) before = next
        if (el) el.replaceWith(next)
        el = next
        if (focus) el.querySelector('.'+focus)?.focus({preventScroll:true})
      }
      if (m.selecting) {
        el.classList.toggle('tk-chosen',ops.chosen.has(task.id))
        el.querySelector('.tk-pick-row').setAttribute('aria-checked',String(ops.chosen.has(task.id)))
      }
      el.inert = store.locked(task.id)
      if (el !== before) container.insertBefore(el,before)
      before = el.nextElementSibling
    }
    existing.forEach(el => el.remove())
    if (tasks.length > limit) container.insertAdjacentHTML('beforeend',`<button class="tk-load">再显示 ${Math.min(100,tasks.length-limit)} 条</button>`)
  }
  let limit = 100
  // 日历中的清单和标签与导航共用范围。修改保存筛选器时仅派生临时条件。
  function changeScope(listId,tagId) {
    const saved = m.filters.find(f=>'filter:'+f.id===m.view)
    const criteria = {...(saved?.criteria || (m.view==='advanced' ? m.criteria : {}))}
    delete criteria.listId
    delete criteria.tagId
    if (Object.keys(criteria).length || listId && tagId) {
      if (listId) criteria.listId = listId
      if (tagId) criteria.tagId = tagId
      m.criteria = criteria
      m.view = 'advanced'
    } else m.view = listId ? listId==='1' ? 'inbox' : 'list:'+listId : tagId ? 'tag:'+tagId : 'all'
    limit = 100
    draw()
  }
  function switchLayout(layout) {
    if (!m.drafts || board.busy() || calendar.busy()) return
    if (layer.active() === 'nav') layer.dismiss()
    if (viewScope(m.view) !== 'active') switchView('all')
    if (layout === 'calendar' && m.view === 'undated') {
      toast('无日期任务可在日历的「待排期」中安排')
      switchView('all')
    }
    ops.cancel()
    closeMenu()
    m.layout = layout
    preference('layout',layout)
    draw()
  }
  function switchView(view) {
    if (view === 'calendar') return switchLayout('calendar')
    if (!m.views.some(v => v[0] === view)) view = 'all'
    clearTimeout(searchTimer)
    m.searching = false
    if (layer.active() === 'nav') layer.dismiss()
    if (m.selected) closeDetail()
    ops.cancel()
    const reload = viewScope(m.view) !== viewScope(view)
    if (viewScope(view) !== 'active' || (m.layout === 'calendar' && view === 'undated')) {
      m.layout = 'list'
      preference('layout','list')
    }
    m.view = view
    inboxSelected = view === 'inbox'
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
    if (patch.status === 'done' && !ops.completedPrompt([id])) return drawDetail()
    if (patch.listId) {
      drawDetail()
      const move = old.repeating && editor.scope(id) === 'future' ? {...patch,repeatScope:'future'} : patch
      return ops.run('move',[id],move).catch(e => toast(message(e)))
    }
    if (old.repeating && editor.scope(id) === 'future') patch = {...patch,repeatScope:'future'}
    m.drafts.edit(id,patch)
    const key = ['status','priority'].find(k => k in patch && old[k] !== patch[k])
    if (!key) return
    m.drafts.flush(id).then(saved => {
      if (signal.aborted || saved[key] !== patch[key]) return
      const done = patch.status === 'done'
      const text = done ? '任务已完成' : key === 'status' ? '已更新状态' : '已修改优先级'
      ops.feedback(text,saved.undoToken,[id])
      if (done && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
        toastEl.animate?.([{opacity:0,translate:'0 6px'},{opacity:1,translate:'0 0'}], {duration:160})
      }
      const parent = m.items.get(saved.parentId)
      if (done && parent && parent.status !== 'done' && scopeOf(parent) === 'active' &&
          ops.children(parent.id).every(t => t.status === 'done' && m.drafts.state(t.id).status === 'saved') &&
          confirm('全部子任务已完成。也完成父任务吗？')) edit(parent.id,{status:'done'})
    }).catch(e => { if (id !== m.selected) toast(message(e)) })
  }

  function closeMenu() {
    popup.hidden = true
    menuId = 0
    menuScroll = null
    layer.menuOpen(false)
  }
  function closeOnScroll(e) {
    // 浏览器可能在菜单打开后才派发此前的滚动事件。
    if (menuScroll?.el === e.target && menuScroll.top !== e.target.scrollTop) closeMenu()
  }
  function openMenu(btn,id) {
    if (menuOwner === btn && menuId === id) return closeMenu()
    menuId = id
    menuOwner = btn
    const el = panel.contains(btn) ? panel.querySelector('.tk-detail-scroll') : find('.tk-scroll')
    menuScroll = {el,top:el.scrollTop}
    const rect = btn.getBoundingClientRect()
    const task = m.items.get(id)
    // 全选和手动排序使用列表结果，不能从分列视图操作已被规则隐藏的任务。
    const child = !!btn.closest('.tk-child')
    const list = m.layout === 'list'
    const movement = list || child ? ops.neighbors(id,child) : null
    const hasUnfinished = !task.parentId && task.status !== 'done' && ops.children(id).some(t => t.status !== 'done')
    popup.innerHTML = menu(task,movement,btn.matches('.tk-grip'),list && ops.matches(id),archivedList(task),hasUnfinished)
    popup.hidden = false
    layer.menuOpen(true)
    popup.style.left = Math.max(8, Math.min(innerWidth-popup.offsetWidth-8,rect.right-popup.offsetWidth))+'px'
    popup.style.top = (rect.bottom+popup.offsetHeight+8 < innerHeight ? rect.bottom+4 : Math.max(4,rect.top-popup.offsetHeight-4))+'px'
    popup.querySelector('button:enabled').focus({preventScroll:true})
  }
  async function operate(id,op) {
    if (op === 'select') return ops.select(id)
    if (op === 'complete-family') return ops.completeFamily(id)
    if (op === 'up' || op === 'down') {
      const target = ops.neighbors(id,!!menuOwner?.closest('.tk-child'))?.[op]
      if (target) return ops.move(id,target,op === 'down',!!menuOwner?.closest('.tk-child'))
      return
    }
    if (['archive','unarchive','purge'].includes(op) ||
        (op === 'delete' && ops.children(id).length) ||
        (op === 'restore' && [...m.items.values()].some(t => t.parentId === id && t.deletedAt))) {
      return ops.run(op,[id])
    }
    const result = await store.operate(id,op)
    if (!result || signal.aborted) return
    if (op === 'copy') toast('已复制任务')
    if (op === 'delete') ops.feedback('已移入回收站',result.undoToken,[id])
    if (op === 'restore') toast('已恢复任务')
  }
  function create() {
    if (!m.drafts) return
    if (m.layout === 'calendar') return calendar.create()
    if (m.layout !== 'list') return board.add()
    if (m.selecting) { ops.cancel(); draw() }
    if (m.searching || m.view.startsWith('filter:') || ['done','trash','archived','advanced'].includes(m.view)) switchView('all')
    layer.open('quick')
    quick.focus()
  }
  function search(open,global = false) {
    if (open && (global || viewScope(m.view) === 'active')) switchView('all')
    clearTimeout(searchTimer)
    m.searching = open
    find('.tk-filter').hidden = !open
    const input = find('#task-keyword')
    m.keyword = input.value = ''
    find('#task-include-done').parentElement.hidden = viewScope(m.view) !== 'active'
    if (open) input.focus()
    draw()
  }
  async function click(btn) {
    if (btn.hasAttribute('data-execution')) return execution.open(btn.dataset.execution)
    if (btn.hasAttribute('data-segment')) return calendar.fromDetail(btn.hasAttribute('data-locate'),+btn.dataset.segment || undefined,btn.dataset.segment==='add')
    if (btn.matches('[data-task-block],[data-task-global]')) return calendar.fromDetail(btn.matches('[data-task-global]'))
    if (btn.dataset.ai && m.instance) {
      if (quick.busy() || children.pending() || children.busy() || store.busy() || calendar.busy() || board.busy()) return toast('请先完成正在编辑的内容')
      const target = btn.dataset.ai==='split'?m.selected:0
      if (m.drafts?.pending()) await m.drafts.flushAll()
      const op = btn.dataset.ai==='tools' ? (m.layout==='calendar'||['today','tomorrow','week','late','undated'].includes(m.view)?'plan':'classify') : btn.dataset.ai
      const {openAI} = await import('./ai.js')
      if (op==='split'&&(!target||target!==m.selected)) return
      openAI(root,{store,signal,layer,toast,op,id:target,
        quick:op==='parse'?find('#task-quick [name=title]'):null,refresh:store.afterAdvice})
      return
    }
    if (btn.dataset.layout) return switchLayout(btn.dataset.layout)
    if (btn.hasAttribute('data-bucket-toggle')) {
      const key = btn.closest('[data-bucket]').dataset.bucket
      const fold = btn.getAttribute('aria-expanded') === 'true'
      if (m.view === 'inbox' || m.view.startsWith('list:')) preference('group.'+m.instance+'.'+key,fold)
      if (fold) collapsed.add(key)
      else collapsed.delete(key)
      draw()
      return find('[data-bucket="'+key+'"] [data-bucket-toggle]')?.focus({preventScroll:true})
    }
    if (btn.dataset.section) return catalog.manage('section',+btn.dataset.section)
    const id = Number(btn.closest('.tk-row')?.dataset.id) || m.selected
    if (btn.dataset.view) return switchView(btn.dataset.view)
    if (btn.dataset.review) return openDetail(+btn.dataset.review)
    if (btn.dataset.action) {
      const actionId = menuId
      closeMenu()
      return btn.dataset.action === 'edit' ? openDetail(actionId) : operate(actionId,btn.dataset.action)
    }
    if (btn.matches('.tk-pick-row') || (m.selecting && btn.matches('.tk-open'))) return ops.select(id)
    if (btn.matches('.tk-more,.tk-grip')) return openMenu(btn,id)
    if (btn.matches('.tk-open')) return openDetail(id)
    if (btn.matches('.tk-check')) return edit(id,{status:m.items.get(id).status === 'done' ? 'todo':'done'})
    if (btn.matches('.tk-restore')) return operate(id,m.items.get(id).deletedAt ? 'restore' : 'unarchive')
    if (btn.matches('.tk-load')) { limit += 100; return draw() }
    switch (btn.id) {
      case 'task-select':
      case 'task-cancel':
        if (!m.selecting) return ops.select()
        ops.cancel()
        return draw()
      case 'task-all': return ops.all()
      case 'task-apply': return ops.apply()
      case 'task-empty': return ops.empty()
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
      case 'task-filter':
      case 'task-refine': return filters.open(m.view.startsWith('filter:') ? +m.view.slice(7) : 0)
      case 'task-global-search': return search(true,true)
      case 'task-direction':
        m.direction = m.direction === 'asc' ? 'desc' : 'asc'
        preference('direction',m.direction)
        return draw()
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
    if (e.target.closest('dialog,#tk-calendar,#tk-board') || (!m.drafts && e.target.closest('[data-view=calendar]'))) return
    const tag = e.target.closest('[data-row-tag]')
    if (tag && !m.selecting && viewScope(m.view) === 'active') return switchView('tag:'+tag.dataset.rowTag)
    const btn = e.target.closest('button')
    if (btn) click(btn).catch(err => toast(message(err)))
  })
  listen(document,'pointerdown',e => { if (!popup.contains(e.target) && !e.target.closest('.tk-more')) closeMenu() })
  listen(find('.tk-scroll'),'scroll',closeOnScroll)
  panel.addEventListener('scroll',closeOnScroll,{capture:true,signal})
  listen(popup,'focusout',e => {
    if (e.relatedTarget && !popup.contains(e.relatedTarget)) closeMenu()
  })
  listen(layer.mobile,'change',closeMenu)
  listen(layer.navMode,'change',closeMenu)
  listen(sort,'change',() => {
    m.sort = sort.value
    m.direction = ['manual','due','title'].includes(m.sort) ? 'asc' : 'desc'
    preference('sort',m.sort)
    preference('direction',m.direction)
    draw()
  })
  const keyword = find('#task-keyword')
  function searchInput(e) {
    clearTimeout(searchTimer)
    if (e.isComposing) return
    searchTimer = setTimeout(() => {
      m.keyword = keyword.value.trim()
      limit = 100
      find('.tk-scroll').scrollTop = 0
      draw()
    },keyword.value ? 180 : 0)
  }
  listen(keyword,'input',searchInput)
  listen(keyword,'compositionend',searchInput)
  listen(find('#task-include-done'),'change',e => {
    m.includeDone = e.target.checked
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
    if (e.isComposing || e.keyCode === 229 || document.querySelector('dialog[open]') || document.body.classList.contains('open')) return
    if (e.key === 'Escape') {
      if (!popup.hidden) { closeMenu(); menuOwner?.focus() }
      else if (listForm.contains(e.target)) listForm.hidden = true
      else if (find('#task-quick').contains(e.target)) quick.cancel()
      else if (layer.active()) layer.dismiss()
      else if (m.selecting) { ops.cancel(); draw() }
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
    if (board.pending() || board.busy() || calendar.pending() || calendar.busy() || children.pending() || children.busy() || quick.pending() || store.busy() || listBusy || listPending()) { e.preventDefault(); e.returnValue = true }
  })
  const timer = setInterval(() => { if (!document.hidden && m.today) draw() },30000)
  return {
    async openPreferences() {
      if (!m.instance || m.error || signal.aborted) return
      const {openAI} = await import('./ai.js')
      openAI(root,{store,signal,layer,toast,op:'plan',refresh:store.afterAdvice,preferencesOpen:true})
    },
    refresh() {
      scheduleFocus()
      return store.refresh()
    },
    async leave() {
      const structure = find('#task-structure[open]')
      if (structure) {
        structure.dispatchEvent(new Event('cancel',{cancelable:true}))
        if (structure.open) return false
      }
      if (!execution.leave()) return false
      if (board.pending() || board.busy()) { toast('请先完成或取消卡片操作'); return false }
      if (calendar.busy() || calendar.pending()) { toast('请先完成或取消当前排期'); return false }
      if (catalog.busy() || store.busy() || children.busy() || quick.busy() || listBusy) { toast('正在写入，请稍后再离开'); return false }
      if (m.drafts?.pending()) {
        try { await m.drafts.flushAll() }
        catch { toast('仍有未保存的修改，请重试或载入最新内容'); return false }
      }
      // 等待保存时，用户仍可能开始新输入或写入，必须以此刻的内容为准。
      if (m.drafts?.pending() || store.busy() || children.busy() || quick.busy() || listBusy) return false
      if (!canLeaveAI(root)) return false
      if (listPending() && !confirm('放弃尚未保存的清单名称并离开？')) return false
      if ((children.pending() || quick.pending()) && !confirm(quick.uncertain() ?
        '任务可能已创建。放弃核对和未保存的输入并离开？' : '放弃尚未添加的任务标题并离开？')) return false
      children.cancel()
      if (quick.pending()) quick.cancel(true)
      return true
    },
    destroy() {
      controller.abort()
      clearTimeout(midnight)
      clearTimeout(searchTimer)
      clearTimeout(toastTimer)
      clearInterval(timer)
      document.body.classList.remove('tk-page')
      view.replaceChildren()
    },
  }
}
