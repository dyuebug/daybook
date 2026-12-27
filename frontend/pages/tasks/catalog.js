import { esc, icon } from '../../shared/ui.js'
import { preference, message } from './store.js'
import { catalogDialog, catalogIcon } from './catalog-dialog.js'
import { taskProperties } from './task-properties.js'

const names = {folder:'文件夹',list:'清单',tag:'标签',filter:'筛选器',section:'分组'}
const tool = (attr, glyph, title) =>
  `<button type="button" class="tk-cat-tool" ${attr} aria-label="${esc(title)}" title="${esc(title)}">${icon(glyph,16)}</button>`
const add = kind => tool('data-create="'+kind+'"',kind==='folder'?'folder-plus':'plus','新建'+names[kind])
const editTool = (kind,item) => tool(`data-edit="${kind}:${item.id}"`, 'ellipsis','管理'+names[kind]+' '+item.name)
const foldButton = (key,label,closed) =>
  `<button type="button" data-fold="${key}" aria-expanded="${!closed}">${icon('chevron-right',14)}<span>${esc(label)}</span></button>`

export function createCatalog(root,{store,signal,toast,edit,filter,draw}) {
  const m = store.model
  const nav = root.querySelector('#task-nav')
  const panel = nav.querySelector('#task-lists')
  const heading = nav.querySelector('#task-new-list').parentElement
  const groups = () => ({folder:m.folders,list:m.lists,section:m.sections,tag:m.tagList,filter:m.filters})
  const currentList = () => m.view === 'inbox' ? 1 : m.view.startsWith('list:') ? +m.view.slice(5) : 0
  let saving = false, key, html, closed, selected
  const ready = () => !saving && !signal.aborted
  const dialog = catalogDialog(root,{signal,model:m,names,commit,siblings,toast})
  const details = taskProperties(root,{signal,model:m,edit,commit,toast})

  function siblings(kind,item) {
    if (kind === 'folder') return m.folders
    if (kind === 'list') return m.lists.filter(l => l.id!==1 && !l.archivedAt && l.folderId===item.folderId)
    if (kind === 'section') return m.sections.filter(s => s.listId===item.listId)
    return []
  }
  function manage(kind,id=0,defaults={}) {
    if (!ready() || !m.instance) return
    if (kind === 'filter') return filter(id)
    const item = id ? groups()[kind]?.find(t => t.id===id) : defaults
    if (!item) return toast('分类已变化，请重新选择')
    dialog.open(kind,item)
  }
  async function commit(payload) {
    if (!ready()) return
    saving = true
    try {
      const result = await store.manage(payload)
      if (!result || signal.aborted) return
      if (payload.action === 'create') closed.delete(payload.kind === 'folder' ? 'list' : payload.kind)
      if (payload.kind === 'list' && payload.folderId) closed.delete('folder:'+payload.folderId)
      persist()
      draw()
      return result
    } finally { saving = false }
  }
  async function removeFilter(id) {
    const item = m.filters.find(f => f.id===id)
    if (!item || !confirm('删除筛选器“'+item.name+'”？任务将保留。')) return
    if (await commit({kind:'filter',id,action:'delete'})) toast('已删除筛选器')
  }
  function persist() {
    preference(key,JSON.stringify([...closed]))
  }
  function title(kind,label,action='') {
    return `<div class="tk-cat-heading">${foldButton(kind,label,closed.has(kind))}${action}</div>`
  }
  function paint(counts) {
    if (!m.instance) return
    if (!key) {
      key = 'folded.'+m.instance
      try { closed = new Set(JSON.parse(preference(key) || '[]')) } catch { closed = new Set() }
      heading.firstChild.remove()
      heading.insertAdjacentHTML('afterbegin',foldButton('list','我的清单',false)+add('folder'))
      heading.classList.add('tk-cat-heading')
    }
    // 切换到折叠区域中的清单时，自动定位；后续刷新尊重用户主动折叠。
    if (selected !== m.view) {
      selected = m.view
      const group = selected.split(':')[0]
      if (['list','tag','filter'].includes(group)) closed.delete(group)
      const folder = m.lists.find(l => l.id===currentList())?.folderId
      if (folder) closed.delete('folder:'+folder)
    }
    heading.querySelector('[data-fold]').setAttribute('aria-expanded',String(!closed.has('list')))
    function entry(kind,item) {
      const value = kind+':'+item.id
      const active = m.view===value
      const count = counts.get(value) || 0
      const extra = kind==='filter' ? tool(`data-delete-filter="${item.id}"`,'trash-2','删除筛选器 '+item.name) : ''
      return `<div class="tk-cat-entry" data-key="${value}">
        <button type="button" data-view="${value}" aria-current="${active?'page':'false'}" title="${esc(item.name)}">
          ${catalogIcon(kind,item)}<span>${esc(item.name)}</span><small>${count}</small>
        </button>${editTool(kind,item)}${extra}</div>`
    }
    const rows = {}
    for (const list of m.lists) {
      if (list.id===1 || list.archivedAt) continue
      const id = list.folderId || 0
      rows[id] = (rows[id] || '') + entry('list',list)
    }
    const folders = m.folders.map(folder => {
      const k = 'folder:'+folder.id
      return `<div class="tk-cat-folder">${foldButton(k,folder.name,closed.has(k))}${editTool('folder',folder)}</div>
        <div class="tk-cat-indent" ${closed.has(k)?'hidden':''}>${rows[folder.id] || ''}
          <button type="button" class="tk-cat-add" data-create="list" data-folder="${folder.id}">${icon('plus',14)}添加清单</button>
        </div>`
    }).join('')
    const archived = m.lists.filter(l => l.archivedAt)
    const sectionList = currentList()
    const sections = m.sections.filter(s => s.listId===sectionList)
    const next = `<div ${closed.has('list')?'hidden':''}>
        ${rows[0] || ''}${folders || (!rows[0] ? '<small>暂无自定义清单</small>' : '')}
        ${archived.length ? title('history','归档清单 · '+archived.length)+
          (closed.has('history')?'':archived.map(l=>`<button type="button" class="tk-cat-archived" data-edit="list:${l.id}">${catalogIcon('list',l)}<span>${esc(l.name)}</span>${icon('ellipsis',15)}</button>`).join('')) : ''}
      </div>
      ${sectionList ? title('section','清单分组',add('section'))+
        (closed.has('section')?'':sections.map(s=>`<button type="button" class="tk-cat-archived" data-edit="section:${s.id}">${icon('list-tree',15)}<span>${esc(s.name)}</span>${icon('ellipsis',15)}</button>`).join('')) : ''}
      ${title('tag','标签',add('tag'))}
      ${closed.has('tag')?'':m.tagList.map(t => entry('tag',t)).join('')}
      ${title('filter','自定义筛选',add('filter'))}
      ${closed.has('filter')?'':m.filters.map(f => entry('filter',f)).join('')}`
    if (next === html) return
    const focus = panel.contains(document.activeElement) && document.activeElement
    html = panel.innerHTML = next
    if (focus) {
      for (const attr of ['data-view','data-fold','data-edit','data-delete-filter','data-folder','data-create']) {
        if (!focus.hasAttribute(attr)) continue
        panel.querySelector(`[${attr}="${focus.getAttribute(attr)}"]`)?.focus({preventScroll:true})
        break
      }
    }
  }

  nav.addEventListener('click',e => {
    const b = e.target.closest('button')
    if (!b || !ready()) return
    const {create,folder,edit,fold,deleteFilter} = b.dataset
    if (create) manage(create,0,{folderId:+folder || 0,listId:currentList()})
    if (edit) {
      const [kind,id] = edit.split(':')
      manage(kind,+id)
    }
    if (fold) {
      if (closed.has(fold)) closed.delete(fold)
      else closed.add(fold)
      persist()
      draw()
    }
    if (deleteFilter) removeFilter(+deleteFilter).catch(e => toast(message(e)))
  },{signal})
  listDrag(panel,{signal,store,siblings,commit,toast,ready})
  return {paint,detail:details,manage,busy:()=>saving}
}

