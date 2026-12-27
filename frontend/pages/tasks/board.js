import { add as plusDays } from '../../shared/dates.js'
import { esc, icon } from '../../shared/ui.js'
import { requestId } from './drafts.js'
import { message, preference } from './store.js'
import { createMatrixDialog } from './matrix-dialog.js'
import { columnsFor, reordered, columnPatch } from './board-model.js'
import { createBoardGrid } from './board-grid.js'

const markup = `<div class="tb-tools">
  <select id="tb-group" aria-label="看板分列方式">
    <option value="status">按状态</option><option value="section">按清单内分组</option><option value="priority">按优先级</option>
  </select>
  <select id="tb-list" aria-label="分组所属清单" hidden></select>
  <span id="tb-summary"></span>
  <button id="tb-settings" hidden>${icon('settings',16)}象限规则</button>
</div>
<div id="tb-status" role="status" hidden></div>
<div id="tb-grid"></div>`

export function createBoard(root,{store,signal,layer,toast,openDetail,ops,draw}) {
  const m = store.model
  const host = root.querySelector('#tk-board')
  host.innerHTML = markup
  const find = selector => host.querySelector(selector)
  const group = find('#tb-group'), list = find('#tb-list'), summary = find('#tb-summary')
  const feedback = find('#tb-status'), settings = find('#tb-settings')
  const forms = createMatrixDialog(root,{store,signal,layer,toast})
  const grid = createBoardGrid(find('#tb-grid'),{signal,action,drop})
  const menu = document.createElement('dialog')
  menu.id = 'tb-menu'
  menu.setAttribute('aria-label','卡片操作')
  root.append(menu)
  const preferred = preference('boardGroup')
  if (['status','priority','section'].includes(preferred)) group.value = preferred
  let layout, loading, error, mode, context, lastLists, selected, expanded = '', columns = []
  let pending = false, lastSave, collapsed = new Set(), foldKey
  const active = () => m.layout === 'matrix' || m.layout === 'board'
  const busy = () => pending || forms.busy()
  const blocked = () => busy() || !layout || m.loading || !!m.error
  const column = key => columns.find(c=>c.key===key)
  const warning = text => Object.assign(new Error(text),{status:409})
  const versionKey = () => 'layoutVersion.'+m.instance
  // 仅广播版本，规则和顺序始终从当前后端读取。异源客户端随工作区刷新同步。
  window.addEventListener('storage',e=>{
    if (!m.instance || e.key !== 'tasks.'+versionKey() || !Number.isSafeInteger(+e.newValue) ||
        +e.newValue <= m.layoutVersion) return
    m.layoutVersion = +e.newValue
    if (active()) draw()
  },{signal})

  async function load() {
    if (loading || !m.instance) return
    const instance = m.instance
    const requestedVersion = m.layoutVersion
    loading = true
    error = ''
    try {
      const data = await store.request('/layout?instance='+encodeURIComponent(instance))
      if (data.instance !== instance) throw warning('数据目录已切换，请重新加载页面')
      if (requestedVersion !== m.layoutVersion && data.version < m.layoutVersion) return
      m.layoutVersion = data.version
      layout = data
    } catch (err) { error = message(err) }
    finally {
      loading = false
      if (!signal.aborted && active()) draw()
    }
  }

  async function persist(data,version) {
    const body = {instance:m.instance,version,...data}
    const fingerprint = JSON.stringify(body)
    if (lastSave?.fingerprint !== fingerprint) lastSave = {fingerprint,requestId:requestId()}
    try {
      layout = await store.request('/layout',{...body,requestId:lastSave.requestId})
      m.layoutVersion = Math.max(m.layoutVersion,layout.version)
      preference(versionKey(),layout.version)
      lastSave = null
      draw()
    } catch (err) {
      if (err.status === 409) {
        layout = null
        error = ''
        draw()
        await store.refresh()
        throw warning('任务或视图规则已有变化，已重新读取。请关闭后核对再操作')
      }
      throw err
    }
  }

  function paint(tasks,filter) {
    const enabled = active()
    root.classList.toggle('tk-boarding',enabled)
    if (!enabled) {
      if (!host.hidden) grid.clear()
      host.hidden = true
      return
    }
    host.hidden = false
    context = filter
    const matrix = m.layout === 'matrix'
    mode = matrix ? 'matrix' : group.value
    settings.hidden = !matrix
    group.hidden = matrix
    list.hidden = mode !== 'section'
    if (lastLists !== m.lists) {
      lastLists = m.lists
      const old = +list.value || +preference('boardList.'+m.instance)
      const lists = m.lists.filter(l=>!l.archivedAt)
      list.replaceChildren(...lists.map(l=>new Option(l.name,l.id)))
      if (lists.some(l=>l.id===old)) list.value = old
    }
    if (filter.listId) list.value = filter.listId
    list.disabled = !!filter.listId || pending
    group.disabled = pending
    if (layout && layout.version < m.layoutVersion) layout = null
    settings.disabled = pending || !layout || m.loading || !!m.error
    if (!layout) {
      if (!error) load()
      grid.clear()
      feedback.hidden = false
      feedback.innerHTML = error ? esc(error)+' <button data-tb-retry>重试</button>' : '正在读取视图规则…'
      summary.textContent = ''
      return
    }
    const key = ['fold',m.instance,mode,mode==='section' ? list.value : ''].join('.')
    if (key !== foldKey) {
      foldKey = key
      collapsed = new Set((preference(key) || '').split(',').filter(Boolean))
      expanded = ''
    }
    const r = layout.rules
    const invalid = matrix && (r.listId && !m.lists.some(l=>l.id===r.listId && !l.archivedAt) || r.tagId && !m.tags.has(r.tagId))
    const clash = matrix && r.listId && filter.listId && filter.listId!==r.listId
    const hint = invalid ? '规则中的清单或标签已失效，请调整象限规则' : clash ? '当前清单和象限规则的清单不同，请调整筛选' :
      matrix && filter.completed && !r.includeDone ? '当前只查看已完成任务，请在象限规则中开启「含已完成」' : ''
    feedback.textContent = hint
    feedback.hidden = !hint
    columns = columnsFor(mode,invalid ? [] : tasks,layout,m,+list.value)
    const total = columns.reduce((sum,c)=>sum+c.tasks.length,0)
    const count = root.querySelector('#task-total')
    count.textContent = total
    count.title = '当前视图任务数'
    summary.textContent = matrix ? [r.urgentDays===1?'今天截止或逾期':'逾期或 '+r.urgentDays+' 天内截止',
      r.listId && m.names.get(r.listId),r.tagId && '#'+m.tags.get(r.tagId),r.includeDone && '含已完成'].filter(Boolean).join(' · ') : '列内手动排序'
    summary.title = summary.textContent
    grid.paint({mode,columns,model:m,collapsed,expanded,busy:pending || m.loading || !!m.error})
  }

  function add(key) {
    if (blocked()) return
    const col = column(key || expanded || columns[0]?.key)
    if (!col) return
    const rules = mode==='matrix' ? layout.rules : undefined
    let submitted
    if (rules?.listId && context.listId && rules.listId!==context.listId) return toast('请先核对象限规则中的清单')
    const defaults = {
      listId:mode==='section' ? +list.value : context.listId || 1,
      priority:m.view==='high'?3:0,
      ...columnPatch(mode,col.key),
    }
    if (context.tagId) defaults.tagIds = [context.tagId]
    if (m.view==='today' || m.view==='tomorrow') defaults.dueDate = plusDays(m.today,m.view==='today'?0:1)
    forms.add({label:col.label,mode,defaults,target:rules ? col.key : undefined,rules},async data=>{
      // 结果未知时仍可用原请求号核实，不能因另一个窗口调序而丢失重试入口。
      if (rules && submitted !== data.requestId && !sameRules(rules)) throw warning('象限规则已变化，请核对后重新添加')
      submitted = data.requestId
      const t = await store.create(data)
      if (collapsed.delete(col.key)) { preference(foldKey,[...collapsed].join(',')); draw() }
      toast(context.match(store.tick(t)) ? '已添加任务' : '已添加，任务不符合当前筛选条件')
    })
  }

  function sameRules(rules) {
    return layout && (rules === layout.rules || JSON.stringify(rules) === JSON.stringify(layout.rules))
  }
  async function guarded(fn) {
    if (blocked()) return
    pending = true
    draw()
    try { await fn() }
    catch (err) { if (!signal.aborted) toast(message(err)) }
    finally { pending = false; draw() }
  }
  async function patchCard(task,patch) {
    if (patch.status==='done' && !ops.completedPrompt([task.id])) return
    const result = await store.moveCard(task,patch)
    if (signal.aborted) return
    const text = patch.status==='done' ? '任务已完成' : '已更新任务'
    // 原撤销记录不含日期，组合改期不能只撤销其中的优先级。
    if (Object.keys(patch).some(k=>/Date|Time/.test(k))) toast(text)
    else ops.feedback(text,result.undoToken,[task.id])
  }
  function drop(id,key,targetId,after) {
    if (blocked()) return
    const from = columns.find(c=>c.tasks.some(t=>t.id===id))
    const task = from?.tasks.find(t=>t.id===id)
    if (!task || !column(key)) return toast('任务或目标列已变化，请重新选择')
    if (from.key !== key) {
      if (mode==='matrix') {
        const rules = layout.rules
        return forms.move(task,key,rules,patch=>{
          if (!sameRules(rules)) throw warning('象限规则已变化，请核对后重新移动')
          return patchCard(task,patch)
        })
      }
      return guarded(()=>patchCard(task,columnPatch(mode,key)))
    }
    const items = reordered(from.tasks,id,targetId,after)
    if (!items) return
    if (items.length>10000) return toast('当前列超过 10000 项，请先缩小筛选范围')
    if (items.some(t=>store.locked(t.id) || m.drafts.state(t.id).status!=='saved')) return toast('列中有尚未保存的任务，请保存后再排序')
    return guarded(async()=>{
      await persist({mode,items},layout.version)
      toast('已更新列内顺序')
    })
  }

  function showMenu(col,id) {
    const index = col.tasks.findIndex(t=>t.id===id)
    if (index<0) return
    const task = col.tasks[index]
    selected = {task,key:col.key,mode,version:layout.version}
    const moves = columns.filter(c=>c!==col).map(c=>'<button data-to="'+esc(c.key)+'">'+esc(c.label)+'</button>').join('')
    menu.innerHTML = '<header><strong>'+esc(task.title)+'</strong><button class="tk-icon" data-close aria-label="关闭">'+icon('x')+'</button></header>'+
      '<button data-detail>编辑任务属性</button><div><button data-shift="-1" '+(index?'':'disabled')+'>上移</button>'+
      '<button data-shift="1" '+(index===col.tasks.length-1?'disabled':'')+'>下移</button></div>'+
      (moves ? '<small>移至'+(mode==='matrix'?'其他象限':'其他列')+'</small>'+moves : '')
    menu.showModal()
    layer.filterOpen(true)
  }
  menu.addEventListener('click',e=>{
    const btn = e.target.closest('button')
    if (!btn) return
    menu.close()
    if (btn.hasAttribute('data-close')) return
    const {task,key,mode:original,version} = selected
    const col = column(key)
    const i = col?.tasks.findIndex(t=>t.id===task.id && t.version===task.version) ?? -1
    if (original!==mode || version!==layout?.version || i<0) return toast('任务已变化，请重新选择')
    if (btn.hasAttribute('data-detail')) return openDetail(task.id)
    if (btn.dataset.to) return drop(task.id,btn.dataset.to)
    const shift = +btn.dataset.shift
    drop(task.id,key,col.tasks[i+shift]?.id,shift>0)
  },{signal})
  menu.addEventListener('close',()=>{
    if (!root.querySelector('dialog[open]')) layer.filterOpen(false)
  },{signal})
  function action(name,key,id) {
    if (blocked()) return
    const col = column(key)
    if (!col) return
    if (name==='add') return add(key)
    if (name==='open') return openDetail(id)
    if (name==='menu') return showMenu(col,id)
    if (name==='check') {
      const t = m.items.get(id)
      return guarded(()=>patchCard(t,{status:t.status==='done'?'todo':'done'}))
    }
    if (name==='expand') expanded = expanded===key ? '' : key
    if (name==='collapse') {
      if (!collapsed.delete(key)) collapsed.add(key)
      preference(foldKey,[...collapsed].join(','))
    }
    draw()
  }
  group.addEventListener('change',()=>{ preference('boardGroup',group.value); draw() },{signal})
  list.addEventListener('change',()=>{ preference('boardList.'+m.instance,list.value); draw() },{signal})
  settings.addEventListener('click',()=>{
    const version = layout.version
    forms.settings(layout.rules,async rules=>{
      await persist({rules},version)
      toast('已保存象限规则')
    })
  },{signal})
  feedback.addEventListener('click',e=>{ if (e.target.closest('[data-tb-retry]')) { error=''; draw() } },{signal})
  return {paint,add,busy,pending:forms.pending}
}
