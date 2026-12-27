import { esc, icon } from '../../shared/ui.js'
import { dateLabel } from './views.js'
import { highlight } from './query.js'
import { boardDrag } from './board-drag.js'

const flags = ['无','低','中','高']
const pageSize = 100
const glyph = '<svg width="16" height="18" viewBox="0 0 16 18" aria-hidden="true"><path stroke-width="3" stroke-linecap="round" d="M5 4h.01M11 4h.01M5 9h.01M11 9h.01M5 14h.01M11 14h.01"/></svg>'

function tagLabels(t,m) {
  const ids = t.tagIds?.filter(id => m.tags.has(id)) || []
  if (!ids.length) return ''
  const tags = ids.slice(0,2).map(id => {
    const color = m.tagColors?.get(id)
    const style = /^#[0-9a-f]{6}$/i.test(color) ? ' style="--tb-tag:'+color+'"' : ''
    return '<span class="tb-tag"'+style+'>#'+highlight(m.tags.get(id),m.matchText)+'</span>'
  })
  return '<span class="tb-tags">'+tags.join('')+(ids.length > 2 ? '<span>+'+(ids.length-2)+'</span>' : '')+'</span>'
}

// 始终使用工作区已经加载的摘要，卡片不读取详情。
export function boardCard(t,m) {
  const done = t.status === 'done'
  const date = t.dueDate || t.startDate
  const when = date ? dateLabel(date,m.today)+' '+(t.dueDate ? t.dueTime || '' : t.startTime || '') : ''
  const late = !done && (t.overdue || t.dueNow)
  const prefix = late ? (t.overdue ? '逾期 ' : '到期 ') : !t.dueDate ? '开始 ' : ''
  const flag = flags[t.priority] || flags[0]
  const info = [
    '<span class="tk-flag" aria-label="'+flag+'优先级">'+icon('flag',13)+flag+'</span>',
    date && '<span class="'+(late ? 'tk-late' : '')+'">'+icon('calendar',13)+esc((prefix+when).trim())+'</span>',
    t.childCount > 0 && '<span title="子任务">'+icon('list-tree',13)+t.childDone+'/'+t.childCount+'</span>',
    t.estimateMinutes > 0 && '<span title="预计耗时">'+icon('timer',13)+t.estimateMinutes+' 分</span>',
    t.repeating && '<span aria-label="重复任务" title="重复任务">'+icon('repeat-2',14)+'</span>',
    (t.remind || t.alertCount) && '<span aria-label="有提醒" title="有提醒">'+icon('bell',14)+'</span>',
  ].filter(Boolean).join('')
  const name = t.title || '未命名任务'
  return `<button type="button" class="tk-check" data-tb-act="check" role="checkbox" aria-checked="${done}" aria-label="${done ? '取消完成' : '完成'} ${esc(name)}"><span>${done ? icon('check',14) : ''}</span></button>
    <button type="button" data-tb-act="open" title="${esc(name)}">
      <span class="tb-title">${t.parentId ? icon('list-tree',13) : ''}${highlight(name,m.matchText)}</span>
      ${t.body ? '<span class="tb-note">'+highlight(t.body,m.matchText,true)+'</span>' : ''}
      <span class="tb-meta">${info}</span>${tagLabels(t,m)}
    </button>
    <button type="button" data-tb-act="menu" aria-label="更多操作 ${esc(name)}" title="移动与排序">${icon('ellipsis',18)}</button>
    <button type="button" class="tb-handle" aria-label="移动 ${esc(name)}" title="拖动卡片，触屏长按，也可点击移动">${glyph}</button>`
}

function columnHeading(column,matrix,expanded,folded) {
  const title = esc(column.label)
  const action = matrix ? 'expand' : 'collapse'
  const hint = matrix ? expanded ? '返回四象限' : '放大' : folded ? '展开' : '折叠'
  const symbol = matrix ? expanded ? 'minimize-2' : 'maximize-2' : folded ? 'chevron-right' : 'chevron-down'
  const marker = matrix ? '<b>'+esc(column.key)+'</b>' : '<i></i>'
  return `<button type="button" class="tb-label" data-tb-act="${action}" aria-expanded="${matrix ? !!expanded : !folded}" title="${hint} · ${title}" aria-label="${hint} ${title}，${column.tasks.length} 项">
      ${marker}<strong>${title}</strong><span class="tb-count">${column.tasks.length}</span>${icon(symbol,15)}
    </button>
    <button type="button" data-tb-act="add" title="添加任务" aria-label="添加至${title}">${icon('plus',19)}</button>`
}

function columnView(key) {
  const el = document.createElement('div')
  el.setAttribute('role','region')
  el.dataset.tbColumn = key
  el.className = 'tb-column'
  el.innerHTML = '<div class="tb-head"></div><div class="tb-cards"></div><button type="button" class="tb-load" hidden></button>'
  return {el,head:el.firstElementChild,body:el.children[1],load:el.lastElementChild,limit:pageSize}
}