// 清单文字允许鼠标拖动，触屏只在更多按钮接管拖动，正文保留抽屉滚动。
function listDrag(panel,{signal,store,siblings,commit,toast,ready}) {
  const selector = '.tk-cat-entry[data-key^="list:"]'
  const id = row => +row.dataset.key.slice(5)
  let drag, marker, ignore = false
  function clear() {
    drag?.row.classList.remove('tk-cat-drag')
    marker?.classList.remove('tk-cat-after','tk-cat-before')
    marker = drag = null
  }
  panel.addEventListener('pointerdown',e => {
    clear()
    ignore = false
    const row = e.target.closest(selector)
    if (!row || e.button!==0 || !e.isPrimary || !ready()) return
    if (e.pointerType!=='mouse' && !e.target.closest('[data-edit]')) return
    const m = store.model
    const source = m.lists.find(l => l.id===id(row))
    drag = {row,source,revision:m.catalogRevision,x:e.clientX,y:e.clientY,pointer:e.pointerId}
  },{signal})
  window.addEventListener('pointermove',e => {
    if (!drag || e.pointerId!==drag.pointer) return
    if (!drag.row.isConnected) return clear()
    if (!ignore) {
      if (Math.hypot(e.clientX-drag.x,e.clientY-drag.y)<7) return
      panel.setPointerCapture(e.pointerId)
      ignore = true
      drag.row.classList.add('tk-cat-drag')
    }
    const target = document.elementFromPoint(e.clientX,e.clientY)?.closest(selector)
    marker?.classList.remove('tk-cat-after','tk-cat-before')
    marker = null
    if (!target || target===drag.row || target.parentElement!==drag.row.parentElement) return
    const r = target.getBoundingClientRect()
    marker = target
    drag.after = e.clientY > r.top + r.height/2
    target.classList.add(drag.after?'tk-cat-after':'tk-cat-before')
  },{signal})
  window.addEventListener('pointerup',async e => {
    if (!drag || e.pointerId!==drag.pointer) return
    const {source,after,revision,row} = drag
    const target = marker
    clear()
    if (!target?.isConnected || !row.isConnected) return
    const ids = siblings('list',source).map(l=>l.id)
    const from = ids.indexOf(source.id)
    if (from<0 || !ids.includes(id(target))) return
    ids.splice(from,1)
    const to = ids.indexOf(id(target)) + Number(after)
    if (to===from) return
    ids.splice(to,0,source.id)
    try {
      if (await commit({kind:'list',action:'reorder',folderId:source.folderId,ids,revision})) toast('已调整清单顺序')
    } catch (error) { toast(message(error)) }
  },{signal})
  panel.addEventListener('click',e => {
    if (!ignore || !e.detail) return
    ignore = false
    e.stopImmediatePropagation()
    e.preventDefault()
  },{capture:true,signal})
  window.addEventListener('pointercancel',clear,{signal})
  window.addEventListener('blur',clear,{signal})
  panel.addEventListener('keydown',e => {
    if (drag && e.key==='Escape') { e.stopPropagation(); clear() }
  },{signal})
}