// 保留已有列的滚动位置、未变化的卡片和键盘焦点。
function reconcile(view,column,m,cache,nextCards) {
  const {body,load,limit} = view
  const visible = column.tasks.slice(0,limit)
  const ids = new Set(visible.map(t=>t.id))
  for (const old of [...body.children]) {
    if (!ids.has(+old.dataset.id)) old.remove()
  }
  let cursor = body.firstElementChild
  for (const t of visible) {
    let card = cache.get(t.id)
    if (!card) {
      card = document.createElement('article')
      card.className = 'tb-card'
      card.dataset.id = t.id
    }
    nextCards.set(t.id,card)
    // 子任务进度由工作区就地聚合，父任务本身的版本可能没有变化。
    const deps = [t,t.childCount,t.childDone,m.tags,m.tagColors,m.today,m.matchText]
    if (!card._deps || deps.some((v,i)=>v !== card._deps[i])) {
      card._deps = deps
      const html = boardCard(t,m)
      if (card._html !== html) {
        card.innerHTML = card._html = html
        card.dataset.p = t.priority
        card.classList.toggle('tb-complete',t.status === 'done')
      }
    }
    card.classList.toggle('tb-picked',m.selected === t.id)
    if (cursor !== card) body.insertBefore(card,cursor)
    else cursor = cursor.nextElementSibling
  }
  const remaining = column.tasks.length-visible.length
  load.hidden = !remaining
  const more = '继续显示 · 还有 '+remaining+' 项'
  if (remaining && load.textContent !== more) load.textContent = more
}

export function createBoardGrid(element,{signal,action,drop}) {
  const views = new Map()
  let state, cards = new Map()
  const drag = boardDrag(element,{signal,drop,enabled:()=>state && !state.busy})
  function clear() {
    drag.cancel()
    views.clear()
    cards.clear()
    element.replaceChildren()
    state = null
  }
  function paint(next) {
    const {mode,columns,model,expanded,collapsed,busy} = next
    const matrix = mode === 'matrix'
    if (state?.mode !== mode) clear()
    if (busy || state?.expanded !== expanded) drag.cancel()
    // insertBefore 跨列或调序会重置焦点。全部列更新完毕后再定位原卡片按钮。
    const focused = document.activeElement
    const focusedCard = element.contains(focused) && focused.closest('.tb-card')
    const keyboard = focusedCard && focused.matches(':focus-visible')
    state = next
    element.dataset.group = mode
    element.classList.toggle('tb-zoom',matrix && !!expanded)
    element.setAttribute('aria-busy',String(!!busy))
    const keys = new Set(columns.map(c=>c.key))
    for (const [key,v] of views) {
      if (keys.has(key)) continue
      v.el.remove()
      views.delete(key)
    }
    const nextCards = new Map()
    let node = element.firstElementChild
    for (const column of columns) {
      const key = column.key
      const view = views.get(key) || columnView(key)
      views.set(key,view)
      const {el,head,body,load} = view
      const folded = !matrix && collapsed.has(key)
      el.hidden = matrix && !!expanded && expanded !== key
      if (node !== el) element.insertBefore(el,node)
      else node = node.nextElementSibling
      el.classList.toggle('tb-folded',folded)
      el.setAttribute('aria-label',column.label)
      const html = columnHeading(column,matrix,expanded,folded)
      if (head._html !== html) {
        const focused = head.contains(document.activeElement) && document.activeElement.dataset.tbAct
        head.innerHTML = head._html = html
        if (focused) head.querySelector('[data-tb-act="'+focused+'"]')?.focus({preventScroll:true})
      }
      if (folded || el.hidden) {
        body.replaceChildren()
        load.hidden = true
        continue
      }
      reconcile(view,column,model,cards,nextCards)
    }
    cards = nextCards
    if (focusedCard && focused !== document.activeElement && cards.has(+focusedCard.dataset.id)) {
      const selector = focused.dataset.tbAct ? '[data-tb-act="'+focused.dataset.tbAct+'"]' : '.tb-handle'
      const button = focusedCard.querySelector(selector)
      button?.focus({preventScroll:true})
      if (keyboard) button?.scrollIntoView({block:'nearest',inline:'nearest'})
    }
  }
  element.addEventListener('click',e=>{
    const button = e.target.closest('button')
    const col = button?.closest('[data-tb-column]')
    if (!col || !state || state.busy) return
    const key = col.dataset.tbColumn
    if (button.matches('.tb-load')) {
      views.get(key).limit += pageSize
      return paint(state)
    }
    action(button.dataset.tbAct || 'menu',key,Number(button.closest('.tb-card')?.dataset.id || 0),button)
  },{signal})
  return {paint,clear}
}
